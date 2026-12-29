// Package githubrest reads the two GitHub REST routes forgeapi does not model:
// a repository's open code-scanning alerts and its workflow definitions. Every
// status is classified on its code, never on message text, through one table
// of what each route's answers mean. Its reads go through httpcache's
// revalidation cache, which revalidates a page it holds.
package githubrest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/ghquota"
	"github.com/cplieger/forge-scout/internal/urlsafe"
	"github.com/cplieger/go/httpcache/v2"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/jsonx/v2"
	"github.com/cplieger/go/masked"
	"github.com/cplieger/go/ssrf/v2"
)

const (
	perPage = 100
	// maxStateEcho bounds the bytes of an unknown workflow state an error quotes.
	maxStateEcho = 32
	// bodyCap rejects a runaway response, and the decoders one that holds more
	// rows than a page asks for.
	bodyCap = 8 << 20
)

// errNotFound is a 404, which each route reads in its own way.
var errNotFound = errors.New("not found")

// Client reads the GitHub REST API at one base URL with one token. It is not
// safe for concurrent use.
type Client struct {
	http    *http.Client
	meter   *ghquota.Meter
	cache   *httpcache.RoundTripper
	base    string
	token   masked.Secret
	version string
	retry   []httpclient.DoOption
}

// New returns a client for the API at base (see APIBase). version is sent as
// X-GitHub-Api-Version, the one forgeapi pins, so both clients read one
// version's shapes. retry overrides the default retry policy. hc is copied,
// never changed: every request it sends, each redirect hop included, is
// admitted by meter, the connection's quota, which sees its response. Its
// transport sees each request as sent, a validator the read cache adds
// included.
func New(hc *http.Client, base string, token masked.Secret, version string, meter *ghquota.Meter, logger *slog.Logger, retry ...httpclient.Option) *Client {
	opts := make([]httpclient.DoOption, 0, len(retry)+2)
	for _, o := range retry {
		opts = append(opts, o)
	}
	opts = append(opts, httpclient.WithLabel("github rest"), httpclient.WithLogger(logger))
	inner := hc.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	// GitHub bills no 304 to a conditional request
	// (https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api#use-conditional-requests-if-appropriate).
	// A read pages by number and reads no header of a 200, so a served
	// answer holds none.
	cache := httpcache.NewRoundTripper(admitting{next: meter.Observe(inner), meter: meter}, httpcache.Config{FreeNotModified: true})
	metered := *hc
	metered.Transport = cache
	return &Client{http: &metered, cache: cache, base: strings.TrimRight(base, "/"), token: token, version: version, retry: opts, meter: meter}
}

// ReadCache is what the client's read cache did since it was built.
func (c *Client) ReadCache() forge.ReadCache {
	s := c.cache.State()
	return forge.ReadCache{Hits: s.Hits, Misses: s.Misses, Saved: s.Saved}
}

// BeginScan starts a scan on the connection's quota (see ghquota.Meter).
func (c *Client) BeginScan() { c.meter.BeginScan() }

// Budget is the connection's shared REST budget (see ghquota.Meter.Budget).
func (c *Client) Budget() forge.Budget { return c.meter.Budget() }

// admitting sends a request only when the meter admits it.
type admitting struct {
	next  http.RoundTripper
	meter *ghquota.Meter
}

func (a admitting) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := a.meter.Admit(); err != nil {
		return nil, err
	}
	return a.next.RoundTrip(req)
}

// HTTPClient is the client a connection's reads go through: the address a
// dial reaches must be public unless private is set, as forgeapi holds its
// own dials, and the port must be 443, 80 when plaintext is allowed, or
// base's own. A refused dial is logged to logger.
func HTTPClient(base string, private, plaintext bool, logger *slog.Logger) *http.Client {
	return httpClient(base, private, plaintext, ssrf.WithLogger(logger))
}

