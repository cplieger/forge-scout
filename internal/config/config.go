// Package config loads forge-scout's configuration from one YAML file (default
// /config/config.yaml, CONFIG_PATH overrides): global cadence and logging, and
// the list of forge connections. A string value may reference an environment
// variable whose name ends in _TOKEN or starts with FORGE_SCOUT_ as ${NAME},
// so secrets stay in the environment. The decode is strict: an unknown key or
// a second document is an error.
//
// This package never logs: every non-fatal problem is returned as a Warning
// for the caller to emit. No error or warning carries a value expanded from
// the environment (see source.show).
package config

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/filesafe"
	"github.com/cplieger/go/masked"
	"github.com/cplieger/go/slogx"
	"github.com/cplieger/go/yamlenv"
	"go.yaml.in/yaml/v4"
)

// defaultPath is the container-internal config file path.
const defaultPath = "/config/config.yaml"

// Defaults and clamp bounds for the global keys.
const (
	DefaultScanInterval = 15 * time.Minute
	defaultLookback     = 72 * time.Hour
	minScanInterval     = time.Minute
	minLookback         = time.Hour
	maxLookback         = 720 * time.Hour
	// maxScanInterval is the longest whole hour the longest lookback still
	// covers (see overlap).
	maxScanInterval = 171 * time.Hour
	// maxConfigBytes bounds the read of a small document.
	maxConfigBytes = 1 << 20
)

// connectionName is the operator label, emitted as the connection field and
// used as a state key, so it is kept to a short, unambiguous token.
var connectionName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Config is the effective runtime configuration.
type Config struct {
	Connections  []Connection
	ScanInterval time.Duration
	Lookback     time.Duration
	LogLevel     slog.Level
}

// Connection is one configured forge instance. The two sets hold lowercased
// entries: repository paths and bot logins.
type Connection struct {
	ExcludeRepos map[string]bool
	BotAuthors   map[string]bool
	Name         string
	URL          string
	APIURL       string
	Token        masked.Secret
	Security     Security
	Owners       []string
	// Exclude is the file's top-level rules, then the connection's own.
	Exclude          []Exclude
	PrivateAddresses bool
	AllowPlaintext   bool
	// SecuritySet reports a security key written explicitly, which the
	// collector warns about on a product without code scanning.
	SecuritySet bool
}

// Security configures the code-scanning read.
type Security struct {
	// SkipRepos holds lowercased repository paths whose alerts are not read.
	SkipRepos map[string]bool
	Enabled   bool
	SkipForks bool
	// IncludePrivate reads private repositories too, which GitHub answers
	// only with Advanced Security on.
	IncludePrivate bool
}

// Warning is a non-fatal configuration message and its slog attributes.
type Warning struct {
	Msg   string
	Attrs []slog.Attr
}

// source is the document's scalar values as written, before expansion, by
// key path, such as connections[1].owners[2]. A value a YAML merge key brings
// in sits at the path the decode puts it (see mappingScalars).
type source map[string]string

type fileConfig struct {
	ScanInterval string           `yaml:"scan_interval"`
	Lookback     string           `yaml:"lookback"`
	LogLevel     string           `yaml:"log_level"`
	Connections  []fileConnection `yaml:"connections"`
	Exclude      []*fileExclude   `yaml:"exclude"`
}

type fileConnection struct {
	Security         *fileSecurity  `yaml:"security"`
	Name             string         `yaml:"name"`
	URL              string         `yaml:"url"`
	APIURL           string         `yaml:"api_url"`
	Token            string         `yaml:"token"`
	Owners           []string       `yaml:"owners"`
	ExcludeRepos     []string       `yaml:"exclude_repos"`
	Exclude          []*fileExclude `yaml:"exclude"`
	BotAuthors       []string       `yaml:"bot_authors"`
	PrivateAddresses bool           `yaml:"private_addresses"`
	AllowPlaintext   bool           `yaml:"allow_plaintext"`
}

type fileSecurity struct {
	Enabled        *bool    `yaml:"enabled"`
	SkipForks      *bool    `yaml:"skip_forks"`
	IncludePrivate *bool    `yaml:"include_private"`
	SkipRepos      []string `yaml:"skip_repos"`
}

