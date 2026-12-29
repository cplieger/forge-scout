package wire_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"testing"

	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/httpwire"
)

// TestShortWalksAList reads a list of seven by pages of three, to its end and
// back.
func TestShortWalksAList(t *testing.T) {
	all := []int{1, 2, 3, 4, 5, 6, 7}
	catalog, err := httpwire.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	api, err := httpwire.New(&httpwire.Table{
		Catalog: catalog, Prefix: "/api", Areas: []httpwire.Area{{Name: "numbers", Description: "Numbers."}},
		Endpoints: []httpwire.Endpoint{{
			Name: "numbers.list", Method: http.MethodGet, Path: "/numbers", Access: httpwire.Access{Class: httpwire.Public}, List: true,
			Query: reflect.TypeFor[wire.Query](), Response: reflect.TypeFor[httpwire.List[int]](), Summary: "List", Description: "Lists.",
		}},
	}, []httpwire.Binding{httpwire.Bind("numbers.list", func(_ context.Context, c httpwire.Call[httpwire.None, wire.Query, httpwire.None, httpwire.None]) (httpwire.List[int], error) {
		return wire.Short(&c, all)
	})}, httpwire.WithSchema([]byte(`{"openapi":"3.2.0"}`)))
	if err != nil {
		t.Fatal(err)
	}
	read := func(cursor string) (l httpwire.List[int]) {
		t.Helper()
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/numbers?limit=3&cursor="+url.QueryEscape(cursor), http.NoBody))
		if rec.Code != http.StatusOK {
			t.Fatalf("the page = %d %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	first := read("")
	second := read(first.NextCursor)
	last := read(second.NextCursor)
	for i, tc := range []struct {
		page httpwire.List[int]
		want []int
	}{{first, all[:3]}, {second, all[3:6]}, {last, all[6:]}, {read(last.PrevCursor), all[3:6]}, {read(second.PrevCursor), all[:3]}} {
		if !slices.Equal(tc.page.Items, tc.want) || tc.page.Total != 7 || int(tc.page.Offset) != tc.want[0]-1 {
			t.Errorf("page %d = %+v, want %v", i, tc.page, tc.want)
		}
	}
	if first.PrevCursor != "" || last.NextCursor != "" {
		t.Error("the list goes on beyond its ends")
	}
}
