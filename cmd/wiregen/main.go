// Command wiregen writes the API's OpenAPI document and its reference pages from
// the table that serves the calls. Run it from the module root.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/wiregen/v3"
)

func main() {
	if err := generate(context.Background(), "."); err != nil {
		fmt.Fprintln(os.Stderr, "wiregen:", err)
		os.Exit(1)
	}
}

// generate writes every file below root.
func generate(ctx context.Context, root string) error {
	table, err := httpwire.Derive(wirespec.Table(nil), func(httpwire.Access) []errcode.Code { return nil })
	if err != nil {
		return err
	}
	r := wiregen.Registry{
		Table: table,
		OpenAPI: wiregen.OpenAPIInfo{
			Title:       "forge-scout",
			Description: "What waits for you across your forges: pull requests, issues, failing workflows and security findings, and what you can do about each.",
		},
	}
	at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	return r.Generate(ctx, wiregen.WithOpenAPIFiles(at("internal/wirespec/openapi.gen.json"), at("docs/openapi.json")),
		wiregen.WithReferenceFiles(at("internal/wirespec/reference.gen.html"), at("docs/api-reference.gen.md")), wiregen.WithRequireJSONTags(true))
}