// Path returns CONFIG_PATH as set, or defaultPath when it is unset or empty.
func Path() string {
	if p := os.Getenv("CONFIG_PATH"); p != "" {
		return p
	}
	return defaultPath
}

// Load reads, expands and validates the file at path. A missing file is an
// error wrapping os.ErrNotExist. Every validation problem is joined into the
// one error returned.
func Load(path string) (Config, []Warning, error) { return load(path, os.LookupEnv) }

func load(path string, lookup func(name string) (string, bool)) (Config, []Warning, error) {
	fc, src, unresolved, err := decode(path, lookup)
	if err != nil {
		return Config{}, nil, err
	}
	var warns []Warning
	cfg := Config{}
	cfg.ScanInterval, warns = src.duration(warns, "scan_interval", fc.ScanInterval, DefaultScanInterval, minScanInterval, maxScanInterval)
	cfg.Lookback, warns = src.duration(warns, "lookback", fc.Lookback, defaultLookback, minLookback, maxLookback)
	lvl, ok := slogx.ParseLevel(fc.LogLevel, slog.LevelInfo)
	if !ok {
		warns = append(warns, Warning{Msg: "invalid log_level, using default", Attrs: []slog.Attr{slog.String("default", "info")}})
	}
	cfg.LogLevel = lvl
	top, errs := excludeRules("exclude", fc.Exclude, src)
	conns, cerrs := connections(fc.Connections, top, src, unresolved)
	errs = append(errs, cerrs...)
	if err := src.overlap(cfg.ScanInterval, cfg.Lookback); err != nil {
		errs = append(errs, err)
	}
	// Every product line, scan complete included, is an INFO record.
	if lvl > slog.LevelInfo {
		errs = append(errs, fmt.Errorf("log_level %s would drop the lines forge-scout emits at info, so use debug or info", src.show("log_level", lvl.String())))
	}
	if len(errs) > 0 {
		return Config{}, nil, fmt.Errorf("config %q: %w", path, errors.Join(errs...))
	}
	cfg.Connections = conns
	if names := unresolvedOutsideTokens(unresolved, fc.Connections); len(names) > 0 {
		warns = append(warns, Warning{
			Msg:   "config references unset environment variables",
			Attrs: []slog.Attr{slog.String("names", strings.Join(names, ","))},
		})
	}
	return cfg, warns, nil
}

// ScanLimit is the longest one connection's scan may run at a scan interval:
// twice the interval.
func ScanLimit(interval time.Duration) time.Duration { return 2 * interval }

// ScanJitterPercent is how much each wait between two scans may differ from
// scan_interval, as a percentage.
const ScanJitterPercent = 10

// ScanJitter is ScanJitterPercent as the fraction the scan loop draws each
// wait with (scheduler.LoopOptions.Jitter).
const ScanJitter = ScanJitterPercent / 100.0

// maxWait bounds the scan loop's wait between two scans at interval.
func maxWait(interval time.Duration) time.Duration {
	return interval + interval*ScanJitterPercent/100
}

