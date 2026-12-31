package main

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

// held lets a request through once answers is closed, and tells of each.
type held struct{ asked, answers chan struct{} }

func (h held) RoundTrip(r *http.Request) (*http.Response, error) {
	h.asked <- struct{}{}
	<-h.answers
	return http.DefaultTransport.RoundTrip(r)
}

// site is one GitHub that shows each account what that one sees: a fake for each token.
type site struct {
	behind map[string]*httputil.ReverseProxy
	url    string
	wrote  []string
	mu     sync.Mutex
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{behind: map[string]*httputil.ReverseProxy{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		of := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		to := s.behind[of]
		if r.Method == http.MethodPatch {
			s.wrote = append(s.wrote, of)
			body, _ := io.ReadAll(r.Body)
			for other, sees := range s.behind { // a change that one makes the others see
				if again := r.Clone(r.Context()); other != of {
					again.Body = io.NopCloser(bytes.NewReader(body))
					sees.ServeHTTP(httptest.NewRecorder(), again)
				}
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		s.mu.Unlock()
		if to == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		to.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

// account is what login sees with the token tok: the team's repository, and one of
// their own.
func (s *site) account(t *testing.T, tok, login string, id int64, issues ...githubtest.Issue) {
	t.Helper()
	f := githubtest.New(t, forgeapi.ProductGHES)
	f.SetUser(&githubtest.User{Login: login, ID: id})
	org := forgeapi.Owner{Login: "team", ForgeID: 90, Kind: forgeapi.OwnerOrg}
	f.Owners.Add(org)
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: org, DefaultBranch: "main", HasIssues: true, Push: true, MergeCommit: true})
	f.AddRepo(&githubtest.Repo{Name: "own", ID: 100 + id, Private: true, Owner: forgeapi.Owner{Login: login, ForgeID: id, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true, Push: true, MergeCommit: true})
	for _, is := range issues {
		in := "team/app"
		if is.Number > 10 {
			in = login + "/own"
		}
		is.ID, is.AuthorType, is.State, is.CreatedAt, is.UpdatedAt = int64(is.Number), "User", "open", time.Now().Add(-time.Hour), time.Now().Add(-time.Hour)
		f.Issues.Add(in, &is)
	}
	conn, _ := f.Connection()
	at, err := url.Parse(conn.WebBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.behind[tok] = httputil.NewSingleHostReverseProxy(at)
	s.mu.Unlock()
}

// lastWrite is the token that changed something last.
func (s *site) lastWrite() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.wrote) == 0 {
		return ""
	}
	return s.wrote[len(s.wrote)-1]
}

// invite is a second person of the app, with rights.
func (p *person) invite(t *testing.T, name string, rights ...string) *person {
	t.Helper()
	var made struct{ Token string }
	if a := p.do(t, http.MethodPost, "/auth/invites", m{"username": name, "rights": rights}, &made); a.status != http.StatusCreated {
		t.Fatalf("the invitation of %s = %d %s", name, a.status, a.body)
	}
	q := &person{daemon: p.daemon, header: page.Clone()}
	a := q.do(t, http.MethodPost, "/auth/invite/password", m{"token": made.Token, "password": "another long passphrase"}, nil)
	if a.status != http.StatusOK {
		t.Fatalf("%s comes in = %d %s", name, a.status, a.body)
	}
	q.header = cookie(t, a, page)
	q.header.Set("Account-Expect", a.header.Get("Account-Hint"))
	return q
}

// waiting are the reasons that p has, as "assigned 1 mine".
func (p *person) waiting(t *testing.T, query ...string) (all []string) {
	t.Helper()
	var l struct {
		Items []struct {
			Reason string
			Number int
			Mine   bool
		}
	}
	if a := p.do(t, http.MethodGet, "/needs"+strings.Join(query, ""), nil, &l); a.status != http.StatusOK {
		t.Fatalf("needs = %d %s", a.status, a.body)
	}
	for _, n := range l.Items {
		text := n.Reason + " " + strconv.Itoa(n.Number)
		if n.Mine {
			text += " mine"
		}
		all = append(all, text)
	}
	slices.Sort(all)
	return all
}

// issues are those p sees, by number with their ids.
func (p *person) issues(t *testing.T) map[int]string {
	t.Helper()
	var l struct {
		Items []struct {
			ID     string
			Number int
		}
	}
	if a := p.do(t, http.MethodGet, "/issues", nil, &l); a.status != http.StatusOK {
		t.Fatalf("issues = %d %s", a.status, a.body)
	}
	all := map[int]string{}
	for _, i := range l.Items {
		all[i.Number] = i.ID
	}
	return all
}

const anns, bens = "ghp_a-token-of-ann", "ghp_a-token-of-ben"

// teamAt is one site with two people of one team, ann, who has every right, and ben, and
// eve, who has no account there. Ann has connected hers and named the team.
func teamAt(t *testing.T) (s *site, ann, ben, eve *person) {
	t.Helper()
	s = newSite(t)
	team := []githubtest.Issue{{Number: 1, Title: "for ann", Author: "her", Assignees: []string{"ann"}}, {Number: 2, Title: "of ben", Author: "ben"}, {Number: 4, Title: "for ben", Author: "her", Assignees: []string{"ben"}}}
	s.account(t, anns, "ann", 1, append(team, githubtest.Issue{Number: 13, Title: "nobody's business", Author: "ann"})...)
	s.account(t, bens, "ben", 2, append(team, githubtest.Issue{Number: 14, Title: "his own", Author: "ben"})...)

	ann = signedIn(t, local(t.TempDir()))
	if a := ann.connect(t, "team", s.url, anns, "team"); a.status != http.StatusOK {
		t.Fatalf("ann connects = %d %s", a.status, a.body)
	}
	return s, ann, ann.invite(t, "ben@example.org", "view", "triage"), ann.invite(t, "eve@example.org", "view", "triage")
}

// TestTwoPeopleWorkBesideEachOther has ben connect an account of his own beside ann's.
// Each sees what is theirs and what is the team's, and nobody acts as somebody else.
func TestTwoPeopleWorkBesideEachOther(t *testing.T) {
	t.Parallel()
	s, ann, ben, eve := teamAt(t)
	unasked, elsewhere := hub(t, "ben", 2)
	for what, a := range map[string]*answer{
		"an address nobody has connected": ben.connect(t, "ben", elsewhere, bens), "an owner that all would see": ben.connect(t, "ben", s.url, bens, "ben"), "an account of ann's": ben.connect(t, "team", s.url, bens, "team"),
		"the end of ann's":             ben.do(t, http.MethodDelete, "/forges/team?version="+ben.connection(t, "team").Version, nil, nil),
		"another name of ann's":        ben.do(t, http.MethodPut, "/connections/team", m{"name": "x", "owners": []string{"team"}, "whose": "somebody"}, nil, "If-Match", `"`+ben.connection(t, "team").Tag+`"`),
		"ann's account as everybody's": ann.do(t, http.MethodPut, "/connections/team", m{"name": "x", "owners": []string{"team"}, "whose": "nobody"}, nil, "If-Match", `"`+ann.connection(t, "team").Tag+`"`),
	} {
		if a.status != http.StatusForbidden || a.code(t) != "auth_right_required" && a.code(t) != "connection_belongs_to_somebody" {
			t.Errorf("%s = %d %s, want it refused", what, a.status, a.body)
		}
	}
	if n := len(unasked.Requests()); n != 0 {
		t.Errorf("the address that nobody has connected was asked %d times", n)
	}
	if a := ben.connect(t, "ben", s.url, bens); a.status != http.StatusOK {
		t.Fatalf("ben connects = %d %s", a.status, a.body)
	}
	var made struct{ Key string }
	if a := ann.do(t, http.MethodPost, "/auth/apikeys", m{"label": "looks", "rights": []string{"view"}}, &made); a.status != http.StatusCreated {
		t.Fatalf("ann's key = %d %s", a.status, a.body)
	}
	key := &person{daemon: ann.daemon, header: http.Header{"Authorization": {"Bearer " + made.Key}}}
	if a := key.do(t, http.MethodPut, "/connections/team", m{"name": "x", "owners": []string{"team"}, "whose": "mine"}, nil, "If-Match", `"`+ann.connection(t, "team").Tag+`"`); a.status != http.StatusForbidden {
		t.Errorf("ann's key, which may only look, changes her account = %d %s", a.status, a.body)
	}
	own := ben.connection(t, "ben")
	if a := ben.do(t, http.MethodPut, "/connections/ben", m{"name": "x", "owners": []string{"ben"}, "whose": "mine"}, nil, "If-Match", `"`+own.Tag+`"`); a.status != http.StatusForbidden {
		t.Errorf("ben names an owner that all would see = %d %s", a.status, a.body)
	}
	if a := ben.do(t, http.MethodPut, "/connections/ben", m{"name": "ben's", "owners": []string{}, "whose": "mine"}, &own, "If-Match", `"`+own.Tag+`"`); a.status != http.StatusOK || own.Name != "ben's" {
		t.Errorf("ben's own name for his account = %d %s", a.status, a.body)
	}
	for what, a := range map[string]*answer{
		"names his private repositories for all": ann.do(t, http.MethodPut, "/connections/ben", m{"name": "x", "owners": []string{"ben"}, "whose": "somebody"}, nil, "If-Match", `"`+own.Tag+`"`),
		"leads his token elsewhere":              ann.connect(t, "ben", elsewhere, ""),
		"sends his draft":                        ann.connect(t, "ben", s.url, "", "ben"),
	} {
		if a.status != http.StatusForbidden || a.code(t) != "connection_belongs_to_somebody" {
			t.Errorf("ann, who may change every connection, %s = %d %s", what, a.status, a.body)
		}
	}
	if c := ann.connection(t, "ben"); c.Whose != "somebody" || c.Person != "ben@example.org" {
		t.Errorf("ben's account for ann = %+v", c)
	}

	settled := func(p *person, want ...string) {
		t.Helper()
		var got []string
		for deadline := time.Now().Add(30 * time.Second); !slices.Equal(got, want); time.Sleep(20 * time.Millisecond) {
			if got = p.waiting(t); time.Now().After(deadline) {
				t.Fatalf("what waits = %q, want %q", got, want)
			}
		}
	}
	settled(ann, "assigned 1 mine", "from_someone_else 1", "from_someone_else 2", "from_someone_else 4")
	settled(ben, "assigned 4 mine", "from_someone_else 1", "from_someone_else 4")
	settled(eve, "from_someone_else 1", "from_someone_else 2", "from_someone_else 4")

	if got := ann.waiting(t, "?mine=true"); !slices.Equal(got, []string{"assigned 1 mine"}) {
		t.Errorf("what is ann's alone = %q", got)
	}

	hers, his := ann.issues(t), ben.issues(t)
	if len(hers) != 4 || hers[13] == "" || len(his) != 4 || his[14] == "" || len(eve.issues(t)) != 3 {
		t.Fatalf("ann sees %v, ben %v and eve %v", hers, his, eve.issues(t))
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/issues/" + hers[13], nil},
		{http.MethodPost, "/issues/" + hers[13] + "/close", nil},
		{http.MethodPost, "/issues/" + hers[13] + "/reopen", nil},
		{http.MethodPost, "/issues/" + hers[13] + "/labels", m{"add": []string{"bug"}, "remove": []string{}}},
	} {
		if a := ben.do(t, c.method, c.path, c.body, nil); a.status != http.StatusNotFound || strings.Contains(a.body, "business") {
			t.Errorf("%s %s by ben = %d %s, want it unknown", c.method, c.path, a.status, a.body)
		}
	}

	if a := ben.do(t, http.MethodPost, "/issues/"+his[1]+"/close", nil, nil); a.status != http.StatusOK || s.lastWrite() != bens {
		t.Errorf("ben closes = %d %s, sent with %q", a.status, a.body, s.lastWrite())
	}
	if left := ann.issues(t); left[1] != "" {
		t.Errorf("after ben has closed it ann sees %v, want it gone at once, though only her account reads it", left)
	}
	if a := ann.do(t, http.MethodPost, "/issues/"+hers[1]+"/reopen", nil, nil); a.status != http.StatusOK || s.lastWrite() != anns {
		t.Errorf("ann opens again what ben closed = %d %s, sent with %q", a.status, a.body, s.lastWrite())
	}
	if a := eve.do(t, http.MethodPost, "/issues/"+his[2]+"/close", nil, nil); a.status != http.StatusForbidden || a.code(t) != "own_account_needed" {
		t.Errorf("eve, who has no account there, closes = %d %s", a.status, a.body)
	}
	eve.refusedAsOffered(t, his[2], "own_account_needed")
	ben.offered(t, "/issues", his[2], "issues.close", "issues.labels")
	if a := eve.do(t, http.MethodGet, "/issues/"+his[2], nil, nil); a.status != http.StatusOK {
		t.Errorf("eve reads what is the team's = %d %s", a.status, a.body)
	}
	for _, press := range []string{"close", "reopen"} {
		if a := ann.do(t, http.MethodPost, "/issues/"+hers[13]+"/"+press, nil, nil); a.status != http.StatusOK {
			t.Errorf("ann, on her own: %s = %d %s", press, a.status, a.body)
		}
	}
	if a := ben.do(t, http.MethodPost, "/issues/"+hers[13]+"/reopen", nil, nil); a.status != http.StatusNotFound {
		t.Errorf("ben opens again what ann closed for herself = %d %s", a.status, a.body)
	}
	for who, p := range map[string]*person{"ann": ann, "ben": ben} {
		var log struct{ Items []action }
		if a := p.do(t, http.MethodGet, "/actions", nil, &log); a.status != http.StatusOK || strings.Contains(a.body, "business") != (who == "ann") || !strings.Contains(a.body, "for ann") {
			t.Errorf("the log for %s = %d %s", who, a.status, a.body)
		}
	}

	t.Run("ben leaves", func(t *testing.T) { leaves(t, ann, eve, s, bens) })
}

// leaves takes ben's account in the app away: what his account at the site brought alone
// is nobody's then, and nobody acts with it before ann takes it.
func leaves(t *testing.T, ann, eve *person, s *site, bens string) {
	var users []struct {
		Username string
		ID       int64
	}
	if a := ann.do(t, http.MethodGet, "/auth/users", nil, &users); a.status != http.StatusOK {
		t.Fatalf("the people = %d %s", a.status, a.body)
	}
	for _, u := range users {
		if u.Username == "ben@example.org" {
			if a := ann.do(t, http.MethodDelete, fmt.Sprintf("/auth/users/%d", u.ID), nil, nil); a.status != http.StatusNoContent {
				t.Fatalf("ben goes = %d %s", a.status, a.body)
			}
		}
	}
	if a := ann.do(t, http.MethodGet, "/status", nil, nil); !strings.Contains(a.body, `"connection_without_person"`) {
		t.Errorf("the status = %s, want it to tell of the account", a.body)
	}
	c := ann.connection(t, "ben")
	if c.Whose != "nobody" {
		t.Errorf("ben's account = %+v, want it nobody's", c)
	}
	if a := eve.do(t, http.MethodPut, "/connections/ben", m{"name": "", "owners": []string{}, "whose": "mine"}, nil, "If-Match", `"`+c.Tag+`"`); a.status != http.StatusForbidden {
		t.Errorf("eve takes ben's account = %d %s", a.status, a.body)
	}
	if a := ann.do(t, http.MethodPut, "/connections/ben", m{"name": "", "owners": []string{}, "whose": "everybody"}, nil, "If-Match", `"`+c.Tag+`"`); a.status != http.StatusOK {
		t.Fatalf("ben's account for everybody = %d %s", a.status, a.body)
	}
	if got := eve.waiting(t); !slices.Contains(got, "assigned 4") {
		t.Errorf("for eve waits %q, want what everybody's account is assigned to", got)
	}
	if a := ann.do(t, http.MethodPut, "/connections/ben", m{"name": "", "owners": []string{}, "whose": "mine"}, nil, "If-Match", `"`+ann.connection(t, "ben").Tag+`"`); a.status != http.StatusForbidden || a.code(t) != "connection_belongs_to_somebody" {
		t.Errorf("ann takes everybody's account = %d %s", a.status, a.body)
	}
	at := eve.issues(t)
	if at[14] == "" {
		t.Fatalf("eve sees %v, want what an account for everybody brings", at)
	}
	if a := eve.do(t, http.MethodPost, "/issues/"+at[2]+"/close", nil, nil); a.status != http.StatusOK || s.lastWrite() != bens {
		t.Errorf("eve closes with everybody's account = %d %s", a.status, a.body)
	}
}

// TestWhatOnlyTheRightAllows sends each call that takes a draft as ben, who may not change
// the connections: with an address, an address for programs and a reach that nobody has
// connected, and with ann's key and her token. Nothing is asked for him.
func TestWhatOnlyTheRightAllows(t *testing.T) {
	t.Parallel()
	s, _, ben, _ := teamAt(t)
	unasked, elsewhere := hub(t, "ben", 2)
	draft := func(change m) m {
		c := m{"web_url": s.url, "kind": "github", "name": "", "owners": []string{}, "home_network": true}
		maps.Copy(c, change)
		return c
	}
	for what, tc := range map[string]struct {
		change m
		key    string
		code   string
	}{
		"another address":              {m{"web_url": elsewhere}, "ben", "auth_right_required"},
		"another address for programs": {m{"api_url": elsewhere + "/api/v3"}, "ben", "auth_right_required"},
		"another reach":                {m{"home_network": false}, "ben", "auth_right_required"},
		"another App for the site":     {m{"client_id": "Iv23li-of-ben"}, "ben", "auth_right_required"},
		"ann's key and her token":      {m{"keep_token": true}, "team", "connection_belongs_to_somebody"},
	} {
		for _, call := range []string{"detect", "test", "connect"} {
			body := m{"connection": draft(tc.change)}
			if call == "detect" && tc.key == "team" {
				continue
			}
			if call != "detect" {
				body["key"] = tc.key
				if tc.change["keep_token"] == nil {
					body["token"] = bens
				}
			}
			if call == "connect" {
				body["test_ticket"] = "x"
			}
			if a := ben.do(t, http.MethodPost, "/forges/"+call, body, nil); a.status != http.StatusForbidden || a.code(t) != tc.code {
				t.Errorf("%s with %s = %d %s, want %s", call, what, a.status, a.body, tc.code)
			}
		}
	}
	if n := len(unasked.Requests()); n != 0 {
		t.Errorf("the address that nobody has connected was asked %d times", n)
	}
	if a := ben.connect(t, "ben", s.url, bens); a.status != http.StatusOK {
		t.Fatalf("ben connects = %d %s", a.status, a.body)
	}
	end := "/forges/ben?version=" + ben.connection(t, "ben").Version
	for i := range 2 { // the answer of the first can be lost
		if a := ben.do(t, http.MethodDelete, end, nil, nil); a.status != http.StatusOK {
			t.Errorf("ben removes his account, time %d = %d %s", i+1, a.status, a.body)
		}
	}
}

// TestOnePersonAloneNoticesNothing mutes what waits, names an owner later and gives the
// account to everybody: what is muted stays that, nothing old is new, and the reasons keep
// their order.
func TestOnePersonAloneNoticesNothing(t *testing.T) {
	t.Parallel()
	p := signedIn(t, local(t.TempDir()))
	f, web := hub(t, "me", 1)
	old := time.Now().Add(-40 * 24 * time.Hour)
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "old", Author: "her", AuthorType: "User", State: "open", Assignees: []string{"me"}, CreatedAt: old, UpdatedAt: old})
	if a := p.connect(t, "home", web, token); a.status != http.StatusOK {
		t.Fatalf("connect = %d %s", a.status, a.body)
	}
	waits := func(want string) (ids map[string]m) {
		t.Helper()
		var got string
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			got, ids = "", map[string]m{}
			for _, muted := range []string{"false", "true"} {
				var l struct {
					Items []struct {
						ID, Mark, Reason string
						New              bool
					}
				}
				if a := p.do(t, http.MethodGet, "/needs?muted="+muted, nil, &l); a.status != http.StatusOK {
					t.Fatalf("needs = %d %s", a.status, a.body)
				}
				for _, n := range l.Items {
					ids[n.Reason] = m{"id": n.ID, "mark": n.Mark}
					got += n.Reason
					if n.New {
						got += " new"
					}
					got += "; "
				}
				got += "| "
			}
			if got == want {
				return ids
			}
			if time.Now().After(deadline) {
				t.Fatalf("waits %q, want %q", got, want)
			}
		}
	}
	for reason, id := range waits("assigned; idle; | | ") {
		if a := p.do(t, http.MethodPost, "/needs/mute", id, nil); a.status/100 != 2 {
			t.Fatalf("the mute of %s = %d %s", reason, a.status, a.body)
		}
	}
	waits("| assigned; idle; | ")
	save := func(whose string) {
		t.Helper()
		if a := p.do(t, http.MethodPut, "/connections/home", m{"name": "x", "owners": []string{"me"}, "whose": whose}, nil, "If-Match", `"`+p.connection(t, "home").Tag+`"`); a.status != http.StatusOK {
			t.Fatalf("%s = %d %s", whose, a.status, a.body)
		}
	}
	save("mine")
	waits("from_someone_else; | assigned; idle; | ")
	save("everybody")
	waits("from_someone_else; | assigned; idle; | ")
	var l struct{ Items []struct{ Reasons []string } }
	if a := p.do(t, http.MethodGet, "/issues", nil, &l); a.status != http.StatusOK || len(l.Items) != 1 || !slices.Equal(l.Items[0].Reasons, []string{"assigned", "from_someone_else", "idle"}) {
		t.Errorf("the issue = %d %s", a.status, a.body)
	}
}

