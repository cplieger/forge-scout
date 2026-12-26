package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/runstate"
	"github.com/cplieger/go/scheduler/v3"
	"github.com/cplieger/go/slogx/capture"
)

// writeConfig writes body as a config file in a fresh directory and returns its path.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("Setup: write config: %v", err)
	}
	return path
}

func env(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

var tokenEnv = env(map[string]string{"GITHUB_TOKEN": "test-token"})

const minimal = `
connections:
  - name: github
    url: https://github.com
    token: ${GITHUB_TOKEN}
    owners: [example]
`

func TestLoad_a_loaded_connection_never_prints_its_token(t *testing.T) {
	t.Parallel()
	cfg, _, err := load(writeConfig(t, minimal), tokenEnv)
	if err != nil {
		t.Fatalf("Load(minimal) = error %v, want nil", err)
	}
	c := cfg.Connections[0]
	js, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("json.Marshal(connection) = error %v, want nil", err)
	}
	for _, out := range []string{fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), string(js)} {
		if strings.Contains(out, "test-token") {
			t.Errorf("a printed connection holds the token: %s", out)
		}
	}
}

func TestLoad_minimal_file_takes_the_defaults(t *testing.T) {
	t.Parallel()
	cfg, warns, err := load(writeConfig(t, minimal), tokenEnv)
	if err != nil {
		t.Fatalf("Load(minimal) = error %v, want nil", err)
	}
	if len(warns) != 0 {
		t.Errorf("Load(minimal) warnings = %v, want none", warns)
	}
	if cfg.ScanInterval != 15*time.Minute || cfg.Lookback != 72*time.Hour || cfg.LogLevel != slog.LevelInfo {
		t.Errorf("Load(minimal) = interval %v lookback %v level %v, want 15m0s 72h0m0s INFO", cfg.ScanInterval, cfg.Lookback, cfg.LogLevel)
	}
	if len(cfg.Connections) != 1 {
		t.Fatalf("Load(minimal) connections = %d, want 1", len(cfg.Connections))
	}
	c := cfg.Connections[0]
	if c.Name != "github" || c.URL != "https://github.com" || c.Token.Reveal() != "test-token" {
		t.Errorf("connection = name %q url %q token-set %t, want github https://github.com and the expanded token", c.Name, c.URL, c.Token.Reveal() == "test-token")
	}
	if len(c.Owners) != 1 || c.Owners[0] != "example" {
		t.Errorf("Owners = %v, want [example]", c.Owners)
	}
	if !c.Security.Enabled || !c.Security.SkipForks || c.Security.IncludePrivate || c.SecuritySet {
		t.Errorf("Security = %+v set %t, want enabled, skip_forks, private repositories skipped, not set explicitly", c.Security, c.SecuritySet)
	}
	if c.PrivateAddresses || c.AllowPlaintext {
		t.Errorf("PrivateAddresses %t AllowPlaintext %t, want both false", c.PrivateAddresses, c.AllowPlaintext)
	}
}

func TestLoad_keeps_the_token_bytes_verbatim(t *testing.T) {
	t.Parallel()
	cfg, _, err := load(writeConfig(t, minimal), env(map[string]string{"GITHUB_TOKEN": "  exact token bytes\t"}))
	if err != nil {
		t.Fatalf("Load(token with edge whitespace) = error %v, want nil", err)
	}
	if got := cfg.Connections[0].Token.Reveal(); got != "  exact token bytes\t" {
		t.Errorf("Token = %q, want the environment value byte for byte", got)
	}
	if _, _, err := load(writeConfig(t, minimal), env(map[string]string{"GITHUB_TOKEN": " \t "})); err == nil || !strings.Contains(err.Error(), "token references GITHUB_TOKEN, which is empty") {
		t.Errorf("Load(blank token) = %v, want token references GITHUB_TOKEN, which is empty", err)
	}
}

func TestLoad_parses_every_key(t *testing.T) {
	t.Parallel()
	body := `
scan_interval: 30m
lookback: 48h
log_level: debug
exclude:
  - author: Renovate
connections:
  - name: github
    url: https://github.com
    token: ${GITHUB_TOKEN}
    owners: [example, example-org]
    exclude_repos: [Example/Noisy]
    exclude:
      - {kind: pull_request, label: Dependencies, title: '^chore\(deps\)', repo: Example/Lib, draft: true}
    bot_authors: [My-Bot]
    security: { enabled: false, skip_forks: false, include_private: true, skip_repos: [example/private] }
  - name: home_gitea
    url: http://git.example.test:3000
    api_url: http://git.example.test:3000
    token: ${FORGE_SCOUT_GITEA_TOKEN}
    owners: [me]
    private_addresses: true
    allow_plaintext: true
`
	cfg, warns, err := load(writeConfig(t, body), env(map[string]string{"FORGE_SCOUT_GITEA_TOKEN": "gitea-token", "GITHUB_TOKEN": "test-token"}))
	if err != nil {
		t.Fatalf("Load = error %v, want nil", err)
	}
	if len(warns) != 0 {
		t.Errorf("Load warnings = %v, want none", warns)
	}
	if cfg.ScanInterval != 30*time.Minute || cfg.Lookback != 48*time.Hour || cfg.LogLevel != slog.LevelDebug {
		t.Errorf("Load = interval %v lookback %v level %v, want 30m0s 48h0m0s DEBUG", cfg.ScanInterval, cfg.Lookback, cfg.LogLevel)
	}
	if len(cfg.Connections) != 2 {
		t.Fatalf("connections = %d, want 2", len(cfg.Connections))
	}
	gh, gt := cfg.Connections[0], cfg.Connections[1]
	if !gh.ExcludeRepos["example/noisy"] || !gh.BotAuthors["my-bot"] {
		t.Errorf("github excludes = repos %v bots %v, want each lowercased", gh.ExcludeRepos, gh.BotAuthors)
	}
	if len(gh.Exclude) != 2 {
		t.Fatalf("github exclude rules = %d, want the top-level rule then its own", len(gh.Exclude))
	}
	if top := gh.Exclude[0]; top.Path != "exclude[1]" || top.Author != "Renovate" || top.Kind != kindAny || top.Title != nil || top.Draft != nil {
		t.Errorf("github exclude[0] = %+v, want the top-level author rule, any kind", top)
	}
	own := gh.Exclude[1]
	if own.Path != "connections[1].exclude[1]" || own.Kind != KindPullRequest || own.Label != "Dependencies" || own.Repo != "Example/Lib" ||
		own.Title == nil || own.Title.String() != `^chore\(deps\)` || own.Draft == nil || !*own.Draft {
		t.Errorf("github exclude[1] = %+v, want the connection's pull request rule with every condition", own)
	}
	if len(gt.Exclude) != 1 || gt.Exclude[0].Path != "exclude[1]" {
		t.Errorf("gitea exclude rules = %+v, want only the top-level rule", gt.Exclude)
	}
	if gh.Security.Enabled || gh.Security.SkipForks || !gh.Security.IncludePrivate || !gh.Security.SkipRepos["example/private"] || !gh.SecuritySet {
		t.Errorf("github Security = %+v set %t, want disabled, forks and private repositories read, example/private skipped, set explicitly", gh.Security, gh.SecuritySet)
	}
	if gt.Token.Reveal() != "gitea-token" || !gt.PrivateAddresses || !gt.AllowPlaintext || gt.APIURL != "http://git.example.test:3000" {
		t.Errorf("gitea connection = token-set %t private %t plaintext %t api %q, want the expanded token, both flags, the api url", gt.Token.Reveal() == "gitea-token", gt.PrivateAddresses, gt.AllowPlaintext, gt.APIURL)
	}
}

