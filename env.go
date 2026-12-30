package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/core/envx"
	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/httpserver/v3"
)

// The variables the process reads.
var (
	envHTTPS   = envx.K("LISTEN_ADDR")
	envPlain   = envx.K("PLAIN_LISTEN_ADDR")
	envOps     = envx.K("OPS_LISTEN_ADDR")
	envDataDir = envx.K("DATA_DIR")
	envKeyPath = envx.K("KEY_PATH")
	envHosts   = envx.K(wirespec.HostsSetting)
)

// Their defaults.
const (
	defaultHTTPS   = ":29240"
	defaultOps     = ":29241"
	defaultPlain   = ":29242"
	defaultDataDir = "/data"
)

// env is the environment as the process uses it.
type env struct {
	https, plain, ops httpserver.ListenSetting
	dataDir           string
	keyPath           string
	hosts             []string
}

// readEnv reads the environment through lookup. It fails, naming the variable, on a
// folder or path nothing can be kept in and on two ports that are one.
func readEnv(lookup func(string) (string, bool)) (*env, error) {
	src := envx.Source{Lookup: lookup}
	listen := func(key envx.Key, def string) httpserver.ListenSetting {
		return httpserver.ListenSetting{Name: key.String(), Addr: httpserver.ListenAddr(src.String(key), def)}
	}
	e := &env{
		https: listen(envHTTPS, defaultHTTPS), plain: listen(envPlain, defaultPlain), ops: listen(envOps, defaultOps),
		dataDir: cmp.Or(src.String(envDataDir), defaultDataDir),
		hosts:   httpserver.SplitHostSetting(src.String(envHosts)),
	}
	e.keyPath = cmp.Or(src.String(envKeyPath), filepath.Join(e.dataDir, "keys", "forge-scout.key"))
	for _, p := range []struct {
		key  envx.Key
		path string
	}{{envDataDir, e.dataDir}, {envKeyPath, e.keyPath}} {
		if !filepath.IsAbs(p.path) {
			return nil, fmt.Errorf("%s %q is not an absolute path", p.key, shown(p.path))
		}
	}
	info, err := os.Stat(e.dataDir)
	if err == nil && !info.IsDir() {
		err = errors.New("not a directory")
	}
	if err != nil {
		if cause := errors.Unwrap(err); cause != nil { // it repeats the whole path
			err = cause
		}
		return nil, fmt.Errorf("%s %q: %w", envDataDir, shown(e.dataDir), err)
	}
	return e, httpserver.CheckListenAddrs(e.https, e.plain, e.ops)
}

func shown(path string) string { return textsafe.SanitizeSingleLineBounded(path, 256) }

// readOpsAddr is OPS_LISTEN_ADDR as the health command reads it too.
func readOpsAddr(lookup func(string) (string, bool)) string {
	return httpserver.ListenAddr(envx.Source{Lookup: lookup}.String(envOps), defaultOps)
}
