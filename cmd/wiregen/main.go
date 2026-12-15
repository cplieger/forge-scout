// Command wiregen writes forge-scout's OpenAPI document, its reference
// pages and the TypeScript client from the API table. Run it from the
// module root; CI runs it and fails on any difference from the committed
// files.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cplieger/access/fleet"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/wiregen/v3"
)

// The outputs, relative to the module root.
const (
	documentPath  = "docs/openapi.json"
	referenceHTML = "docs/api-reference.html"
	referenceMD   = "docs/api-reference.md"
	clientDir     = "web/src/api"
)

func main() {
	if err := generate(context.Background(), "."); err != nil {
		fmt.Fprintln(os.Stderr, "wiregen:", err)
		os.Exit(1)
	}
}

// generate writes every output under root.
func generate(ctx context.Context, root string) error {
	catalog, err := httpwire.NewCatalog(wire.Specs(), fleet.Specs())
	if err != nil {
		return err
	}
	table, err := httpwire.Derive(wirespec.Table(catalog), (*fleet.Guard)(nil).Codes)
	if err != nil {
		return err
	}
	r := wiregen.Registry{
		Table: table,
		OpenAPI: wiregen.OpenAPIInfo{
			Title: "forge-scout", Version: "4",
			Description: "The pull requests, issues, failing workflows and code-scanning alerts that wait on you across your forges, and the acts forge-scout sends on them.",
		},
		Enums: []wiregen.EnumRef{wiregen.StringEnum[health.Level](), wiregen.StringEnum[health.FactKind]()},
	}
	for _, t := range wire.Enums() {
		r.Enums = append(r.Enums, wiregen.EnumRef{Type: wiregen.TypeOf(t)})
	}
	for _, t := range chartdata.WireEnums() {
		r.Enums = append(r.Enums, wiregen.EnumRef{Type: wiregen.TypeOf(t)})
	}
	at := func(p string) string { return filepath.Join(root, p) }
	return r.Generate(ctx, wiregen.WithTSDir(at(clientDir)), wiregen.WithOpenAPIFiles(at(documentPath)),
		wiregen.WithReferenceFiles(at(referenceHTML), at(referenceMD)))
}