func TestLoad_refuses_invalid_files(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		want string
	}{
		{"no_connections", "scan_interval: 15m\n", "at least one connection"},
		{"unknown_key", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n    product: forgejo\n", "product"},
		{"unknown_top_key", "github_owner: me\n" + minimal, "github_owner"},
		{"two_documents", minimal + "---\n" + minimal, "document"},
		{"missing_name", "connections:\n  - url: https://github.com\n    token: x\n    owners: [o]\n", "name"},
		{"bad_name", "connections:\n  - name: GitHub!\n    url: https://github.com\n    token: x\n    owners: [o]\n", "name"},
		{"duplicate_name", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n  - name: a\n    url: https://gitlab.com\n    token: y\n    owners: [o]\n", "twice"},
		{"missing_url", "connections:\n  - name: a\n    token: x\n    owners: [o]\n", "url"},
		{"bad_scheme", "connections:\n  - name: a\n    url: ftp://example.test\n    token: x\n    owners: [o]\n", "url"},
		{"http_without_plaintext", "connections:\n  - name: a\n    url: http://example.test\n    token: x\n    owners: [o]\n", "allow_plaintext"},
		{"bad_api_url", "connections:\n  - name: a\n    url: https://example.test\n    api_url: example.test/api\n    token: x\n    owners: [o]\n", "api_url"},
		{"hostless_url", "connections:\n  - name: a\n    url: https://:443\n    token: x\n    owners: [o]\n", "url"},
		{"out_of_range_port", "connections:\n  - name: a\n    url: https://example.test:99999\n    token: x\n    owners: [o]\n", "url"},
		{"zero_port", "connections:\n  - name: a\n    url: https://example.test:0\n    token: x\n    owners: [o]\n", "url"},
		{"hostless_api_url", "connections:\n  - name: a\n    url: https://example.test\n    api_url: https://:8443/api\n    token: x\n    owners: [o]\n", "api_url"},
		{"out_of_range_api_port", "connections:\n  - name: a\n    url: https://example.test\n    api_url: https://example.test:65536/api\n    token: x\n    owners: [o]\n", "api_url"},
		{"empty_query_url", "connections:\n  - name: a\n    url: https://example.test/?\n    token: x\n    owners: [o]\n", "url"},
		{"empty_fragment_url", "connections:\n  - name: a\n    url: https://example.test/#\n    token: x\n    owners: [o]\n", "url"},
		{"empty_query_api_url", "connections:\n  - name: a\n    url: https://example.test\n    api_url: https://example.test/api?\n    token: x\n    owners: [o]\n", "api_url"},
		{"empty_fragment_api_url", "connections:\n  - name: a\n    url: https://example.test\n    api_url: https://example.test/api#\n    token: x\n    owners: [o]\n", "api_url"},
		{"missing_token", "connections:\n  - name: a\n    url: https://github.com\n    owners: [o]\n", "token"},
		{"unset_token_reference", "connections:\n  - name: a\n    url: https://github.com\n    token: ${UNSET_TOKEN}\n    owners: [o]\n", "token references UNSET_TOKEN, which is not set"},
		{"tagged_token_reference", "connections:\n  - name: a\n    url: https://github.com\n    token: !secret ${GITHUB_TOKEN}\n    owners: [o]\n", "token references GITHUB_TOKEN but was not expanded: write it as a plain or quoted ${NAME}, without a YAML tag"},
		{"tagged_unset_token_reference", "connections:\n  - name: a\n    url: https://github.com\n    token: !secret ${UNSET_TOKEN}\n    owners: [o]\n", "token references UNSET_TOKEN but was not expanded"},
		{"disallowed_reference", "connections:\n  - name: a\n    url: https://github.com\n    token: ${HOME_PATH}\n    owners: [o]\n", "token references HOME_PATH, which is not an allowed name"},
		{"malformed_token_reference", "connections:\n  - name: a\n    url: https://github.com\n    token: ${1BAD}\n    owners: [o]\n", "token must be one ${NAME} reference"},
		{"no_owners", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n", "owner"},
		{"bad_owner", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [\"has space\"]\n", "owner"},
		{"duplicate_owner", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o, O]\n", "owner"},
		{"bare_exclude_repo", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n    exclude_repos: [noisy]\n", "exclude_repos"},
		{"bare_skip_repo", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n    security: {skip_repos: [noisy]}\n", "skip_repos"},
		{"exclude_unknown_condition", "exclude:\n  - {author: a, milestone: m}\n" + minimal, "milestone"},
		{"unknown_key_exclude_authors", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n    exclude_authors: [renovate]\n", "exclude_authors"},
		{"unknown_key_exclude_labels", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n    exclude_labels: [renovate]\n", "exclude_labels"},
		{"exclude_empty_rule", "exclude:\n  - {author: a}\n  - {}\n" + minimal, "exclude[2]: the rule sets no condition"},
		{"exclude_null_rule", "exclude:\n  -\n" + minimal, "exclude[1]: the rule sets no condition"},
		{"exclude_invalid_title", "exclude:\n  - {author: a}\n  - {title: '(unclosed'}\n" + minimal, "exclude[2]: title is not a valid regular expression"},
		{"exclude_invalid_title_on_a_connection", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n    exclude:\n      - {title: 'a[z-a]'}\n", "connections[1].exclude[1]: title is not a valid regular expression"},
		{"exclude_draft_of_an_issue", "exclude:\n  - {kind: issue, draft: true}\n" + minimal, "exclude[1]: draft matches only pull requests, so it cannot be set with kind: issue"},
		{"exclude_unknown_kind", "exclude:\n  - {kind: merge_request}\n" + minimal, "exclude[1]: kind must be pull_request or issue"},
		{"exclude_empty_author", "exclude:\n  - {author: ' ', label: x}\n" + minimal, "exclude[1]: author is empty"},
		{"exclude_empty_title", "exclude:\n  - {title: ''}\n" + minimal, "exclude[1]: title is empty"},
		{"exclude_null_author_beside_a_label", "exclude:\n  - {author: , label: x}\n" + minimal, "exclude[1]: author is empty"},
		{"exclude_tilde_author_beside_a_label", "exclude:\n  - author: ~\n    label: x\n" + minimal, "exclude[1]: author is empty"},
		{"exclude_null_label_beside_an_author", "exclude:\n  - {author: renovate, label: null}\n" + minimal, "exclude[1]: label is empty"},
		{"exclude_null_repo_beside_an_author", "exclude:\n  - {repo: , author: x}\n" + minimal, "exclude[1]: repo is empty"},
		{"exclude_null_kind_beside_an_author", "exclude:\n  - {kind: , author: x}\n" + minimal, "exclude[1]: kind is empty"},
		{"exclude_null_draft_beside_an_author", "exclude:\n  - {draft: , author: x}\n" + minimal, "exclude[1]: draft is empty"},
		{"exclude_null_draft_of_an_issue", "exclude:\n  - {kind: issue, draft: null}\n" + minimal, "exclude[1]: draft is empty"},
		{"exclude_null_title_beside_a_kind", "exclude:\n  - {title: , kind: issue}\n" + minimal, "exclude[1]: title is empty"},
		{"exclude_only_null_conditions", "exclude:\n  - {author: }\n" + minimal, "exclude[1]: author is empty"},
		{"exclude_null_condition_through_a_merge_key", "exclude:\n  - &base {label: ~, author: y}\n  - {<<: *base, author: x}\n" + minimal, "exclude[2]: label is empty"},
		{"exclude_null_author_on_a_connection", "connections:\n  - name: a\n    url: https://github.com\n    token: x\n    owners: [o]\n    exclude:\n      - {author: , label: x}\n", "connections[1].exclude[1]: author is empty"},
		{"exclude_bare_repo", "exclude:\n  - {repo: noisy}\n" + minimal, "exclude[1]: repo must be a full owner/name path"},
		{"exclude_slash_repo", "exclude:\n  - {repo: '/'}\n" + minimal, "exclude[1]: repo must be a full owner/name path"},
		{"exclude_slashes_repo_beside_a_condition", "exclude:\n  - {repo: '//', author: x}\n" + minimal, "exclude[1]: repo must be a full owner/name path"},
		{"exclude_slash_wrapped_repo", "exclude:\n  - {repo: '/owner/name/'}\n" + minimal, "exclude[1]: repo must be a full owner/name path"},
		{"exclude_ownerless_repo", "exclude:\n  - {repo: '/name'}\n" + minimal, "exclude[1]: repo must be a full owner/name path"},
		{"exclude_padded_kind", "exclude:\n  - {kind: ' issue '}\n" + minimal, "exclude[1]: kind must be pull_request or issue"},
		{"exclude_not_a_list", "exclude: {author: a}\n" + minimal, "line 1, column 10"},
		{"level_warn", "log_level: warn\n" + minimal, "log_level WARN"},
		{"level_warning", "log_level: warning\n" + minimal, "log_level WARN"},
		{"level_error", "log_level: error\n" + minimal, "log_level ERROR"},
		{"level_above_info", "log_level: info+1\n" + minimal, "log_level INFO+1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.body)
			_, _, err := load(path, tokenEnv)
			if err == nil {
				t.Fatalf("Load(%s) = nil error, want one mentioning %q", tc.name, tc.want)
			}
			// The path holds the subtest name, so it would satisfy want by itself.
			if !strings.Contains(strings.ReplaceAll(err.Error(), path, ""), tc.want) {
				t.Errorf("Load(%s) = %q, want it to mention %q", tc.name, err, tc.want)
			}
		})
	}
}

func TestLoad_refuses_a_token_that_is_not_exactly_one_reference(t *testing.T) {
	t.Parallel()
	const secret = "plaintext-secret-value"
	tests := []struct{ name, token string }{
		{"literal", secret},
		{"quoted_literal", `"` + secret + `"`},
		{"prefix", secret + "${GITHUB_TOKEN}"},
		{"suffix", "${GITHUB_TOKEN}" + secret},
		{"two_references", "${GITHUB_TOKEN}${GITHUB_TOKEN}"},
		{"quoted_edge_space", `" ${GITHUB_TOKEN}"`},
		{"block_scalar", "|\n      ${GITHUB_TOKEN}"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body := "connections:\n  - name: a\n    url: https://github.com\n    token: " + tc.token + "\n    owners: [o]\n"
			_, _, err := load(writeConfig(t, body), tokenEnv)
			if err == nil {
				t.Fatalf("Load(token %s) = nil error, want it refused", tc.name)
			}
			if msg := err.Error(); !strings.Contains(msg, `connection "a": token must be one ${NAME} reference`) || strings.Contains(msg, secret) || strings.Contains(msg, "test-token") {
				t.Errorf("Load(token %s) = %q, want the connection named, the ${NAME} form pointed at and no value echoed", tc.name, msg)
			}
		})
	}
}

func TestLoad_accepts_a_quoted_token_reference(t *testing.T) {
	t.Parallel()
	for _, token := range []string{`"${GITHUB_TOKEN}"`, `'${GITHUB_TOKEN}'`} {
		body := "connections:\n  - name: a\n    url: https://github.com\n    token: " + token + "\n    owners: [o]\n"
		cfg, _, err := load(writeConfig(t, body), tokenEnv)
		if err != nil || cfg.Connections[0].Token.Reveal() != "test-token" {
			t.Errorf("Load(token %s) = %v, want the expanded token", token, err)
		}
	}
}

func TestLoad_unset_token_reference_names_the_variable_not_a_value(t *testing.T) {
	t.Parallel()
	_, _, err := load(writeConfig(t, minimal), env(nil))
	if err == nil || !strings.Contains(err.Error(), "GITHUB_TOKEN") || !strings.Contains(err.Error(), `"github"`) {
		t.Fatalf("Load with GITHUB_TOKEN unset = %v, want an error naming the connection and the variable", err)
	}
}

func TestLoad_empty_token_variable_names_the_variable_not_a_value(t *testing.T) {
	t.Parallel()
	_, _, err := load(writeConfig(t, minimal), env(map[string]string{"GITHUB_TOKEN": ""}))
	if err == nil || !strings.Contains(err.Error(), "token references GITHUB_TOKEN, which is empty") || !strings.Contains(err.Error(), `"github"`) {
		t.Fatalf("Load with GITHUB_TOKEN set and empty = %v, want an error naming the connection and the variable", err)
	}
}

func TestLoad_expands_only_allowlisted_names(t *testing.T) {
	t.Parallel()
	body := "connections:\n  - name: a\n    url: https://github.com\n    token: ${HOME_SECRET}\n    owners: [o]\n"
	_, _, err := load(writeConfig(t, body), env(map[string]string{"HOME_SECRET": "must-not-appear"}))
	if err == nil {
		t.Fatal("Load with a token referencing a non-allowlisted variable = nil error, want the unexpanded reference refused")
	}
	if strings.Contains(err.Error(), "must-not-appear") {
		t.Errorf("Load error = %q, carries the variable's value", err)
	}
}

func TestLoad_durations_clamp_and_fall_back(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		head         string
		wantInterval time.Duration
		wantLookback time.Duration
		wantWarn     string
	}{
		{"interval_below_floor", "scan_interval: 10s\n", time.Minute, 72 * time.Hour, "clamped"},
		{"interval_above_ceiling", "scan_interval: 9000h\nlookback: 720h\n", 171 * time.Hour, 720 * time.Hour, "clamped"},
		{"interval_off_sentinel", "scan_interval: \"off\"\n", 15 * time.Minute, 72 * time.Hour, "invalid scan_interval"},
		{"interval_zero", "scan_interval: \"0\"\n", 15 * time.Minute, 72 * time.Hour, "invalid scan_interval"},
		{"lookback_above_ceiling", "lookback: 1000h\n", 15 * time.Minute, 720 * time.Hour, "clamped"},
		{"lookback_below_floor", "scan_interval: 10m\nlookback: 1m\n", 10 * time.Minute, time.Hour, "clamped"},
		{"lookback_garbage", "lookback: soon\n", 15 * time.Minute, 72 * time.Hour, "invalid lookback"},
		{"level_garbage", "log_level: chatty\n", 15 * time.Minute, 72 * time.Hour, "invalid log_level"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, warns, err := load(writeConfig(t, tc.head+minimal), tokenEnv)
			if err != nil {
				t.Fatalf("Load(%s) = error %v, want nil", tc.name, err)
			}
			if cfg.ScanInterval != tc.wantInterval || cfg.Lookback != tc.wantLookback {
				t.Errorf("Load(%s) = interval %v lookback %v, want %v %v", tc.name, cfg.ScanInterval, cfg.Lookback, tc.wantInterval, tc.wantLookback)
			}
			if len(warns) != 1 || !strings.Contains(warns[0].Msg, tc.wantWarn) {
				t.Errorf("Load(%s) warnings = %+v, want exactly one containing %q", tc.name, warns, tc.wantWarn)
			}
		})
	}
}

func TestLoad_refuses_a_lookback_shorter_than_two_intervals_and_one_scan(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		head string
		// want is what the error names, empty for a file that loads.
		want []string
	}{
		{"lookback_below_the_interval", "scan_interval: 2h\nlookback: 1h\n", []string{"lookback 1h0m0s", "scan_interval 2h0m0s", "4h0m0s limit", "at least 8h24m0s"}},
		{"default_lookback_short", "scan_interval: 17h9m\n", []string{"lookback 72h0m0s", "scan_interval 17h9m0s", "at least 72h1m48s"}},
		{"four_intervals_without_the_jitter", "scan_interval: 15m\nlookback: 1h\n", []string{"lookback 1h0m0s", "10% late", "at least 1h3m0s"}},
		{"lookback_at_the_rule", "scan_interval: 10h\nlookback: 42h\n", nil},
		{"four_intervals_and_the_jitter", "scan_interval: 15m\nlookback: 63m\n", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := load(writeConfig(t, tc.head+minimal), tokenEnv)
			if tc.want == nil {
				if err != nil {
					t.Errorf("Load(%s) = %v, want nil: the lookback covers two intervals and one scan at its limit", tc.name, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Load(%s) = nil error, want the lookback refused", tc.name)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Load(%s) = %q, want it to name %q", tc.name, err, w)
				}
			}
		})
	}
}

// TestMaxScanInterval_keeps_two_scans_inside_the_listing_retention pins the
// coupling between the interval ceiling and the store: two scan starts may be
// one scan at its limit plus the longest jittered wait apart, and the store
// keeps when it last listed a repository longer than that, so a gap after
// the longest wait is still reported.
func TestMaxScanInterval_keeps_two_scans_inside_the_listing_retention(t *testing.T) {
	gap := ScanLimit(maxScanInterval) + maxWait(maxScanInterval)
	if gap >= runstate.WorkflowRetention {
		t.Errorf("two scans at maxScanInterval %s can start %s apart, want under the listing retention %s", maxScanInterval, gap, runstate.WorkflowRetention)
	}
}

func TestMaxScanInterval_is_the_longest_whole_hour_the_longest_lookback_covers(t *testing.T) {
	if err := (source{}).overlap(maxScanInterval, maxLookback); err != nil {
		t.Errorf("overlap(maxScanInterval %s, maxLookback %s) = %v, want nil", maxScanInterval, maxLookback, err)
	}
	if err := (source{}).overlap(maxScanInterval+time.Hour, maxLookback); err == nil {
		t.Errorf("overlap(%s, maxLookback %s) = nil, want refused: maxScanInterval is not the longest whole hour", maxScanInterval+time.Hour, maxLookback)
	}
}

func TestMaxWait_bounds_every_jittered_wait_of_the_scan_loop(t *testing.T) {
	for _, interval := range []time.Duration{time.Minute, 15 * time.Minute, 17*time.Hour + 9*time.Minute, maxScanInterval} {
		for range 200 {
			if d := scheduler.JitteredDelay(interval, ScanJitter); d > maxWait(interval) {
				t.Fatalf("JitteredDelay(%s, ScanJitter) = %s, want at most maxWait %s", interval, d, maxWait(interval))
			}
		}
	}
}

func TestConnection_Instance_names_one_forge_in_every_spelling(t *testing.T) {
	tests := []struct{ url, want string }{
		{"https://github.test", "https://github.test"},
		{"HTTPS://GitHub.Test", "https://github.test"},
		{"https://github.test:443", "https://github.test"},
		{"http://git.test:80", "http://git.test"},
		{"https://git.test:8443", "https://git.test:8443"},
		{"https://git.test/Forge/", "https://git.test/Forge"},
		{"https://[2001:DB8::1]:443", "https://[2001:db8::1]"},
		{"https://[2001:db8::1]:8443", "https://[2001:db8::1]:8443"},
		{"https://www.github.com", "https://github.com"},
		{"https://api.github.com", "https://github.com"},
		{"http://github.com", "https://github.com"},
		{"http://WWW.GitHub.com:80/x", "https://github.com"},
		{"https://github.com/some/path", "https://github.com"},
	}
	for _, tc := range tests {
		c := Connection{URL: tc.url}
		if got := c.Instance(); got != tc.want {
			t.Errorf("Connection{URL: %q}.Instance() = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestLoad_missing_file_with_old_variables_names_the_migration(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"GITHUB_OWNER", "GITHUB_TOKEN"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := load(filepath.Join(t.TempDir(), "config.yaml"), env(map[string]string{name: "example"}))
			if err == nil || !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "README") {
				t.Fatalf("Load(missing) with %s set = %v, want a not-exist error pointing at the README migration", name, err)
			}
			if strings.Contains(err.Error(), "example") {
				t.Errorf("Load(missing) error %q carries the variable's value, want its name only", err)
			}
		})
	}
}

func TestLoad_missing_file_is_a_not_exist_error(t *testing.T) {
	t.Parallel()
	_, _, err := load(filepath.Join(t.TempDir(), "config.yaml"), env(map[string]string{"GITHUB_OWNER": "", "GITHUB_TOKEN": ""}))
	if !errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "README") {
		t.Fatalf("Load(missing) with no old variable set = %v, want os.ErrNotExist and no migration hint", err)
	}
}