// Instance is the forge c.URL names, in one spelling for every equivalent
// URL: scheme and host lowercased, a default port and a trailing slash
// dropped. Every URL on a GitHub.com host (forge.GitHubDotcom) is
// https://github.com, as its API is one whatever the scheme or path. The
// path of any other instance is kept, since it can name another instance.
func (c *Connection) Instance() string {
	u, err := url.Parse(c.URL)
	if err != nil {
		return strings.ToLower(c.URL)
	}
	if forge.GitHubDotcom(u.Hostname()) {
		return "https://github.com"
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	switch {
	case port != "":
		host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		host = "[" + host + "]"
	}
	return scheme + "://" + host + path
}

// overlap refuses a lookback shorter than two of the scan loop's longest
// waits and one scan at its limit: every scan lists the lookback window, so
// each listing must reach back past the start of the one before it even
// after one scan is missed and the next runs to its limit, or runs created
// between them go unlisted.
func (s source) overlap(interval, lookback time.Duration) error {
	need := 2*maxWait(interval) + ScanLimit(interval)
	if lookback >= need {
		return nil
	}
	shown := s.show("lookback", lookback.String())
	// Every length below derives from the interval, so an expanded one
	// leaves the rule alone.
	if s.expanded("scan_interval") {
		return fmt.Errorf("lookback %s is shorter than two scan_interval %s each up to %d%% late plus one scan at its limit of twice scan_interval, "+
			"and every scan lists the lookback window, so raise lookback or lower scan_interval",
			shown, s["scan_interval"], ScanJitterPercent)
	}
	return fmt.Errorf("lookback %s is shorter than %s, which is two scan_interval %s each up to %d%% late plus one scan at its %s limit, "+
		"and every scan lists the lookback window, so set lookback to at least %s or lower scan_interval",
		shown, need, interval, ScanJitterPercent, ScanLimit(interval), need)
}

// ScanIntervalFromFile returns the file's effective scan interval, or the
// default on any error, without reporting anything: it serves the health probe.
func ScanIntervalFromFile(path string) time.Duration {
	return scanIntervalFromFile(path, os.LookupEnv)
}

func scanIntervalFromFile(path string, lookup func(name string) (string, bool)) time.Duration {
	cfg, _, err := load(path, lookup)
	if err != nil {
		return DefaultScanInterval
	}
	return cfg.ScanInterval
}

// decode reads and expands the file, and returns its values as written.
func decode(path string, lookup func(name string) (string, bool)) (fc fileConfig, src source, unresolved []string, err error) {
	raw, err := readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && legacyEnvSet(lookup) {
			return fileConfig{}, nil, nil, fmt.Errorf("read config %q: %w. forge-scout reads its settings from this file, not from environment variables such as GITHUB_OWNER. See the README", path, err)
		}
		return fileConfig{}, nil, nil, fmt.Errorf("read config %q: %w", path, err)
	}
	unresolved, err = yamlenv.Load(raw, &fc, allowedEnv, yamlenv.WithLookupEnv(lookup), yamlenv.WithSanitizeOptions(yamlenv.WithUnknownKeyEcho(true)))
	if err != nil {
		return fileConfig{}, nil, nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fileConfig{}, nil, nil, fmt.Errorf("parse config %q: %w", path, yamlenv.SanitizeDecodeError(err))
	}
	if where, ok := tokenRefOutsideToken(&doc); ok {
		return fileConfig{}, nil, nil, fmt.Errorf("config %q: %s: a token variable is referenced outside token, where it would be logged", path, where)
	}
	return fc, sourceOf(&doc), unresolved, nil
}

func sourceOf(doc *yaml.Node) source {
	s := source{}
	scalars(doc, "", false, func(path, value string, _ bool) bool {
		s[path] = value
		return true
	})
	return s
}

// show is how every error and warning names the value at path: as the file
// wrote it where it holds a ${NAME} reference, since the expanded value may
// be a secret, and as value otherwise.
func (s source) show(path, value string) string {
	if s.expanded(path) {
		return s[path]
	}
	return value
}

// expanded reports a value at path written with a ${NAME} reference.
func (s source) expanded(path string) bool { return varRef.MatchString(s[path]) }

// connectionPath is the key path of the connection at index.
func connectionPath(index int) string { return "connections[" + strconv.Itoa(index+1) + "]" }

// varRef matches a ${NAME} reference, in yamlenv's reference grammar.
var varRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// tokenRef matches a token scalar that is one reference and nothing else.
var tokenRef = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

// tokenRefOutsideToken reports where the raw document, before expansion,
// references a token variable in a value other than a connection's token:
// every other value can reach a log line or an error, so a token there would
// leak. A token variable is one whose name ends in _TOKEN, or an allowed one a
// token references. It reads references, never a variable's value.
func tokenRefOutsideToken(doc *yaml.Node) (where string, found bool) {
	tokenVars := map[string]bool{}
	scalars(doc, "", false, func(_, value string, token bool) bool {
		for _, m := range varRef.FindAllStringSubmatch(value, -1) {
			if token && allowedEnv(m[1]) {
				tokenVars[m[1]] = true
			}
		}
		return true
	})
	found = !scalars(doc, "", false, func(path, value string, token bool) bool {
		for _, m := range varRef.FindAllStringSubmatch(value, -1) {
			if !token && (strings.HasSuffix(m[1], "_TOKEN") || tokenVars[m[1]]) {
				where = cmp.Or(path, "the document")
				return false
			}
		}
		return true
	})
	return where, found
}

