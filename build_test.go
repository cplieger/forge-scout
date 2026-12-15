package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cplieger/forge-scout/internal/server"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
)

func TestServeStartsAndStops(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	vars := localVars(t, dir)
	socket := vars["ADMIN_SOCKET"]
	d := start(t, vars)

	t.Run("start line", func(t *testing.T) {
		line, _ := d.logs.find("forge-scout started")
		for k, want := range map[string]string{"version": "dev", "file": filepath.Join(dir, store.FileName), "store": "open"} {
			if line[k] != want {
				t.Errorf("start line %s = %v, want %q", k, line[k], want)
			}
		}
	})
	t.Run("healthz", func(t *testing.T) {
		status, body := get(t, d.ops, "", "/healthz")
		if status != http.StatusOK || !strings.Contains(body, `"ok"`) {
			t.Errorf("/healthz = %d %s, want 200 ok", status, body)
		}
	})
	t.Run("readyz", func(t *testing.T) {
		status, body := get(t, d.ops, "", "/readyz")
		if status != http.StatusOK || !strings.Contains(body, `"ok"`) {
			t.Errorf("/readyz = %d %s, want 200 ok", status, body)
		}
	})
	t.Run("metrics", func(t *testing.T) {
		status, body := get(t, d.ops, "", "/metrics")
		if status != http.StatusOK {
			t.Fatalf("/metrics = %d", status)
		}
		for _, want := range []string{
			`forge_scout_build_info{version="dev"} 1`,
			`forge_scout_store_open_failed{file="data"} 0`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("/metrics lacks %s", want)
			}
		}
	})
	t.Run("ops unknown path", func(t *testing.T) {
		status, body := get(t, d.ops, "", "/api/items")
		if status != http.StatusNotFound || envelopeCode(t, body) != "not_found" {
			t.Errorf("ops /api/items = %d %s, want 404 not_found", status, body)
		}
	})
	t.Run("product", func(t *testing.T) {
		status, body := get(t, d.plain, "", "/")
		if status != http.StatusNotFound || envelopeCode(t, body) != "not_found" {
			t.Errorf("product / = %d %s, want 404 not_found", status, body)
		}
		_, metrics := get(t, d.ops, "", "/metrics")
		if want := `forge_scout_http_requests_total{code="404",method="GET",route="/"}`; !strings.Contains(metrics, want) {
			t.Errorf("/metrics lacks %s", want)
		}
	})
	t.Run("data file", func(t *testing.T) {
		if _, err := os.Stat(filepath.Join(dir, store.FileName)); err != nil {
			t.Errorf("data file: %v", err)
		}
	})
	t.Run("data dir holds the store alone", func(t *testing.T) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !strings.Contains(e.Name(), store.FileName) {
				t.Errorf("DATA_DIR holds %s, want the store's files alone", e.Name())
			}
		}
	})
	t.Run("admin socket", func(t *testing.T) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://admin/", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := ownersock.Client(socket).Do(req)
		if err != nil {
			t.Fatalf("admin request: %v", err)
		}
		defer resp.Body.Close()
		var env struct{ Code string }
		if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusNotFound || env.Code != "not_found" {
			t.Errorf("admin / = %d %q, want 404 not_found", resp.StatusCode, env.Code)
		}
	})
	t.Run("health command", func(t *testing.T) {
		p, _, stderr := newProc(map[string]string{"OPS_LISTEN_ADDR": d.ops}, "health")
		if code := run(t.Context(), p); code != 0 {
			t.Errorf("health = %d, want 0; stderr %q", code, stderr)
		}
	})

	if code := d.stop(t); code != 0 {
		t.Fatalf("serve = %d after cancel, want 0:\n%s", code, d.logs)
	}
	if _, err := os.Lstat(socket); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("admin socket after stop: %v, want it removed", err)
	}
	schema, err := store.NewSchema()
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir, schema, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open after stop: %v, want the lock released", err)
	}
	if _, failed := st.Failure(); failed {
		t.Error("the data file does not open after a clean stop")
	}
	if err := st.Close(); err != nil {
		t.Error(err)
	}
}