func TestLoad_refuses_a_fifo_without_blocking(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := mkfifo(path); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	if _, _, err := Load(path); err == nil {
		t.Fatal("Load(fifo) = nil error, want a refusal")
	}
}

func TestLoad_never_logs(t *testing.T) {
	rec := capture.Default(t)
	if _, _, err := load(writeConfig(t, "scan_interval: nope\n"+minimal), tokenEnv); err != nil {
		t.Fatalf("Load = error %v", err)
	}
	if _, _, err := load(writeConfig(t, "bogus: 1\n"), tokenEnv); err == nil {
		t.Fatal("Load(bogus) = nil error")
	}
	if rec.Len() != 0 {
		t.Errorf("Load logged %d record(s) %v, want none: warnings are returned, never logged", rec.Len(), rec.Messages())
	}
}

func TestScanIntervalFromFile(t *testing.T) {
	t.Parallel()
	if got := scanIntervalFromFile(writeConfig(t, "scan_interval: 5m\n"+minimal), tokenEnv); got != 5*time.Minute {
		t.Errorf("ScanIntervalFromFile(5m) = %v, want 5m0s", got)
	}
	if got := scanIntervalFromFile(filepath.Join(t.TempDir(), "absent.yaml"), tokenEnv); got != 15*time.Minute {
		t.Errorf("ScanIntervalFromFile(absent) = %v, want 15m0s", got)
	}
	if got := scanIntervalFromFile(writeConfig(t, "scan_interval: 5m\nbogus: 1\n"), tokenEnv); got != 15*time.Minute {
		t.Errorf("ScanIntervalFromFile(invalid file) = %v, want 15m0s", got)
	}
}

