package admin_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/cplieger/forge-scout/internal/admin"
	"github.com/cplieger/go/filesafe"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
)

func TestListenRefusesAnOpenDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	ln, err := admin.Listen(filepath.Join(dir, "admin.sock"), slog.New(slog.DiscardHandler))
	if !errors.Is(err, filesafe.ErrModeTooOpen) {
		if ln != nil {
			_ = ln.Close()
		}
		t.Fatalf("Listen = %v, want filesafe.ErrModeTooOpen", err)
	}
}

func TestSocketAnswersNotFound(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "run", "admin.sock")
	logger := slog.New(slog.DiscardHandler)
	ln, err := admin.Listen(path, logger)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	srv := admin.Server(logger)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no socket at the path: %v", err)
	}
	t.Run("not found", func(t *testing.T) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://admin/refresh", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := ownersock.Client(path).Do(req)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("status = %d, want 404", resp.StatusCode)
		}
		var env httpserver.ErrorResponse
		if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if env.Code != "not_found" {
			t.Errorf("code = %q, want not_found", env.Code)
		}
	})

	if err := srv.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Serve = %v, want http.ErrServerClosed", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("socket after close: %v, want it removed", err)
	}
}
