package main

import (
	"bytes"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestRunCLI runs each command that needs no server with a getenv that
// fails the test, so none reads a variable or reaches serve.
func TestRunCLI(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		args []string
		code int
		// out and errOut are substrings of stdout and stderr; an empty one
		// wants that stream empty.
		out, errOut []string
	}{
		"version":       {args: []string{"version"}, out: []string{"dev\n"}},
		"help":          {args: []string{"help"}, out: []string{"Usage: forge-scout [command]", "\n  health ", "\n  version ", "\n  help [command] ", "exits 0 after a clean stop, and 1", "forge-scout help <command>"}},
		"help health":   {args: []string{"help", "health"}, out: []string{"Usage: forge-scout health\n", "OPS_LISTEN_ADDR", wantOps, "Exit codes: 0 when /healthz answers 2xx, 1 otherwise, 2"}},
		"help version":  {args: []string{"help", "version"}, out: []string{"Usage: forge-scout version\n", "Exit codes: 0, or 2"}},
		"help help":     {args: []string{"help", "help"}, out: []string{"Usage: forge-scout help [command]\n", "Exit codes: 0, or 2"}},
		"help nope":     {args: []string{"help", "nope"}, code: 2, errOut: []string{`help has no topic "nope"`, "forge-scout help lists"}},
		"help two":      {args: []string{"help", "health", "version"}, code: 2, errOut: []string{`unexpected argument "version" after help`}},
		"nope":          {args: []string{"nope"}, code: 2, errOut: []string{`unknown command "nope"`, "forge-scout help lists"}},
		"version extra": {args: []string{"version", "now"}, code: 2, errOut: []string{`unexpected argument "now" after version`, "forge-scout help version"}},
		"health extra":  {args: []string{"health", "now"}, code: 2, errOut: []string{`unexpected argument "now" after health`, "forge-scout help health"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			p := &proc{args: tc.args, stdout: &stdout, stderr: &stderr, getenv: func(k string) string {
				t.Errorf("getenv(%q) called", k)
				return ""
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