func TestPath_reads_CONFIG_PATH(t *testing.T) {
	t.Setenv("CONFIG_PATH", "")
	if got := Path(); got != "/config/config.yaml" {
		t.Errorf("Path() with CONFIG_PATH unset = %q, want /config/config.yaml", got)
	}
	for _, want := range []string{"/tmp/forge-scout.yaml", " /tmp/forge scout.yaml ", "   "} {
		t.Setenv("CONFIG_PATH", want)
		if got := Path(); got != want {
			t.Errorf("Path() with CONFIG_PATH=%q = %q, want it verbatim", want, got)
		}
	}
}

func TestLoad_quotes_the_path_it_could_not_read(t *testing.T) {
	path := filepath.Join(t.TempDir(), "padded ")
	_, _, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), strconv.Quote(path)) {
		t.Errorf("Load(%q) error = %v, want it to quote the path", path, err)
	}
}

func mkfifo(path string) error { return syscall.Mkfifo(path, 0o600) }

// loadExcludes loads a file whose one connection carries rules, below a
// top-level list top, and returns that connection.
func loadExcludes(t *testing.T, top, rules string) Connection {
	t.Helper()
	body := "exclude:\n" + top + minimal + "    exclude:\n" + rules
	if top == "" {
		body = minimal + "    exclude:\n" + rules
	}
	cfg, _, err := load(writeConfig(t, body), tokenEnv)
	if err != nil {
		t.Fatalf("Setup: Load(%q) = %v", body, err)
	}
	return cfg.Connections[0]
}

