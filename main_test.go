package main

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/go/core/slogx"
)

// canary stands for a secret pasted where a command goes: no refusal may
// echo it.
const canary = "ghp_canary0123456789"

// TestRunCLI runs each command that needs no server with a lookup that
// fails the test, so none reads a variable or reaches serve.
func TestRunCLI(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		args []string
		code int
		// out and errOut are substrings of stdout and stderr; an empty one
		// wants that stream empty.
		out, errOut []string
		// refused is the position the app.command.refused line names, 0
		// for none.
		refused int
	}{
		"version":       {args: []string{"version"}, out: []string{"dev\n"}},
		"help":          {args: []string{"help"}, out: []string{"Usage: forge-scout [command]", "\n  health ", "\n  version ", "\n  help [command] ", "exits 0 after a clean stop, and 1", "forge-scout help <command>"}},
		"help health":   {args: []string{"help", "health"}, out: []string{"Usage: forge-scout health\n", "OPS_LISTEN_ADDR", wantOps, "Exit codes: 0 when /healthz answers 2xx, 1 otherwise, 2"}},
		"help admin":    {args: []string{"help", "admin"}, out: []string{"Usage: forge-scout admin <command>\n", "  temporary-password <user>", "ADMIN_SOCKET", "DATA_DIR", "Exit codes: 0, 1 when"}},
		"help version":  {args: []string{"help", "version"}, out: []string{"Usage: forge-scout version\n", "Exit codes: 0, or 2"}},
		"help help":     {args: []string{"help", "help"}, out: []string{"Usage: forge-scout help [command]\n", "Exit codes: 0, or 2"}},
		"help canary":   {args: []string{"help", canary}, code: 2, refused: 2, errOut: []string{"argument 2 is no help topic", "forge-scout help lists"}},
		"help two":      {args: []string{"help", "health", canary}, code: 2, refused: 3, errOut: []string{"argument 3 is one too many for help"}},
		"canary":        {args: []string{canary}, code: 2, refused: 1, errOut: []string{"argument 1 is no command", "forge-scout help lists"}},
		"version extra": {args: []string{"version", canary}, code: 2, refused: 2, errOut: []string{"argument 2 is one too many for version", "forge-scout help version"}},
		"health extra":  {args: []string{"health", canary}, code: 2, refused: 2, errOut: []string{"argument 2 is one too many for health", "forge-scout help health"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			logs := &logBuf{}
			p := &proc{args: tc.args, stdout: &stdout, stderr: &stderr, logger: slog.New(slog.NewJSONHandler(logs, nil)), lookup: func(k string) (string, bool) {
				t.Errorf("the variable %q is read", k)
				return "", false
			}}
			if code := run(t.Context(), p); code != tc.code {
				t.Errorf("run = %d, want %d", code, tc.code)
			}
			for _, s := range []struct {
				stream string
				got    string
				want   []string
			}{{"stdout", stdout.String(), tc.out}, {"stderr", stderr.String(), tc.errOut}} {
				if len(s.want) == 0 && s.got != "" {
					t.Errorf("%s = %q, want empty", s.stream, s.got)
				}
				for _, w := range s.want {
					if !strings.Contains(s.got, w) {
						t.Errorf("%s = %q, want %q in it", s.stream, s.got, w)
					}
				}
			}
			if strings.Contains(stderr.String()+logs.String(), canary) {
				t.Errorf("the refusal echoes the argument: stderr %q, logs %q", stderr.String(), logs)
			}
			line, ok := logs.find("app.command.refused")
			switch {
			case tc.refused == 0 && logs.String() != "":
				t.Errorf("logs = %q, want none", logs)
			case tc.refused != 0 && (!ok || line["level"] != "WARN" || line["position"] != float64(tc.refused) || len(line) != 4):
				t.Errorf("refusal line = %v, want one WARN app.command.refused naming position %d alone", line, tc.refused)
			}
		})
	}
}

// TestHelpCoversEveryCommand holds the list and the topics to one table:
// every command is listed once and has a topic naming its exit codes.
func TestHelpCoversEveryCommand(t *testing.T) {
	t.Parallel()
	var list bytes.Buffer
	if code := help(&proc{stdout: &list}, nil); code != 0 {
		t.Fatalf("help = %d, want 0", code)
	}
	for _, c := range commands {
		if n := strings.Count(list.String(), "\n  "+c.name+" "); n != 1 {
			t.Errorf("the list names %s %d times, want 1", c.name, n)
		}
		var topic bytes.Buffer
		if code := help(&proc{stdout: &topic}, []string{c.name}); code != 0 || !strings.Contains(topic.String(), "Exit codes:") {
			t.Errorf("help %s = %d, %q; want 0 and its exit codes", c.name, code, topic.String())
		}
	}
}

// TestHealthProbesTheDefaultOpsPort serves /healthz on the default ops
// port, which the probe reaches with no variable set.
func TestHealthProbesTheDefaultOpsPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1"+wantOps)
	if err != nil {
		t.Fatalf("the default ops port is taken: %v", err)
	}
	var hits atomic.Int32
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			hits.Add(1)
		}
	}), ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	p, _, stderr := newProc(nil, "health")
	if code := run(t.Context(), p); code != 0 {
		t.Errorf("health = %d, want 0; stderr %q", code, stderr)
	}
	if hits.Load() != 1 {
		t.Errorf("/healthz hits = %d, want 1", hits.Load())
	}
}

func TestHealthWithNoServer(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	p, _, stderr := newProc(map[string]string{"OPS_LISTEN_ADDR": addr}, "health")
	if code := run(t.Context(), p); code != 1 {
		t.Errorf("health = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "OPS_LISTEN_ADDR") {
		t.Errorf("stderr = %q, want OPS_LISTEN_ADDR named", stderr)
	}
}

func TestHealthRefusesBadAddress(t *testing.T) {
	t.Parallel()
	p, _, stderr := newProc(map[string]string{"OPS_LISTEN_ADDR": "no-port"}, "health")
	if code := run(t.Context(), p); code != 1 {
		t.Errorf("health = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "OPS_LISTEN_ADDR") {
		t.Errorf("stderr = %q, want OPS_LISTEN_ADDR named", stderr)
	}
}

// TestAFailedCallHasOneWordInTheLog calls a port where nobody listens.
func TestAFailedCallHasOneWordInTheLog(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+l.Addr().String(), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	a, err := http.DefaultClient.Do(r)
	if err == nil {
		_ = a.Body.Close()
		t.Fatal("somebody answers there")
	}
	var out bytes.Buffer
	to := logging
	to.Output = &out
	h, _, _ := slogx.NewHandler(to)
	slog.New(h).Warn("poll.connection.failed", "error", err)
	if text := out.String(); !strings.Contains(text, `"cause":"refused"`) {
		t.Errorf("the line = %s", text)
	}
}

// TestWhereTheLogGoes keeps the server's log where version 3 wrote it, and a command's answer alone.
func TestWhereTheLogGoes(t *testing.T) {
	for args, want := range map[string]io.Writer{"": os.Stdout, "store backups": os.Stderr, "admin help": os.Stderr} {
		if got := logTo(strings.Fields(args)); got != want {
			t.Errorf("the log of forge-scout %s goes to %v, want %v", args, got, want)
		}
	}
}
