package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// offer is what an answer says of one call.
type offer struct {
	Call, Blocked string
	MayWrite      string `json:"may_write"`
	Methods       []string
}

// offers are those of each row of a list, by its id, as "pulls.close" or with why not, as
// "pulls.close: own_account_needed".
func (p *person) offers(t *testing.T, list string) map[string][]string {
	t.Helper()
	var l struct {
		Items []struct {
			ID     string
			Offers []offer
		}
	}
	if a := p.do(t, http.MethodGet, list+"?offers=true", nil, &l); a.status != http.StatusOK {
		t.Fatalf("%s = %d %s", list, a.status, a.body)
	}
	all := map[string][]string{}
	for _, i := range l.Items {
		all[i.ID] = told(i.Offers)
	}
	return all
}

func told(offers []offer) (all []string) {
	for _, o := range offers {
		text := o.Call
		if o.Blocked != "" {
			text += ": " + o.Blocked
		}
		all = append(all, text)
	}
	slices.Sort(all)
	return all
}

// offered holds what a list says of the row id to want, as in [person.offers].
func (p *person) offered(t *testing.T, list, id string, want ...string) {
	t.Helper()
	if got := p.offers(t, list)[id]; !slices.Equal(got, want) {
		t.Errorf("%s offers %q for %s, want %q", list, got, id, want)
	}
}

// refusedAsOffered makes each call that a list says is refused for the issue id, and wants
// the same answer.
func (p *person) refusedAsOffered(t *testing.T, id, code string) {
	t.Helper()
	p.offered(t, "/issues", id, "issues.close: "+code, "issues.labels: "+code)
	for path, body := range map[string]any{"/close": nil, "/labels": m{"add": []string{"bug"}, "remove": []string{}}} {
		if a := p.do(t, http.MethodPost, "/issues/"+id+path, body, nil); a.code(t) != code {
			t.Errorf("%s = %d %s, and the list says %s", path, a.status, a.body, code)
		}
	}
}

// plain reads a list as most programs do, which has no offers.
func (p *person) plain(t *testing.T, list string) {
	t.Helper()
	if a := p.do(t, http.MethodGet, list, nil, nil); a.status != http.StatusOK || strings.Contains(a.body, `"offers"`) {
		t.Errorf("%s, not asked for the offers = %d %s", list, a.status, a.body)
	}
}