func TestConnection_Excluded_needs_every_condition_of_one_rule(t *testing.T) {
	t.Parallel()
	c := loadExcludes(t, "", "      - {author: renovate-bot, label: dependencies}\n")
	tests := []struct {
		name string
		item Item
		want bool
	}{
		{"both", Item{Kind: KindPullRequest, Author: "renovate-bot", Labels: []string{"ci", "dependencies"}}, true},
		{"author_alone", Item{Kind: KindPullRequest, Author: "renovate-bot", Labels: []string{"ci"}}, false},
		{"label_alone", Item{Kind: KindPullRequest, Author: "someone", Labels: []string{"dependencies"}}, false},
		{"neither", Item{Kind: KindIssue, Author: "someone"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, got := c.Excluded(&tc.item); got != tc.want {
				t.Errorf("Excluded(%+v) = %t, want %t", tc.item, got, tc.want)
			}
		})
	}
}

func TestConnection_Excluded_matches_any_one_rule_and_names_the_first(t *testing.T) {
	t.Parallel()
	c := loadExcludes(t, "  - {author: tribble-trouble}\n", "      - {label: dependencies}\n      - {author: Tribble-Trouble, label: dependencies}\n")
	tests := []struct {
		name string
		item Item
		rule string
		want bool
	}{
		{"top_level_rule", Item{Kind: KindPullRequest, Author: "tribble-trouble"}, "exclude[1]", true},
		{"connection_rule", Item{Kind: KindIssue, Author: "someone", Labels: []string{"dependencies"}}, "connections[1].exclude[1]", true},
		{"both_match_the_first_is_named", Item{Kind: KindPullRequest, Author: "tribble-trouble", Labels: []string{"dependencies"}}, "exclude[1]", true},
		{"no_rule", Item{Kind: KindPullRequest, Author: "someone", Labels: []string{"bug"}}, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rule, got := c.Excluded(&tc.item)
			if got != tc.want || rule != tc.rule {
				t.Errorf("Excluded(%+v) = %q, %t, want %q, %t", tc.item, rule, got, tc.rule, tc.want)
			}
		})
	}
}

func TestConnection_Excluded_reads_each_condition(t *testing.T) {
	t.Parallel()
	pr := func(it Item) Item { it.Kind = KindPullRequest; return it }
	issue := func(it Item) Item { it.Kind = KindIssue; return it }
	tests := []struct {
		name, rule string
		item       Item
		want       bool
	}{
		{"kind_pull_request_takes_a_pull_request", "{kind: pull_request}", pr(Item{}), true},
		{"kind_pull_request_leaves_an_issue", "{kind: pull_request}", issue(Item{}), false},
		{"kind_issue_takes_an_issue", "{kind: issue}", issue(Item{}), true},
		{"kind_issue_leaves_a_pull_request", "{kind: issue}", pr(Item{}), false},
		{"author_ignores_case", "{author: Renovate}", issue(Item{Author: "renovate"}), true},
		{"author_is_exact", "{author: renovate}", issue(Item{Author: "renovate[bot]"}), false},
		{"a_bot_rule_takes_the_graphql_login", "{author: 'renovate[bot]'}", pr(Item{Author: "renovate", Bot: true}), true},
		{"a_login_rule_takes_the_rest_bot_login", "{author: renovate}", pr(Item{Author: "Renovate[bot]", Bot: true}), true},
		{"a_bot_rule_leaves_a_person_of_that_name", "{author: 'renovate[bot]'}", pr(Item{Author: "renovate"}), false},
		{"label_ignores_case", "{label: Dependencies}", pr(Item{Labels: []string{"DEPENDENCIES"}}), true},
		{"label_is_exact", "{label: dep}", pr(Item{Labels: []string{"dependencies"}}), false},
		{"label_on_no_labels", "{label: dep}", pr(Item{}), false},
		{"title_matches_anywhere", "{title: 'deps'}", pr(Item{Title: "chore(deps): bump x"}), true},
		{"title_anchors_hold", "{title: '^deps'}", pr(Item{Title: "chore(deps): bump x"}), false},
		{"title_is_case_sensitive", "{title: 'Deps'}", pr(Item{Title: "chore(deps): bump x"}), false},
		{"title_takes_the_raw_bytes", "{title: '\\x1b\\[31m'}", issue(Item{Title: "red \x1b[31mtitle"}), true},
		{"repo_ignores_case", "{repo: Owner/Name}", issue(Item{Repo: "owner/name"}), true},
		{"repo_is_exact", "{repo: owner/name}", issue(Item{Repo: "owner/name-2"}), false},
		{"repo_under_subgroups", "{repo: group/sub/name}", issue(Item{Repo: "group/sub/name"}), true},
		{"padded_author_is_not_repaired", "{author: ' renovate '}", issue(Item{Author: "renovate"}), false},
		{"padded_label_is_not_repaired", "{label: ' dependencies '}", pr(Item{Labels: []string{"dependencies"}}), false},
		{"padded_repo_is_not_repaired", "{repo: ' owner/name '}", issue(Item{Repo: "owner/name"}), false},
		{"draft_true_takes_a_draft", "{draft: true}", pr(Item{Draft: true}), true},
		{"draft_true_leaves_a_ready_pull_request", "{draft: true}", pr(Item{}), false},
		{"draft_false_takes_a_ready_pull_request", "{draft: false}", pr(Item{}), true},
		{"draft_false_never_takes_an_issue", "{draft: false}", issue(Item{}), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := loadExcludes(t, "", "      - "+tc.rule+"\n")
			if _, got := c.Excluded(&tc.item); got != tc.want {
				t.Errorf("rule %s Excluded(%+v) = %t, want %t", tc.rule, tc.item, got, tc.want)
			}
		})
	}
}

func TestConnection_Excluded_with_no_rule_keeps_every_item(t *testing.T) {
	t.Parallel()
	cfg, _, err := load(writeConfig(t, minimal), tokenEnv)
	if err != nil {
		t.Fatalf("Setup: Load(minimal) = %v", err)
	}
	c := cfg.Connections[0]
	if rule, got := c.Excluded(&Item{Kind: KindPullRequest, Author: "renovate[bot]", Labels: []string{"dependencies"}}); got {
		t.Errorf("Excluded with no rule = %q, true, want false", rule)
	}
}

func TestLoad_the_shipped_example_config(t *testing.T) {
	t.Parallel()
	cfg, warns, err := load(filepath.Join("..", "..", "config.example.yaml"), env(map[string]string{"GITHUB_TOKEN": "test-token", "FORGEJO_TOKEN": "test-token"}))
	if err != nil || len(warns) != 0 {
		t.Fatalf("Load(config.example.yaml) = %v, warnings %v, want the example to load clean", err, warns)
	}
	if len(cfg.Connections) == 0 {
		t.Error("config.example.yaml declares no connection")
	}
}

