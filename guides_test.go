package main

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/forge-scout/docs"
)

// apiDocument is what these tests read of the API's document.
type apiDocument struct {
	Paths map[string]map[string]struct {
		Parameters []struct {
			Name string `json:"name"`
			In   string `json:"in"`
		} `json:"parameters"`
		Body struct {
			Content map[string]struct {
				Schema apiShape `json:"schema"`
			} `json:"content"`
		} `json:"requestBody"`
	} `json:"paths"`
	Components struct {
		Schemas map[string]apiShape `json:"schemas"`
	} `json:"components"`
}

type apiShape struct {
	Properties map[string]apiShape `json:"properties"`
	Ref        string              `json:"$ref"`
	Pattern    string              `json:"pattern"`
	Required   []string            `json:"required"`
	Enum       []any               `json:"enum"`
	MinBytes   int                 `json:"x-min-bytes"`
	MaxBytes   int                 `json:"x-max-bytes"`
}

func (d *apiDocument) shape(s apiShape) apiShape {
	if s.Ref == "" {
		return s
	}
	return d.Components.Schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
}

// find answers the call that method and address reach, any method for "". {id} in the
// address stands for itself.
func (d *apiDocument) find(method, address string) (path, verb string) {
	parts := strings.Split(address, "/")
	for path, verbs := range d.Paths {
		at := strings.Split(path, "/")
		if len(at) != len(parts) || slices.ContainsFunc(at, func(p string) bool {
			i := slices.Index(at, p)
			return p != parts[i] && !strings.HasPrefix(p, "{")
		}) {
			continue
		}
		for verb := range verbs {
			if method == "" || strings.EqualFold(verb, method) {
				return path, verb
			}
		}
	}
	return "", ""
}

var (
	// apiAddress is an address of the API in a guide, with the method where one stands before it.
	apiAddress = regexp.MustCompile("(?:(GET|POST|PUT|PATCH|DELETE) )?(?:https://[0-9.:]+)?(/api/[^\\s`\"'|?]*)(?:\\?([^\\s`\"']*))?")
	// apiCall is a command that sends a body.
	apiCall = regexp.MustCompile(`-d '([^']*)' \\\n\s+https://[^/]+(/api/\S+)`)
)

// TestTheGuidesNameCallsThatExist holds every address and every body in the pages written by
// hand to the API's document. An address that ends in / names all calls below it.
func TestTheGuidesNameCallsThatExist(t *testing.T) {
	var doc apiDocument
	if err := json.Unmarshal(docs.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	pages, err := fs.Glob(os.DirFS("."), "docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, page := range append(pages, "README.md") {
		if filepath.Base(page) == "api-reference.md" {
			continue // cmd/wiregen writes it from the same tables
		}
		text, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range apiAddress.FindAllStringSubmatch(string(text), -1) {
			seen++
			method, address, query := m[1], m[2], m[3]
			if strings.HasPrefix(address, "/api/auth/") {
				continue // signing in is the library's own and no part of the document
			}
			if strings.HasSuffix(address, "/") {
				if !slices.ContainsFunc(slices.Collect(maps.Keys(doc.Paths)), func(p string) bool { return strings.HasPrefix(p, address) }) {
					t.Errorf("%s: nothing is below %s", page, address)
				}
				continue
			}
			path, verb := doc.find(method, address)
			if path == "" {
				t.Errorf("%s: %s %s is no call of the API", page, method, address)
				continue
			}
			for pair := range strings.SplitSeq(query, "&") {
				name, _, _ := strings.Cut(pair, "=")
				if name != "" && !slices.ContainsFunc(doc.Paths[path][verb].Parameters, func(p struct {
					Name string `json:"name"`
					In   string `json:"in"`
				},
				) bool {
					return p.In == "query" && p.Name == name
				}) {
					t.Errorf("%s: %s takes no %s", page, address, name)
				}
			}
		}
		for _, m := range apiCall.FindAllStringSubmatch(string(text), -1) {
			doc.holdsBody(t, page, m[2], m[1])
		}
	}
	if seen < 30 {
		t.Errorf("the guides name %d addresses, so the test has stopped seeing them", seen)
	}
}

// holdsBody fails t unless body has the members that the call at address takes, each in its
// form.
func (d *apiDocument) holdsBody(t *testing.T, page, address, body string) {
	t.Helper()
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Errorf("%s: the body for %s: %v", page, address, err)
		return
	}
	path, verb := d.find("", address)
	takes := d.shape(d.Paths[path][verb].Body.Content["application/json"].Schema)
	for _, name := range takes.Required {
		if _, ok := sent[name]; !ok {
			t.Errorf("%s: the body for %s lacks %s", page, address, name)
		}
	}
	for name, v := range sent {
		member, ok := takes.Properties[name]
		if !ok {
			t.Errorf("%s: %s takes no %s", page, address, name)
			continue
		}
		member = d.shape(member)
		if len(member.Enum) > 0 && !slices.Contains(member.Enum, v) {
			t.Errorf("%s: %v is no %s of %s", page, v, name, address)
		}
		if s, ok := v.(string); ok && (len(s) < member.MinBytes || member.MaxBytes > 0 && len(s) > member.MaxBytes || !regexp.MustCompile(member.Pattern).MatchString(s)) {
			t.Errorf("%s: %s of %s does not take %q", page, name, address, s)
		}
	}
}