// TestWhatWasEverybodysEndsAtOnce takes the owner off a connection, and ends one, whose
// site does not answer any more: eve reads nothing of the team by then, though accounts of
// ann and ben still keep some of it.
func TestWhatWasEverybodysEndsAtOnce(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(t *testing.T, ann *person) *answer{
		"the owner is taken off": func(t *testing.T, ann *person) *answer {
			t.Helper()
			return ann.do(t, http.MethodPut, "/connections/team", m{"name": "x", "owners": []string{}, "whose": "mine"}, nil, "If-Match", `"`+ann.connection(t, "team").Tag+`"`)
		},
		"the connection is ended": func(t *testing.T, ann *person) *answer {
			t.Helper()
			return ann.do(t, http.MethodDelete, "/forges/team?version="+ann.connection(t, "team").Version, nil, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, ann, ben, eve := teamAt(t)
			if a := ben.connect(t, "ben", s.url, bens); a.status != http.StatusOK {
				t.Fatalf("ben connects = %d %s", a.status, a.body)
			}
			for deadline := time.Now().Add(30 * time.Second); len(eve.waiting(t)) != 3 || ben.issues(t)[14] == "" || ann.issues(t)[13] == ""; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("eve has %q, ben sees %v", eve.waiting(t), ben.issues(t))
				}
			}
			s.mu.Lock()
			clear(s.behind)
			s.mu.Unlock()
			if a := end(t, ann); a.status != http.StatusOK {
				t.Fatalf("%s = %d %s", name, a.status, a.body)
			}
			if waits, issues := eve.waiting(t), eve.issues(t); len(waits)+len(issues) != 0 {
				t.Errorf("eve still has %q and sees %v", waits, issues)
			}
		})
	}
}

