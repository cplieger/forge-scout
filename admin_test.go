package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// admin runs one of the commands for the server over vars.
func admin(t *testing.T, vars map[string]string, args ...string) (code int, secret, said string) {
	t.Helper()
	p, _, stderr := newProc(vars, append([]string{"admin"}, args...)...)
	out := &bytes.Buffer{}
	p.stdout = out
	code = run(t.Context(), p)
	return code, strings.TrimSpace(out.String()), stderr.String()
}

// TestAdmin helps an owner who has lost their password, and gives a program a key.
func TestAdmin(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	vars["ADMIN_SOCKET"] = filepath.Join(t.TempDir(), "elsewhere", "admin.sock")
	if code, secret, said := admin(t, vars, "setup-token"); code != 1 || secret != "" || said == "" {
		t.Errorf("with no server = %d, %q, %q", code, secret, said)
	}
	p := signedIn(t, vars)
	info, err := os.Stat(filepath.Dir(vars["ADMIN_SOCKET"]))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the folder of the socket = %v, %v, want it forge-scout's alone", info, err)
	}
	if code, _, said := admin(t, vars, "setup-token"); code != 1 {
		t.Errorf("a setup token after the setup = %d, %q", code, said)
	}
	code, password, said := admin(t, vars, "temporary-password", "kim@example.org")
	if code != 0 || password == "" || strings.Contains(said, password) {
		t.Fatalf("the temporary password = %d, %q", code, said)
	}
	if a := p.do(t, http.MethodGet, "/connections", nil, nil); a.status != http.StatusUnauthorized {
		t.Errorf("the old sign-in after it = %d %s", a.status, a.body)
	}
	p.header = page.Clone()
	if a := p.do(t, http.MethodPost, "/auth/login/password", m{"username": "kim@example.org", "password": password}, nil); a.status != http.StatusOK || strings.Contains(a.body, password) {
		t.Errorf("a sign-in with it = %d %s", a.status, a.body)
	}
	code, key, said := admin(t, vars, "create-key", "--label", "a program", "--right", "view")
	if code != 0 || key == "" {
		t.Fatalf("the key = %d, %q", code, said)
	}
	p.header = http.Header{"Authorization": {"Bearer " + key}}
	if a := p.do(t, http.MethodGet, "/connections", nil, nil); a.status != http.StatusOK {
		t.Errorf("the list with the key = %d %s", a.status, a.body)
	}
	if a := p.do(t, http.MethodPost, "/connections/refresh", m{}, nil); a.status != http.StatusForbidden {
		t.Errorf("a right the key does not have = %d %s", a.status, a.body)
	}
	if text := p.logs.String(); strings.Contains(text, password) || strings.Contains(text, key) || !strings.Contains(text, "access.admin.done") {
		t.Error("the log holds a secret, or no line of the commands")
	}
	if code, _, said := admin(t, vars, "no-such-thing"); code != 2 || !strings.Contains(said, "forge-scout admin create-key") {
		t.Errorf("a wrong command = %d, %q", code, said)
	}
}

// TestNoCommandsWithoutASocket has something else stand where the socket goes.
func TestNoCommandsWithoutASocket(t *testing.T) {
	t.Parallel()
	vars := local(t.TempDir())
	if err := os.WriteFile(filepath.Join(vars["DATA_DIR"], "admin"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p := signedIn(t, vars)
	if line, ok := p.logs.find("app.admin.unavailable"); !ok || line["level"] != "ERROR" {
		t.Errorf("the log = %v, want it to say so", line)
	}
}
