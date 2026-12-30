package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestEveryKindOfAChangeIsAList holds each kind of a change of the store to a read
// that names it, so that no page misses one.
func TestEveryKindOfAChangeIsAList(t *testing.T) {
	document, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{}
	for _, all := range regexp.MustCompile(`"x-changes": \[([^\]]*)\]`).FindAllStringSubmatch(string(document), -1) {
		for list := range strings.SplitSeq(all[1], ",") {
			named[strings.Trim(list, "\" \n")] = true
		}
	}
	files, err := filepath.Glob(filepath.Join("..", "..", "internal", "keep", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	kinds := 0
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range regexp.MustCompile(`\bChanged[A-Z]\w* += "(\w+)"`).FindAllStringSubmatch(string(text), -1) {
			if kinds++; !named[kind[1]] {
				t.Errorf("%s tells of %q, and no read names it in Changes", filepath.Base(f), kind[1])
			}
		}
	}
	if kinds < 12 || !named["settings"] {
		t.Errorf("%d kinds are found, and the reads name %v", kinds, named)
	}
}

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
		t.Fatalf("generate wrote %v, want the document and the reference page, each twice", outputs)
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
}