// scalars calls visit with every scalar value under n, its path, and whether
// it is a connection's token, until visit returns false; it reports whether
// the walk ran to the end. It follows aliases and merge keys with no cycle
// check, so it runs only on a document the decode accepted, which refuses an
// anchor that contains itself.
func scalars(n *yaml.Node, path string, tokenField bool, visit func(path, value string, token bool) bool) bool {
	n = deref(n)
	switch n.Kind {
	case yaml.ScalarNode:
		return visit(path, n.Value, tokenField)
	case yaml.MappingNode:
		return mappingScalars(n, path, map[string]bool{}, visit)
	default:
		for i, child := range n.Content {
			childPath := path
			if n.Kind == yaml.SequenceNode {
				childPath = path + "[" + strconv.Itoa(i+1) + "]"
			}
			if !scalars(child, childPath, false, visit) {
				return false
			}
		}
		return true
	}
}

// mappingScalars walks the values of a mapping's keys not yet in walked; only
// the token key of a connections entry is a token. The mappings a merge key
// names are walked after the mapping's own keys at the same path, in order
// and depth first (each one's own keys, then its merges), sharing walked so
// the first to write a key wins. That is go-yaml v4's default merge (its
// effectiveMapping: conflicts "first", and of several merge keys in one
// mapping only the last counts), so the walk visits exactly the values the
// decode keeps, at the paths it puts them.
func mappingScalars(n *yaml.Node, path string, walked map[string]bool, visit func(path, value string, token bool) bool) bool {
	connection := strings.HasPrefix(path, "connections[") && !strings.Contains(path, ".")
	var merge *yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if isMerge(k) {
			merge = v
			continue
		}
		name, ok := keyName(k)
		if !ok || walked[name] {
			continue
		}
		walked[name] = true
		if !scalars(v, strings.TrimPrefix(path+"."+name, "."), connection && name == "token", visit) {
			return false
		}
	}
	if merge == nil {
		return true
	}
	for _, m := range mergeSources(merge) {
		if !mappingScalars(m, path, walked, visit) {
			return false
		}
	}
	return true
}

// isMerge is go-yaml v4's merge-key test on a parsed key: any scalar tagged
// !!merge, which an explicit tag gives any name. A quoted "<<" resolves to
// !!str and is an ordinary key, which the strict decode refuses.
func isMerge(k *yaml.Node) bool {
	return k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge"
}

// keyName is the field name the decode reads from key k, through an alias or a
// tag such as !!binary, and false for a key it skips (a null) or cannot read.
func keyName(k *yaml.Node) (string, bool) {
	if deref(k).ShortTag() == "!!null" {
		return "", false
	}
	var name string
	if err := k.Decode(&name); err != nil {
		return "", false
	}
	return name, true
}

// mergeSources returns the mappings a merge key's value names, in order. The
// decode accepts only a mapping or a sequence of mappings there, so every
// node it returns is a mapping.
func mergeSources(v *yaml.Node) []*yaml.Node {
	v = deref(v)
	if v.Kind != yaml.SequenceNode {
		return []*yaml.Node{v}
	}
	out := make([]*yaml.Node, 0, len(v.Content))
	for _, e := range v.Content {
		out = append(out, deref(e))
	}
	return out
}

func deref(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		return n.Alias
	}
	return n
}

// readFile reads through an os.Root over the file's directory, so the open
// follows no symlink out of it and cannot block on a FIFO.
func readFile(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, _, err := filesafe.OpenRegularInRoot(root, filepath.Base(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return filesafe.ReadBoundedFile(context.Background(), f, maxConfigBytes)
}

// legacyEnvSet reports GITHUB_OWNER or GITHUB_TOKEN, the variables the
// environment-configured releases read, so a missing file beside one names
// the move to a file.
func legacyEnvSet(lookup func(name string) (string, bool)) bool {
	owner, _ := lookup("GITHUB_OWNER")
	token, _ := lookup("GITHUB_TOKEN")
	return owner != "" || token != ""
}

func allowedEnv(name string) bool {
	return strings.HasSuffix(name, "_TOKEN") || strings.HasPrefix(name, "FORGE_SCOUT_")
}

// duration parses one global duration key.
func (s source) duration(warns []Warning, key, raw string, def, lo, hi time.Duration) (time.Duration, []Warning) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, warns
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return def, append(warns, Warning{
			Msg:   "invalid " + key + ", using default",
			Attrs: []slog.Attr{slog.String("key", key), slog.String("default", def.String())},
		})
	}
	clamped := min(max(d, lo), hi)
	if clamped != d {
		warns = append(warns, Warning{
			Msg:   "config value clamped",
			Attrs: []slog.Attr{slog.String("key", key), slog.String("requested", s.show(key, d.String())), slog.String("clamped_to", clamped.String())},
		})
	}
	return clamped, warns
}