func TestLoad_refuses_a_token_variable_outside_token(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"connections:\n  - name: ${GITHUB_TOKEN}\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n",
		"connections:\n  - name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [\"${GITHUB_TOKEN}\"]\n",
		"connections:\n  - name: a\n    url: https://github.com\n    token: &t ${GITHUB_TOKEN}\n    owners: [o]\n    bot_authors: [*t]\n",
		"connections:\n  - name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n    security:\n      skip_repos: [\"o/${GITHUB_TOKEN}\"]\n",
	} {
		_, _, err := load(writeConfig(t, body), env(map[string]string{"GITHUB_TOKEN": "secret-token-value"}))
		if err == nil || strings.Contains(err.Error(), "secret-token-value") || !strings.Contains(err.Error(), "outside token") {
			t.Errorf("Load(%q) = %v, want a refusal that does not carry the value", body, err)
		}
	}
}

// mergedConnections is a file whose second connection merges the first
// through a YAML merge key and adds fields.
func mergedConnections(fields string) string {
	return "connections:\n  - &c\n    name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o1, o2]\n  - <<: *c\n" + fields
}

func TestLoad_a_connection_merges_another_through_a_merge_key(t *testing.T) {
	t.Parallel()
	lookup := env(map[string]string{"GITHUB_TOKEN": "test-token", "OTHER_TOKEN": "other-token"})
	tests := []struct{ name, fields, url, token string }{
		{"overrides_the_token", "    name: b\n    url: https://git.example.lan\n    token: ${OTHER_TOKEN}\n", "https://git.example.lan", "other-token"},
		{"inherits_the_token", "    name: b\n    url: https://gitlab.com\n", "https://gitlab.com", "test-token"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, _, err := load(writeConfig(t, mergedConnections(tc.fields)), lookup)
			if err != nil {
				t.Fatalf("Load(%s) = %v, want it loaded: a merged token is the connection's token", tc.name, err)
			}
			b := cfg.Connections[1]
			if b.Name != "b" || b.URL != tc.url || b.Token.Reveal() != tc.token || !slices.Equal(b.Owners, []string{"o1", "o2"}) {
				t.Errorf("Load(%s) connection 2 = name %q url %q token-set %t owners %v, want b %s, the expected token, the merged owners [o1 o2]",
					tc.name, b.Name, b.URL, b.Token.Reveal() == tc.token, b.Owners, tc.url)
			}
		})
	}
}

func TestLoad_a_name_merged_twice_is_shown_as_its_reference(t *testing.T) {
	t.Parallel()
	body := "connections:\n  - &c\n    name: ${FORGE_SCOUT_NAME}\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n  - <<: *c\n    url: https://gitlab.com\n"
	_, _, err := load(writeConfig(t, body), env(map[string]string{"GITHUB_TOKEN": "test-token", "FORGE_SCOUT_NAME": "hidden-name"}))
	if err == nil || !strings.Contains(err.Error(), `connection "${FORGE_SCOUT_NAME}" is named twice`) || strings.Contains(err.Error(), "hidden-name") {
		t.Errorf("Load = %v, want the merged name refused as named twice and shown as its reference, never its value", err)
	}
}

func TestLoad_refuses_a_token_variable_merged_outside_token(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, body, where string }{
		{"bot_author", "connections:\n  - <<: {bot_authors: [\"${X_TOKEN}\"]}\n    name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n", "connections[1].bot_authors[1]"},
		{"url_a_token_reads", "connections:\n  - <<: {url: \"${FORGE_SCOUT_SECRET}\"}\n    name: a\n    token: ${FORGE_SCOUT_SECRET}\n    owners: [o]\n", "connections[1].url"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := load(writeConfig(t, tc.body), env(map[string]string{"GITHUB_TOKEN": "test-token", "X_TOKEN": "x-token-value", "FORGE_SCOUT_SECRET": "https://opaque-credential.example"}))
			if err == nil || !strings.Contains(err.Error(), tc.where+": a token variable is referenced outside token") || strings.Contains(err.Error(), "x-token-value") || strings.Contains(err.Error(), "opaque-credential") {
				t.Errorf("Load(%s) = %v, want a refusal naming %s, the path the decode merges the value to, and no value", tc.name, err, tc.where)
			}
		})
	}
}

// TestLoad_refuses_a_merge_tag_on_a_key_whose_value_is_no_mapping pins go-yaml
// v4's rule that a !!merge tag makes any key a merge key: with a scalar or a
// list of scalars as its value the decode refuses the file, and the refusal
// carries no value.
func TestLoad_refuses_a_merge_tag_on_a_key_whose_value_is_no_mapping(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, body string }{
		{"url", "connections:\n  - name: a\n    !!merge url: \"${X_TOKEN}\"\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n"},
		{"owners", "connections:\n  - name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    !!merge owners: [\"${X_TOKEN}\"]\n"},
		{"name", "connections:\n  - url: https://github.com\n    !!merge name: ${X_TOKEN}\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n"},
		{"token", "connections:\n  - name: a\n    url: https://github.com\n    !!merge token: ${GITHUB_TOKEN}\n    owners: [o]\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := load(writeConfig(t, tc.body), env(map[string]string{"GITHUB_TOKEN": "test-token", "X_TOKEN": "x-token-value"}))
			if err == nil || strings.Contains(err.Error(), "x-token-value") || strings.Contains(err.Error(), "test-token") {
				t.Errorf("Load(%s) = %v, want the merge of a non-mapping refused with no value", tc.name, err)
			}
		})
	}
}

// TestLoad_follows_a_merge_tag_on_any_key pins the walk to go-yaml v4's merge
// keys: a !!merge-tagged key of any name merges its mapping, so a value it
// brings in is judged at the path the decode puts it.
func TestLoad_follows_a_merge_tag_on_any_key(t *testing.T) {
	t.Parallel()
	refused := "connections:\n  - name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n    !!merge extra: {bot_authors: [\"${X_TOKEN}\"]}\n"
	lookup := env(map[string]string{"GITHUB_TOKEN": "test-token", "X_TOKEN": "x-token-value"})
	_, _, err := load(writeConfig(t, refused), lookup)
	if err == nil || !strings.Contains(err.Error(), "connections[1].bot_authors[1]: a token variable is referenced outside token") || strings.Contains(err.Error(), "x-token-value") {
		t.Errorf("Load = %v, want a refusal naming connections[1].bot_authors[1], where the decode merges the value, and no value", err)
	}
	merged := "connections:\n  - name: a\n    url: https://github.com\n    !!merge creds: {token: \"${GITHUB_TOKEN}\"}\n    owners: [o]\n"
	cfg, _, err := load(writeConfig(t, merged), lookup)
	if err != nil {
		t.Fatalf("Load = %v, want it loaded: the merged token is the connection's token", err)
	}
	if got := cfg.Connections[0].Token.Reveal(); got != "test-token" {
		t.Errorf("Load token = %q, want the merged test-token", got)
	}
}

// TestLoad_judges_only_the_last_merge_key_of_a_mapping pins go-yaml v4's rule
// that of several merge keys in one mapping only the last merges: the token
// comes from it, so its variable is a token variable and the url naming it
// is refused, while the earlier merge key's token is never read.
func TestLoad_judges_only_the_last_merge_key_of_a_mapping(t *testing.T) {
	t.Parallel()
	body := "connections:\n  - <<: {token: \"${GITHUB_TOKEN}\"}\n    !!merge last: {token: \"${FORGE_SCOUT_SECRET}\"}\n    name: a\n    url: \"${FORGE_SCOUT_SECRET}\"\n    owners: [o]\n"
	_, _, err := load(writeConfig(t, body), env(map[string]string{"GITHUB_TOKEN": "test-token", "FORGE_SCOUT_SECRET": "https://opaque-credential.example"}))
	if err == nil || !strings.Contains(err.Error(), "connections[1].url: a token variable is referenced outside token") || strings.Contains(err.Error(), "opaque-credential") {
		t.Errorf("Load = %v, want the url refused for naming the last merge key's token variable, and no value", err)
	}
}