func TestServeDataFileOutage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, store.FileName), []byte("not a bolt file"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := start(t, localVars(t, dir))

	line, _ := d.logs.find("forge-scout started")
	if line["store"] != "damaged" {
		t.Errorf("start line store = %v, want damaged", line["store"])
	}
	status, body := get(t, d.ops, "", "/healthz")
	if status != http.StatusServiceUnavailable || !strings.Contains(body, "the data file forge-scout.db cannot be opened: damaged") {
		t.Errorf("/healthz = %d %s, want 503 naming the file and damaged", status, body)
	}
	if status, _ := get(t, d.ops, "", "/readyz"); status != http.StatusServiceUnavailable {
		t.Errorf("/readyz = %d, want 503", status)
	}
	_, metrics := get(t, d.ops, "", "/metrics")
	if want := `forge_scout_store_open_failed{file="data"} 1`; !strings.Contains(metrics, want) {
		t.Errorf("/metrics lacks %s", want)
	}
	if status, _ := get(t, d.plain, "", "/"); status != http.StatusNotFound {
		t.Errorf("product / = %d, want the listener serving", status)
	}
	if code := d.stop(t); code != 0 {
		t.Errorf("serve = %d after cancel, want 0", code)
	}
}

// TestAssembleReadyz serves the ops listener alone, so /readyz is read
// before the start sets the status and after the drain begins.
func TestAssembleReadyz(t *testing.T) {
	t.Parallel()
	e, err := readEnv(getenv(localVars(t, t.TempDir())))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	policy, _ := server.HostPolicy("ALLOWED_HOSTS", nil, logger)
	schema, err := store.NewSchema()
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(e.dataDir, schema, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	a, refused := assemble(ctx, &inputs{env: &e, store: st, policy: policy, logger: logger})
	if refused != nil {
		t.Fatalf("assemble refused at %s: %v", refused.stage, refused.err)
	}
	t.Cleanup(func() { _ = a.product.Close(); _ = a.admin.Close() })
	served := make(chan error, 1)
	go func() { served <- httpserver.RunWithOps(ctx, a.ops) }()
	t.Cleanup(func() { cancel(); <-served })
	addr := a.ops.Addr().String()

	for _, step := range []struct {
		name  string
		apply func()
		want  int
	}{
		{"before the start", func() {}, http.StatusServiceUnavailable},
		{"started", func() { a.status.Set(true) }, http.StatusOK},
		{"draining", a.status.BeginDrain, http.StatusServiceUnavailable},
	} {
		step.apply()
		if status, body := get(t, addr, "", "/readyz"); status != step.want {
			t.Errorf("%s: /readyz = %d %s, want %d", step.name, status, body, step.want)
		}
	}
}

func TestServeHostCheck(t *testing.T) {
	t.Parallel()
	vars := localVars(t, t.TempDir())
	vars["ALLOWED_HOSTS"] = " scout.example, ,forge-scout "
	d := start(t, vars)
	listeners := map[string]struct {
		addr, path string
		admitted   int
	}{"product": {d.plain, "/", http.StatusNotFound}, "ops": {d.ops, "/healthz", http.StatusOK}}
	for name, l := range listeners {
		for _, host := range []string{"evil.example", "evil.example:29241", "scout.example.evil"} {
			t.Run(name+" refuses "+host, func(t *testing.T) {
				status, body := get(t, l.addr, host, l.path)
				if status != http.StatusForbidden || envelopeCode(t, body) != "host_not_allowed" {
					t.Errorf("Host %s = %d %s, want 403 host_not_allowed", host, status, body)
				}
			})
		}
		for _, host := range []string{"localhost:29242", "scout.example", "forge-scout:29241", "192.0.2.10", "192.0.2.10:29241", "[2001:db8::1]:29242"} {
			t.Run(name+" admits "+host, func(t *testing.T) {
				if status, body := get(t, l.addr, host, l.path); status != l.admitted {
					t.Errorf("Host %s = %d %s, want %d", host, status, body, l.admitted)
				}
			})
		}
	}
}

// TestServeDropsBadHosts starts with an ALLOWED_HOSTS entry no Host can
// match: the start goes on, one WARN line names the setting and the entry's
// position, never its text, and the other entries are admitted.
func TestServeDropsBadHosts(t *testing.T) {
	t.Parallel()
	vars := localVars(t, t.TempDir())
	vars["ALLOWED_HOSTS"] = "ok.example, ,bad host"
	d := start(t, vars)
	line, ok := d.logs.find("app.setting.refused")
	if !ok || line["level"] != "WARN" || line["setting"] != "ALLOWED_HOSTS" || fmt.Sprint(line["positions"]) != "[3]" {
		t.Errorf("refusal line = %v, want WARN naming ALLOWED_HOSTS at position 3", line)
	}
	if strings.Contains(d.logs.String(), "bad host") {
		t.Error("the log echoes the refused entry")
	}
	if status, body := get(t, d.ops, "ok.example", "/healthz"); status != http.StatusOK {
		t.Errorf("Host ok.example = %d %s, want 200", status, body)
	}
}

func TestServeLogLevel(t *testing.T) {
	t.Parallel()
	t.Run("set", func(t *testing.T) {
		t.Parallel()
		vars := localVars(t, t.TempDir())
		vars["LOG_LEVEL"] = "DEBUG"
		d := start(t, vars)
		if got := d.level.Level(); got != slog.LevelDebug {
			t.Errorf("level = %v, want debug", got)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		t.Parallel()
		vars := localVars(t, t.TempDir())
		vars["LOG_LEVEL"] = "loud"
		d := start(t, vars)
		if got := d.level.Level(); got != slog.LevelInfo {
			t.Errorf("level = %v, want info", got)
		}
		line, ok := d.logs.find("LOG_LEVEL names no level, logging at info")
		if !ok || line["level"] != "WARN" {
			t.Errorf("warning line = %v, want one WARN", line)
		}
		if strings.Contains(d.logs.String(), "loud") {
			t.Error("the log echoes the unknown value")
		}
	})
}

func TestServeRefusesStart(t *testing.T) {
	t.Parallel()
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		set   map[string]string
		stage string
		want  []string
	}{
		"same port":        {map[string]string{"PLAIN_LISTEN_ADDR": "127.0.0.1:17466", "OPS_LISTEN_ADDR": "127.0.0.1:17466"}, "listen_check", []string{"PLAIN_LISTEN_ADDR", "OPS_LISTEN_ADDR"}},
		"unspecified host": {map[string]string{"PLAIN_LISTEN_ADDR": ":17466", "OPS_LISTEN_ADDR": "127.0.0.1:17466"}, "listen_check", []string{"PLAIN_LISTEN_ADDR", "OPS_LISTEN_ADDR"}},
		"relative dir":     {map[string]string{"DATA_DIR": "data"}, "config", []string{"DATA_DIR", "not an absolute path"}},
		"missing dir":      {map[string]string{"DATA_DIR": "/nonexistent-forge-scout"}, "config", []string{"DATA_DIR", "/nonexistent-forge-scout"}},
		"dir is a file":    {map[string]string{"DATA_DIR": notDir}, "config", []string{"DATA_DIR", "not a directory"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			vars := localVars(t, dir)
			maps.Copy(vars, c.set)
			p, logs, _ := newProc(vars)
			if code := run(t.Context(), p); code != 1 {
				t.Errorf("serve = %d, want 1", code)
			}
			line, ok := logs.find("app.server.start_failed")
			if !ok || line["level"] != "ERROR" || line["stage"] != c.stage {
				t.Fatalf("no ERROR app.server.start_failed with stage %s:\n%s", c.stage, logs)
			}
			for _, want := range c.want {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("refusal does not name %q:\n%s", want, logs)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, store.FileName)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("data file after a refused start: %v, want none", err)
			}
		})
	}
}