func connections(in []fileConnection, top []Exclude, src source, unresolved []string) ([]Connection, []error) {
	if len(in) == 0 {
		return nil, []error{errors.New("the file declares no connection, and at least one connection is required")}
	}
	var errs []error
	seen := make(map[string]bool, len(in))
	out := make([]Connection, 0, len(in))
	for i := range in {
		c, cerrs := connection(&in[i], i, top, src, unresolved)
		errs = append(errs, cerrs...)
		if c.Name != "" && seen[c.Name] {
			errs = append(errs, fmt.Errorf("connection %q is named twice", src.show(connectionPath(i)+".name", c.Name)))
		}
		seen[c.Name] = true
		out = append(out, c)
	}
	return out, errs
}

func connection(fc *fileConnection, index int, top []Exclude, src source, unresolved []string) (Connection, []error) {
	name := strings.TrimSpace(fc.Name)
	at := connectionPath(index)
	label := fmt.Sprintf("connection %d", index+1)
	var errs []error
	if !connectionName.MatchString(name) {
		errs = append(errs, fmt.Errorf("%s: name must match %s", label, connectionName))
	} else {
		label = fmt.Sprintf("connection %q", src.show(at+".name", name))
	}
	c := Connection{
		Name:             name,
		URL:              strings.TrimRight(strings.TrimSpace(fc.URL), "/"),
		APIURL:           strings.TrimRight(strings.TrimSpace(fc.APIURL), "/"),
		Token:            masked.NewSecret(fc.Token),
		PrivateAddresses: fc.PrivateAddresses,
		AllowPlaintext:   fc.AllowPlaintext,
		BotAuthors:       lowerSet(fc.BotAuthors),
	}
	own, eerrs := excludeRules(at+".exclude", fc.Exclude, src)
	errs = append(errs, eerrs...)
	c.Exclude = append(slices.Clone(top), own...)
	errs = append(errs, checkURL(label, "url", c.URL, true, c.AllowPlaintext)...)
	errs = append(errs, checkURL(label, "api_url", c.APIURL, false, c.AllowPlaintext)...)
	errs = append(errs, checkToken(label, c.Token.Reveal(), src[at+".token"], unresolved)...)
	var oerrs []error
	c.Owners, oerrs = owners(label, at+".owners", fc.Owners, src)
	errs = append(errs, oerrs...)
	var rerr error
	if c.ExcludeRepos, rerr = repoSet(label, "exclude_repos", fc.ExcludeRepos); rerr != nil {
		errs = append(errs, rerr)
	}
	sec, serr := security(label, fc.Security)
	if serr != nil {
		errs = append(errs, serr)
	}
	c.Security, c.SecuritySet = sec, fc.Security != nil
	return c, errs
}

// checkURL refuses the base-URL forms forgeapi's originAndPath refuses: no
// host, a bad port, userinfo, a query or a fragment. An empty query or fragment
// ("https://h/?", "https://h/#") counts: net/url keeps neither in RawQuery or
// Fragment. A private host is refused at connect, behind private_addresses.
func checkURL(label, key, raw string, required, plaintext bool) []error {
	if raw == "" {
		if required {
			return []error{fmt.Errorf("%s: %s is required", label, key)}
		}
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || !validPort(u.Port()) || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
		return []error{fmt.Errorf("%s: %s must be an absolute http(s) URL with a host, a port from 1 to 65535 if any, and no credentials, query or fragment", label, key)}
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if !plaintext {
			return []error{fmt.Errorf("%s: %s uses http, which needs allow_plaintext: true", label, key)}
		}
		return nil
	default:
		return []error{fmt.Errorf("%s: %s must use https or http", label, key)}
	}
}

// validPort reports an absent port or one from 1 to 65535.
func validPort(p string) bool {
	if p == "" {
		return true
	}
	n, err := strconv.ParseUint(p, 10, 16)
	return err == nil && n > 0
}