// TestLoad_names_a_key_as_the_decode_does pins the walk to the field name the
// decode reads from a key, through an alias or a !!binary tag, and to the null
// key it skips: otherwise a token written under such a key is judged as some
// other value, and a token variable it names can reach a logged url.
func TestLoad_names_a_key_as_the_decode_does(t *testing.T) {
	t.Parallel()
	lookup := env(map[string]string{"GITHUB_TOKEN": "test-token", "FORGE_SCOUT_SECRET": "opaque-credential", "X_TOKEN": "x-token-value"})
	refused := []struct{ name, body string }{
		{"alias_key", "connections:\n  - <<: {token: \"${GITHUB_TOKEN}\"}\n    name: a\n    owners: [&t token]\n    *t : \"${FORGE_SCOUT_SECRET}\"\n    url: \"https://forge.example/${FORGE_SCOUT_SECRET}\"\n"},
		{"binary_key", "connections:\n  - <<: {token: \"${GITHUB_TOKEN}\"}\n    name: a\n    owners: [o]\n    !!binary dG9rZW4= : \"${FORGE_SCOUT_SECRET}\"\n    url: \"https://forge.example/${FORGE_SCOUT_SECRET}\"\n"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := load(writeConfig(t, tc.body), lookup)
			if err == nil || !strings.Contains(err.Error(), "connections[1].url: a token variable is referenced outside token") || strings.Contains(err.Error(), "opaque-credential") {
				t.Errorf("Load(%s) = %v, want the url refused for naming the token's variable, and no value", tc.name, err)
			}
		})
	}
	loaded := []struct{ name, body string }{
		{"merged_binary_token", "connections:\n  - <<: {!!binary dG9rZW4= : \"${GITHUB_TOKEN}\"}\n    name: a\n    url: https://github.com\n    owners: [o]\n"},
		{"merged_alias_token", "connections:\n  - name: a\n    url: https://github.com\n    owners: [&t token]\n    <<: {*t : \"${GITHUB_TOKEN}\"}\n"},
		{"merged_null_key", "connections:\n  - name: a\n    <<: {~: \"${X_TOKEN}\", url: https://github.com}\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n"},
		{"null_key_holding_a_cycle", "connections:\n  - name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n    ~: &a [*a]\n"},
	}
	for _, tc := range loaded {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, _, err := load(writeConfig(t, tc.body), lookup)
			if err != nil {
				t.Fatalf("Load(%s) = %v, want it loaded", tc.name, err)
			}
			if got := cfg.Connections[0].Token.Reveal(); got != "test-token" {
				t.Errorf("Load(%s) token = %q, want test-token", tc.name, got)
			}
		})
	}
}

// TestDecode_refuses_a_quoted_merge_key_in_a_merged_mapping pins that go-yaml
// v4 merges a quoted "<<" in as an ordinary key, which the strict decode
// refuses as unknown, so nothing reads its value.
func TestDecode_refuses_a_quoted_merge_key_in_a_merged_mapping(t *testing.T) {
	t.Parallel()
	body := "connections:\n  - <<: {\"<<\": \"${X_TOKEN}\", url: https://github.com}\n    name: a\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n"
	lookup := env(map[string]string{"GITHUB_TOKEN": "test-token", "X_TOKEN": "x-token-value"})
	_, _, _, err := decode(writeConfig(t, body), lookup)
	if err == nil || !strings.Contains(err.Error(), `unknown configuration key "<<"`) || strings.Contains(err.Error(), "x-token-value") {
		t.Errorf("decode = %v, want the quoted \"<<\" refused as an unknown key, with no value", err)
	}
}

func TestLoad_an_own_key_replaces_a_merged_value_whole(t *testing.T) {
	t.Parallel()
	body := "connections:\n  - &c\n    name: a\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [o1, o2]\n    exclude: [{author: a, label: l}]\n" +
		"  - <<: *c\n    name: b\n    url: https://gitlab.com\n    owners: [o3]\n    exclude:\n      - {author: x}\n"
	cfg, _, err := load(writeConfig(t, body), tokenEnv)
	if err != nil {
		t.Fatalf("Load = %v, want it loaded: b's own exclude list replaces a's, label included", err)
	}
	b := cfg.Connections[1]
	if len(b.Exclude) != 1 || b.Exclude[0].Author != "x" || b.Exclude[0].Label != "" || !slices.Equal(b.Owners, []string{"o3"}) {
		t.Errorf("connection 2 = exclude %+v owners %v, want only its own rule {author: x} and its own owners [o3]", b.Exclude, b.Owners)
	}
}

// TestDecode_source_holds_the_values_the_decode_keeps_through_merge_keys pins
// the walk to go-yaml's merge precedence (see mappingScalars): through an
// own key, a nested merge and a sequence merge, source agrees with the decoded
// values and holds nothing at a path the decode did not fill.
func TestDecode_source_holds_the_values_the_decode_keeps_through_merge_keys(t *testing.T) {
	t.Parallel()
	body := `
connections:
  - &base
    name: base
    url: https://base.example
    api_url: https://base.example/api
    token: ${BASE_TOKEN}
    owners: [base]
  - &x
    <<: *base
    name: x
    url: https://x.example
  - &y
    name: y
    url: https://y.example
    api_url: https://y.example/api
    token: ${Y_TOKEN}
    owners: [y1, y2]
  - <<: [*x, *y]
    name: z
`
	fc, src, _, err := decode(writeConfig(t, body), env(map[string]string{"BASE_TOKEN": "base-token", "Y_TOKEN": "y-token"}))
	if err != nil {
		t.Fatalf("decode = %v, want nil", err)
	}
	for path, want := range map[string]string{
		"connections[4].name":      "z",
		"connections[4].url":       "https://x.example",
		"connections[4].api_url":   "https://base.example/api",
		"connections[4].token":     "${BASE_TOKEN}",
		"connections[4].owners[1]": "base",
	} {
		if got, ok := src[path]; !ok || got != want {
			t.Errorf("source[%s] = %q, %t, want %q", path, got, ok, want)
		}
	}
	for path := range src {
		if strings.Contains(path, "<<") {
			t.Errorf("source has the path %s, which no decoded value has", path)
		}
	}
	for i, c := range fc.Connections {
		at := connectionPath(i)
		if src[at+".name"] != c.Name || src[at+".url"] != c.URL || src[at+".api_url"] != c.APIURL {
			t.Errorf("source %s = name %q url %q api_url %q, want the decoded %q %q %q", at, src[at+".name"], src[at+".url"], src[at+".api_url"], c.Name, c.URL, c.APIURL)
		}
		for j := range len(c.Owners) + 1 {
			got, ok := src[at+".owners["+strconv.Itoa(j+1)+"]"]
			if j < len(c.Owners) && got != c.Owners[j] || j == len(c.Owners) && ok {
				t.Errorf("source %s.owners[%d] = %q, %t, want the decoded owners %v and nothing past them", at, j+1, got, ok, c.Owners)
			}
		}
	}
}