func httpClient(base string, private, plaintext bool, opts ...ssrf.TransportOption) *http.Client {
	ports := []uint16{443}
	if plaintext {
		ports = append(ports, 80)
	}
	if u, err := url.Parse(base); err == nil {
		if n, err := strconv.ParseUint(u.Port(), 10, 16); err == nil {
			ports = append(ports, uint16(n))
		}
	}
	opts = append([]ssrf.TransportOption{ssrf.WithAllowedPorts(ports...)}, opts...)
	if private {
		opts = append(opts, ssrf.WithAddressPolicy(func(netip.Addr) bool { return true }))
	}
	return &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: httpclient.RedirectPolicy(httpclient.WithSameOrigin(true)),
		Transport:     ssrf.SafeTransport(opts...),
	}
}

// APIBase is the REST root for a connection: apiURL when set, else
// forge.GitHubDotcomAPI for a GitHub.com host (forge.GitHubDotcom), else the
// GitHub Enterprise Server layout under webURL.
func APIBase(webURL, apiURL string) string {
	if apiURL != "" {
		return strings.TrimRight(apiURL, "/")
	}
	if u, err := url.Parse(webURL); err == nil && forge.GitHubDotcom(u.Hostname()) {
		return forge.GitHubDotcomAPI
	}
	return strings.TrimRight(webURL, "/") + "/api/v3"
}

type apiAlert struct {
	CreatedAt time.Time `json:"created_at"`
	HTMLURL   string    `json:"html_url"`
	Rule      struct {
		ID                    string `json:"id"`
		Description           string `json:"description"`
		Severity              string `json:"severity"`
		SecuritySeverityLevel string `json:"security_severity_level"`
	} `json:"rule"`
	Tool struct {
		Name string `json:"name"`
	} `json:"tool"`
	Number int64 `json:"number"`
}

// The values GitHub documents for an alert rule's severity and security
// severity, each nullable
// (https://docs.github.com/en/rest/code-scanning/code-scanning#list-code-scanning-alerts-for-a-repository).
var (
	problemSeverities  = []string{"none", "note", "warning", "error"}
	securitySeverities = []string{"low", "medium", "high", "critical"}
)

// severity is raw as one of known in lower case, empty where GitHub sent
// none, and unknown for any other value, so an undocumented value is named,
// never dropped or echoed.
func severity(raw string, known []string) string {
	if raw == "" {
		return ""
	}
	if v := strings.ToLower(raw); slices.Contains(known, v) {
		return v
	}
	return "unknown"
}

// maxAlertPages bounds one repository's code-scanning read at 10,000 open
// alerts, a safety ceiling rather than a working limit: each page costs one
// request of the connection's quota (see ghquota.Meter.Admit).
const maxAlertPages = 100

// maxAlertBytes bounds what one repository's alerts hold, at what one
// response may already hold: a GitHub alert row is about 250 bytes, so
// 10,000 fit three times over, while a forge answering long strings on every
// page fails the read instead of filling memory (see alertBytes).
const maxAlertBytes = bodyCap

// alertRowBytes is the fixed part of one held alert; its Repo and Source
// share strings every row holds.
var alertRowBytes = int(reflect.TypeFor[forge.Alert]().Size())

// alertBytes is what a holds beyond the strings it shares.
func alertBytes(a *forge.Alert) int {
	return alertRowBytes + len(a.Rule) + len(a.SecuritySeverity) + len(a.ProblemSeverity) + len(a.Tool) + len(a.URL)
}

var errAlertsTooLarge = fmt.Errorf("alerts hold more than %d bytes", maxAlertBytes)

// route is one listing this package reads and what its answers mean.
type route struct {
	what string
	// firstPageNotFound is the End a 404 on the first page reads as; zero
	// makes every 404 a failed read.
	firstPageNotFound forge.End
	// maxPages bounds one repository's read; a full last page there ends it
	// EndCut.
	maxPages int
}

var (
	// codeScanning answers 404 on its first page for a repository with no
	// analyses
	// (https://docs.github.com/en/rest/code-scanning/code-scanning#list-code-scanning-alerts-for-a-repository).
	codeScanning = route{what: "code-scanning alerts", maxPages: maxAlertPages, firstPageNotFound: forge.EndNone}
	// workflows documents no 404.
	workflows = route{what: "workflows", maxPages: 3}
)