// TestServeDefaultPorts leaves one listener's variable unset and puts the
// other on that default, so the start check refuses the pair before
// anything binds.
func TestServeDefaultPorts(t *testing.T) {
	t.Parallel()
	for unset, other := range map[string]string{"PLAIN_LISTEN_ADDR": "OPS_LISTEN_ADDR", "OPS_LISTEN_ADDR": "PLAIN_LISTEN_ADDR"} {
		t.Run(unset, func(t *testing.T) {
			t.Parallel()
			vars := localVars(t, t.TempDir())
			delete(vars, unset)
			vars[other] = map[string]string{"PLAIN_LISTEN_ADDR": wantPlain, "OPS_LISTEN_ADDR": wantOps}[unset]
			p, logs, _ := newProc(vars)
			if code := run(t.Context(), p); code != 1 {
				t.Errorf("serve = %d, want 1", code)
			}
			line, ok := logs.find("app.server.start_failed")
			if !ok || line["stage"] != "listen_check" {
				t.Fatalf("refusal = %v, want stage listen_check:\n%s", line, logs)
			}
			for _, want := range []string{unset, other} {
				if !strings.Contains(line["error"].(string), want) {
					t.Errorf("refusal %q does not name %s", line["error"], want)
				}
			}
		})
	}
}

func TestServeRefusesHeldDataFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	schema, err := store.NewSchema()
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir, schema, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	vars := localVars(t, dir)
	p, logs, _ := newProc(vars)
	if code := run(t.Context(), p); code != 1 {
		t.Errorf("serve = %d, want 1", code)
	}
	line, ok := logs.find("app.server.start_failed")
	if !ok || line["stage"] != "store_lock" || line["file"] != "product" || line["setting"] != "DATA_DIR" {
		t.Errorf("refusal = %v, want stage store_lock, file product, setting DATA_DIR", line)
	}
	if !strings.Contains(logs.String(), filepath.Join(dir, store.FileName)) {
		t.Errorf("refusal does not name the file:\n%s", logs)
	}
	if _, err := os.Lstat(vars["ADMIN_SOCKET"]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("admin socket: %v, want none", err)
	}
}

// TestServeClosesOnBindFailure takes each listener's port first, so its
// bind fails after the ones before it bound.
func TestServeClosesOnBindFailure(t *testing.T) {
	t.Parallel()
	for setting, stage := range map[string]string{"PLAIN_LISTEN_ADDR": "listen", "OPS_LISTEN_ADDR": "ops_listen"} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()
			taken, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = taken.Close() })
			dir := t.TempDir()
			vars := localVars(t, dir)
			vars[setting] = taken.Addr().String()
			p, logs, _ := newProc(vars)
			if code := run(t.Context(), p); code != 1 {
				t.Errorf("serve = %d, want 1", code)
			}
			line, ok := logs.find("app.server.start_failed")
			if !ok || line["stage"] != stage || line["setting"] != setting {
				t.Errorf("refusal = %v, want stage %s naming %s", line, stage, setting)
			}
			if _, err := os.Lstat(vars["ADMIN_SOCKET"]); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("admin socket: %v, want it closed", err)
			}
			schema, err := store.NewSchema()
			if err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(dir, schema, slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatalf("Open after a failed start: %v, want the lock released", err)
			}
			_ = st.Close()
		})
	}
}

// TestServeRefusesOpenSocketDir gives the admin socket a directory open to
// group and other, which refuses the start before any listener serves.
func TestServeRefusesOpenSocketDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	vars := localVars(t, dir)
	socketDir := filepath.Dir(vars["ADMIN_SOCKET"])
	if err := os.Mkdir(socketDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socketDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p, logs, _ := newProc(vars)
	if code := run(t.Context(), p); code != 1 {
		t.Errorf("serve = %d, want 1", code)
	}
	var refusals []map[string]any
	for line := range strings.Lines(logs.String()) {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil && m["msg"] == "app.server.start_failed" {
			refusals = append(refusals, m)
		}
	}
	if len(refusals) != 1 {
		t.Fatalf("%d app.server.start_failed records, want 1:\n%s", len(refusals), logs)
	}
	for k, want := range map[string]string{"level": "ERROR", "stage": "admin_socket", "setting": "ADMIN_SOCKET", "code": "mode_too_open"} {
		if refusals[0][k] != want {
			t.Errorf("refusal %s = %v, want %q", k, refusals[0][k], want)
		}
	}
	if _, ok := logs.find("forge-scout started"); ok {
		t.Error("the start line was logged")
	}
	if _, err := os.Lstat(vars["ADMIN_SOCKET"]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("admin socket: %v, want none", err)
	}
}