// TestASaveAsksAgainWhoMay has ben connect his account while ann ends the only connection
// at that site: nobody with the right has it connected by then.
func TestASaveAsksAgainWhoMay(t *testing.T) {
	t.Parallel()
	s, ann, ben, _ := teamAt(t)
	body := m{"key": "ben", "token": bens, "connection": m{"web_url": s.url, "kind": "github", "name": "", "owners": []string{}, "home_network": true}}
	var tested struct {
		Ticket string `json:"test_ticket"`
	}
	if a := ben.do(t, http.MethodPost, "/forges/test", body, &tested); a.status != http.StatusOK {
		t.Fatalf("the test = %d %s", a.status, a.body)
	}
	body["test_ticket"] = tested.Ticket
	asked, answers := make(chan struct{}, 100), make(chan struct{})
	s.mu.Lock()
	s.behind[bens].Transport = held{asked, answers}
	s.mu.Unlock()
	saved := make(chan *answer, 1)
	go func() { saved <- ben.do(t, http.MethodPost, "/forges/connect", body, nil) }()
	<-asked
	if a := ann.do(t, http.MethodDelete, "/forges/team?version="+ann.connection(t, "team").Version, nil, nil); a.status != http.StatusOK {
		t.Errorf("ann ends hers = %d %s", a.status, a.body)
	}
	close(answers)
	if a := <-saved; a.status != http.StatusForbidden || a.code(t) != "auth_right_required" {
		t.Errorf("ben's save = %d %s, want it refused", a.status, a.body)
	}
}