// list reads every page of rt for repo, decoding each with decode. Any
// answer its table does not name fails the read: a 403 is forge.ErrRateLimited
// when its headers report a rate limit, else forge.ErrForbidden (see
// statusError), never an empty listing.
func list[T any](ctx context.Context, c *Client, rt route, repo string, q url.Values, path string,
	decode func(repo string, body []byte) ([]T, error),
) (forge.Listing[T], error) {
	var rows []T
	for page := 1; page <= rt.maxPages; page++ {
		q.Set("per_page", strconv.Itoa(perPage))
		q.Set("page", strconv.Itoa(page))
		body, err := c.get(ctx, path, q)
		if errors.Is(err, errNotFound) && page == 1 && rt.firstPageNotFound != 0 {
			return forge.Listing[T]{End: rt.firstPageNotFound}, nil
		}
		var got []T
		if err == nil {
			got, err = decode(repo, body)
		}
		if err != nil {
			return forge.Listing[T]{}, fmt.Errorf("%s of %s page %d: %w", rt.what, repo, page, err)
		}
		rows = append(rows, got...)
		if len(got) < perPage {
			return forge.Listing[T]{Rows: rows, End: forge.EndWhole}, nil
		}
	}
	return forge.Listing[T]{Rows: rows, End: forge.EndCut}, nil
}

// CodeScanningAlerts reads repo's open code-scanning alerts: EndNone where
// the repository has no analyses (see codeScanning). Alerts past
// maxAlertBytes fail the read.
func (c *Client) CodeScanningAlerts(ctx context.Context, repo forge.Repo) (forge.Listing[forge.Alert], error) {
	owner, name, err := segments(repo.Path)
	if err != nil {
		return forge.Listing[forge.Alert]{}, err
	}
	left := maxAlertBytes
	decode := func(repo string, body []byte) ([]forge.Alert, error) {
		rows, err := decodeAlerts(repo, body)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			left -= alertBytes(&rows[i])
		}
		if left < 0 {
			return nil, errAlertsTooLarge
		}
		return rows, nil
	}
	return list(ctx, c, codeScanning, repo.Path, url.Values{"state": {"open"}}, "/repos/"+owner+"/"+name+"/code-scanning/alerts", decode)
}

// pageLimits hold a page to its size. A null among its rows is no row.
var pageLimits = jsonx.Limits{MaxBytes: bodyCap, RefuseNullItems: true}

// decodeAlerts maps one code-scanning alerts page of repo. A body that is not
// a JSON array, null included, or that holds more rows than a page asks for,
// is a decode failure, never an empty or a cut page.
func decodeAlerts(repo string, body []byte) ([]forge.Alert, error) {
	var rows []apiAlert
	if err := jsonx.Unmarshal(body, &rows, pageLimits); err != nil {
		return nil, fmt.Errorf("decode alerts page: %w", err)
	}
	if rows == nil {
		return nil, errors.New("decode alerts page: not an array")
	}
	if len(rows) > perPage {
		return nil, fmt.Errorf("decode alerts page: %d rows, at most %d were asked for", len(rows), perPage)
	}
	alerts := make([]forge.Alert, 0, len(rows))
	for i := range rows {
		a := &rows[i]
		alerts = append(alerts, forge.Alert{
			CreatedAt: a.CreatedAt, Repo: repo, Source: "code_scanning", Rule: cmp.Or(a.Rule.ID, a.Rule.Description),
			SecuritySeverity: severity(a.Rule.SecuritySeverityLevel, securitySeverities),
			ProblemSeverity:  severity(a.Rule.Severity, problemSeverities),
			Tool:             a.Tool.Name, URL: a.HTMLURL, Number: a.Number,
		})
	}
	return alerts, nil
}

type apiWorkflow struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	State   string `json:"state"`
	HTMLURL string `json:"html_url"`
}

// Workflows reads repo's workflow definitions in every state; a state
// outside the five GitHub documents fails the read.
func (c *Client) Workflows(ctx context.Context, repo forge.Repo) (forge.Listing[forge.Workflow], error) {
	owner, name, err := segments(repo.Path)
	if err != nil {
		return forge.Listing[forge.Workflow]{}, err
	}
	return list(ctx, c, workflows, repo.Path, url.Values{}, "/repos/"+owner+"/"+name+"/actions/workflows", decodeWorkflows)
}