// checkToken refuses a token not written as exactly one ${NAME} reference
// (raw, before expansion), one naming a variable that is not allowed, unset
// (in unresolved, the names the expansion did not find) or blank, and one
// left unexpanded. An error names the variable, never a value. The expanded
// token is kept verbatim: the forge verifies its exact bytes.
func checkToken(label, token, raw string, unresolved []string) []error {
	if strings.TrimSpace(raw) == "" {
		return []error{fmt.Errorf("%s: token is required, as a ${NAME} reference such as ${GITHUB_TOKEN}", label)}
	}
	m := tokenRef.FindStringSubmatch(raw)
	switch {
	case m == nil:
		return []error{fmt.Errorf("%s: token must be one ${NAME} reference and nothing else, such as ${GITHUB_TOKEN}: the token's value comes from the environment, never from this file", label)}
	case !allowedEnv(m[1]):
		return []error{fmt.Errorf("%s: token references %s, which is not an allowed name (it must end in _TOKEN or start with FORGE_SCOUT_)", label, m[1])}
	case token == raw && slices.Contains(unresolved, m[1]):
		return []error{fmt.Errorf("%s: token references %s, which is not set", label, m[1])}
	case token == raw:
		// yamlenv expands only !!str scalars, so a tagged one keeps its reference.
		return []error{fmt.Errorf("%s: token references %s but was not expanded: write it as a plain or quoted ${NAME}, without a YAML tag", label, m[1])}
	case strings.TrimSpace(token) == "":
		return []error{fmt.Errorf("%s: token references %s, which is empty", label, m[1])}
	}
	return nil
}

func owners(label, at string, in []string, src source) ([]string, []error) {
	if len(in) == 0 {
		return nil, []error{fmt.Errorf("%s: at least one owner is required", label)}
	}
	var errs []error
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for i, raw := range in {
		o := strings.TrimSpace(raw)
		if err := forgeapi.ValidateOwner(forgeapi.FamilyGitLab, o); err != nil {
			errs = append(errs, fmt.Errorf("%s: owner %d is not a valid owner name or group path", label, i+1))
			continue
		}
		key := strings.ToLower(o)
		if seen[key] {
			errs = append(errs, fmt.Errorf("%s: owner %q is listed twice", label, src.show(at+"["+strconv.Itoa(i+1)+"]", o)))
			continue
		}
		seen[key] = true
		out = append(out, o)
	}
	return out, errs
}

// repoSet lowercases full repository paths. A bare name is refused: the same
// name can exist under several owners of one connection.
func repoSet(label, key string, in []string) (map[string]bool, error) {
	out := make(map[string]bool, len(in))
	for _, raw := range in {
		p := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "/"))
		if p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			return nil, fmt.Errorf("%s: %s entries are full owner/name paths", label, key)
		}
		out[p] = true
	}
	return out, nil
}

func security(label string, fs *fileSecurity) (Security, error) {
	s := Security{Enabled: true, SkipForks: true, SkipRepos: map[string]bool{}}
	if fs == nil {
		return s, nil
	}
	if fs.Enabled != nil {
		s.Enabled = *fs.Enabled
	}
	if fs.SkipForks != nil {
		s.SkipForks = *fs.SkipForks
	}
	if fs.IncludePrivate != nil {
		s.IncludePrivate = *fs.IncludePrivate
	}
	skip, err := repoSet(label, "security.skip_repos", fs.SkipRepos)
	if err != nil {
		return s, err
	}
	s.SkipRepos = skip
	return s, nil
}

func lowerSet(in []string) map[string]bool {
	out := make(map[string]bool, len(in))
	for _, raw := range in {
		if v := strings.ToLower(strings.TrimSpace(raw)); v != "" {
			out[v] = true
		}
	}
	return out
}

// unresolvedOutsideTokens returns the unresolved names no token references;
// an unresolved token is already a load error.
func unresolvedOutsideTokens(unresolved []string, conns []fileConnection) []string {
	var out []string
	for _, name := range unresolved {
		inToken := false
		for i := range conns {
			if strings.Contains(conns[i].Token, "${"+name+"}") {
				inToken = true
				break
			}
		}
		if !inToken {
			out = append(out, name)
		}
	}
	return out
}
