package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestCommittedFilesAreCurrent regenerates every output into a temporary
// root and holds each committed file to it byte for byte, so a table or
// type change with no regeneration fails here as well as in CI's drift
// step.
func TestCommittedFilesAreCurrent(t *testing.T) {
	root := t.TempDir()
	if err := generate(t.Context(), root); err != nil {
		t.Fatalf("generate: %v", err)
	}
	var outputs []string
	if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			outputs = append(outputs, rel)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(outputs) < 4 {
		t.Fatalf("generate wrote %v, want the document, the two reference pages and the client", outputs)
	}
	for _, rel := range outputs {
		fresh, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		kept, err := os.ReadFile(filepath.Join("..", "..", rel))
		if err != nil || !bytes.Equal(fresh, kept) {
			t.Errorf("%s is not current (%v); run go run ./cmd/wiregen from the module root and commit the result", rel, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join("..", "..", clientDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(root, clientDir, e.Name())); err != nil {
			t.Errorf("%s/%s is committed but not generated", clientDir, e.Name())
		}
	}
}