func TestLoad_refuses_a_variable_a_token_reads_anywhere_else(t *testing.T) {
	const secret = "https://credential.example/opaque-token"
	t.Parallel()
	body := "connections:\n  - name: a\n    url: ${FORGE_SCOUT_SECRET}\n    token: ${FORGE_SCOUT_SECRET}\n    owners: [o]\n"
	cfg, warns, err := load(writeConfig(t, body), env(map[string]string{"FORGE_SCOUT_SECRET": secret}))
	if err == nil {
		t.Fatalf("Load = url %q, nil error, want a refusal: the url would log the token variable", cfg.Connections[0].URL)
	}
	if strings.Contains(err.Error(), "opaque-token") || !strings.Contains(err.Error(), "outside token") {
		t.Errorf("Load error = %q, want a refusal naming the place, never the value", err)
	}
	for _, w := range warns {
		for _, a := range w.Attrs {
			if strings.Contains(a.Value.String(), "opaque-token") {
				t.Errorf("Load warning %q carries the token value", w.Msg)
			}
		}
	}
}

func TestLoad_a_prefixed_variable_no_token_reads_expands_in_any_value(t *testing.T) {
	t.Parallel()
	body := "connections:\n  - name: a\n    url: ${FORGE_SCOUT_GITHUB_URL}\n    token: ${GITHUB_TOKEN}\n    owners: [o]\n"
	cfg, _, err := load(writeConfig(t, body), env(map[string]string{"GITHUB_TOKEN": "test-token", "FORGE_SCOUT_GITHUB_URL": "https://github.example"}))
	if err != nil {
		t.Fatalf("Load with FORGE_SCOUT_GITHUB_URL as the url = %v, want it loaded", err)
	}
	if got := cfg.Connections[0].URL; got != "https://github.example" {
		t.Errorf("Load url = %q, want https://github.example expanded", got)
	}
}

func TestLoad_an_unreferenced_token_variable_never_refuses_the_file(t *testing.T) {
	t.Parallel()
	body := "connections:\n  - name: github\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n    owners: [github]\n"
	if _, _, err := load(writeConfig(t, body), env(map[string]string{"GITHUB_TOKEN": "test-token", "X_TOKEN": "github"})); err != nil {
		t.Errorf("Load with an unrelated X_TOKEN whose value appears in the file = %v, want it loaded: the file never references X_TOKEN", err)
	}
}

// TestLoad_never_shows_a_value_expanded_from_the_environment plants a value
// through FORGE_SCOUT_SECRET on every path that warns or errors. No error or
// warning may carry it, in any form a diagnostic would print it; one that
// would name the value names the reference instead.
func TestLoad_never_shows_a_value_expanded_from_the_environment(t *testing.T) {
	t.Parallel()
	const ref = "${FORGE_SCOUT_SECRET}"
	conn := func(name, fields string) string {
		return "  - name: " + name + "\n    url: https://github.com\n    token: ${GITHUB_TOKEN}\n" + fields
	}
	owned := "    owners: [o]\n"
	tests := []struct {
		name, secret, doc string
		// shown are the forms a diagnostic would print the value in, beside
		// the value itself.
		shown []string
		// named is whether the diagnostic names the value's reference.
		named bool
	}{
		{"scan_interval_above_ceiling", "999h", "scan_interval: " + ref + "\nlookback: 720h\n" + minimal, []string{"999h0m0s"}, true},
		{"scan_interval_below_floor", "7s", "scan_interval: " + ref + "\n" + minimal, nil, true},
		{"scan_interval_invalid", "hunter2-interval", "scan_interval: " + ref + "\n" + minimal, nil, false},
		{"lookback_above_ceiling", "9999h", "lookback: " + ref + "\n" + minimal, []string{"9999h0m0s"}, true},
		{"lookback_invalid", "never-valid", "lookback: " + ref + "\n" + minimal, nil, false},
		{"log_level_invalid", "chatty-secret", "log_level: " + ref + "\n" + minimal, nil, false},
		{"log_level_above_info", "Warn+3", "log_level: " + ref + "\n" + minimal, []string{"WARN+3"}, true},
		{"lookback_short_of_the_interval", "3h", "scan_interval: 1h\nlookback: " + ref + "\n" + minimal, []string{"3h0m0s"}, true},
		{"interval_too_long_for_the_lookback", "7h", "scan_interval: " + ref + "\nlookback: 8h\n" + minimal, []string{"7h0m0s", "14h0m0s", "29h24m0s"}, true},
		{"name_invalid", "Not A Name", "connections:\n" + conn(ref, owned), nil, false},
		{"name_twice", "twin", "connections:\n" + conn(ref, owned) + conn(ref, owned), nil, true},
		{"name_labels_another_problem", "labelled", "connections:\n" + conn(ref, ""), nil, true},
		{"url_invalid", "ftp://secret-host.example", "connections:\n  - name: a\n    url: " + ref + "\n    token: ${GITHUB_TOKEN}\n" + owned, nil, false},
		{"url_plaintext", "http://plain-host.example", "connections:\n  - name: a\n    url: " + ref + "\n    token: ${GITHUB_TOKEN}\n" + owned, nil, false},
		{"api_url_invalid", "https://user:pw@api-host.example", "connections:\n" + conn("a", owned+"    api_url: "+ref+"\n"), nil, false},
		{"owner_twice", "secret-owner", "connections:\n" + conn("a", "    owners: [\""+ref+"\", \""+ref+"\"]\n"), nil, true},
		{"owner_invalid", "bad owner!", "connections:\n" + conn("a", "    owners: [\""+ref+"\"]\n"), nil, false},
		{"exclude_repos_bare", "secretrepo", "connections:\n" + conn("a", owned+"    exclude_repos: [\""+ref+"\"]\n"), nil, false},
		{"skip_repos_bare", "secretskip", "connections:\n" + conn("a", owned+"    security:\n      skip_repos: [\""+ref+"\"]\n"), nil, false},
		{"exclude_title_invalid", "(secret-unclosed", "exclude:\n  - {title: \"" + ref + "\"}\n" + minimal, []string{"secret-unclosed"}, false},
		{"exclude_repo_bare", "secretexcluded", "exclude:\n  - {repo: \"" + ref + "\"}\n" + minimal, nil, false},
		{"exclude_kind_invalid", "secret-kind", "exclude:\n  - {kind: \"" + ref + "\"}\n" + minimal, nil, false},
		{"decode_type_mismatch", "notabool-secret", "connections:\n" + conn("a", owned+"    private_addresses: "+ref+"\n"), nil, false},
		{"token_beside_another_problem", "tok-secret-value", "connections:\n  - name: a\n    url: https://github.com\n    token: " + ref + "\n", nil, false},
		{"token_variable_elsewhere", "tok-elsewhere-value", "connections:\n  - name: a\n    url: https://github.com\n    token: " + ref + "\n" + owned + "    bot_authors: [\"" + ref + "\"]\n", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, warns, err := load(writeConfig(t, tc.doc), env(map[string]string{"GITHUB_TOKEN": "test-token", "FORGE_SCOUT_SECRET": tc.secret}))
			var said []string
			if err != nil {
				said = append(said, err.Error())
			}
			for _, w := range warns {
				said = append(said, w.Msg)
				for _, a := range w.Attrs {
					said = append(said, a.Key+"="+a.Value.String())
				}
			}
			if len(said) == 0 {
				t.Fatalf("Load(%s) = no error and no warning, want a diagnostic", tc.name)
			}
			text := strings.Join(said, "\n")
			for _, v := range append([]string{tc.secret}, tc.shown...) {
				if strings.Contains(text, v) {
					t.Errorf("Load(%s) says %q, which carries the expanded value as %q", tc.name, text, v)
				}
			}
			if tc.named && !strings.Contains(text, ref) {
				t.Errorf("Load(%s) says %q, want the value named as %s", tc.name, text, ref)
			}
		})
	}
}