// decodeWorkflows maps one workflows page of repo. A page without a
// workflows array, null included, holding more rows than a page asks for,
// or naming a state outside the five GitHub documents
// (https://docs.github.com/en/rest/actions/workflows#list-repository-workflows),
// is a decode failure.
func decodeWorkflows(repo string, body []byte) ([]forge.Workflow, error) {
	var answer struct {
		Workflows []apiWorkflow `json:"workflows"`
	}
	if err := jsonx.Unmarshal(body, &answer, pageLimits); err != nil {
		return nil, fmt.Errorf("decode workflows page: %w", err)
	}
	page := answer.Workflows
	if page == nil {
		return nil, errors.New("decode workflows page: no workflows array")
	}
	if len(page) > perPage {
		return nil, fmt.Errorf("decode workflows page: %d rows, at most %d were asked for", len(page), perPage)
	}
	defs := make([]forge.Workflow, 0, len(page))
	for i := range page {
		w := &page[i]
		switch w.State {
		case "active", "deleted", "disabled_fork", "disabled_inactivity", "disabled_manually":
			defs = append(defs, forge.Workflow{Repo: repo, Name: w.Name, Path: w.Path, State: w.State, URL: w.HTMLURL})
		default:
			return nil, fmt.Errorf("decode workflows page: unknown workflow state %q", w.State[:min(len(w.State), maxStateEcho)])
		}
	}
	return defs, nil
}

// segments splits a GitHub display path into its owner and name, each safe
// to place in a URL path.
func segments(path string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(path, "/")
	if !ok || !urlsafe.IsSafeURLSegment(owner) || !urlsafe.IsSafeURLSegment(name) {
		return "", "", fmt.Errorf("repository path %q is not a safe owner/name pair", path)
	}
	return owner, name, nil
}

// get reads one page's body under the client's retry policy, which repeats
// the answers and transport errors httpclient.IsTransient accepts.
func (c *Client) get(ctx context.Context, route string, q url.Values) ([]byte, error) {
	return httpclient.Do(ctx, func(ctx context.Context) ([]byte, error) {
		return c.attempt(ctx, c.base+route+"?"+q.Encode())
	}, c.retry...)
}

func (c *Client) attempt(ctx context.Context, reqURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token.Reveal())
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", c.version)
	resp, err := c.http.Do(req)
	if bs, ok := errors.AsType[*forge.BudgetStopError](err); ok {
		return nil, bs
	}
	if errors.Is(err, forge.ErrRefused) {
		return nil, forge.ErrRefused
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.statusError(resp); err != nil {
		httpclient.Drain(resp.Body)
		return nil, err
	}
	return httpclient.ReadLimitedBody(resp.Body, bodyCap)
}

// statusError is the package statusError, a rate limit carrying the budget
// the shared REST pool reports after the answer that refused it.
func (c *Client) statusError(resp *http.Response) error {
	err := statusError(resp)
	if errors.Is(err, forge.ErrRateLimited) {
		return &forge.BudgetStopError{Err: err, Budget: c.meter.Budget()}
	}
	return err
}

// statusError classifies a non-2xx answer on its status code and headers,
// never its body. A 403 with X-RateLimit-Remaining at 0 or a Retry-After
// header is a rate limit. Any other 403 is forge.ErrForbidden, which GitHub
// also answers for a secondary limit that sets neither header, so the quota
// meter sends no more requests after it (see ghquota.Meter.Admit). Every other
// answer is httpclient's *StatusError, which the retry loop repeats when
// httpclient.IsRetryableStatus accepts its code.
func statusError(resp *http.Response) error {
	switch code := resp.StatusCode; {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized:
		return fmt.Errorf("%w (status %d)", forge.ErrTokenInvalid, code)
	case code == http.StatusForbidden && ghquota.Throttled(resp.Header):
		return fmt.Errorf("%w (status %d, rate limit)", forge.ErrRateLimited, code)
	case code == http.StatusForbidden:
		return fmt.Errorf("%w (status %d)", forge.ErrForbidden, code)
	case code == http.StatusNotFound:
		return errNotFound
	case code == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %w", forge.ErrRateLimited, httpclient.CheckStatus(resp))
	default:
		return httpclient.CheckStatus(resp)
	}
}
