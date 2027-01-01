package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"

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
	envSocket  = envx.K("ADMIN_SOCKET")
	envFormat  = envx.K("LOG_FORMAT")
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
	// socket is where forge-scout takes the commands of whoever runs the server.
	socket string
}

// readEnv reads the environment through lookup. It fails, naming each variable, on a
// folder or path nothing can be kept in and on two ports that are one.
func readEnv(lookup func(string) (string, bool)) (*env, error) {
	src := envx.Source{Lookup: lookup}
	listen := func(key envx.Key, def string) httpserver.ListenSetting {
		return httpserver.ListenSetting{Name: key.String(), Addr: httpserver.ListenAddr(src.String(key), def)}
	}
	e := &env{
		https: listen(envHTTPS, defaultHTTPS), plain: listen(envPlain, defaultPlain), ops: listen(envOps, defaultOps),
		dataDir: cmp.Or(src.String(envDataDir), defaultDataDir), socket: socket(lookup),
	}
	e.keyPath = cmp.Or(src.String(envKeyPath), filepath.Join(e.dataDir, "keys", "forge-scout.key"))
	var wrong []error
	for _, p := range []struct {
		key  envx.Key
		path string
	}{{envDataDir, e.dataDir}, {envKeyPath, src.String(envKeyPath)}, {envSocket, src.String(envSocket)}} {
		if p.path != "" && !filepath.IsAbs(p.path) {
			wrong = append(wrong, fmt.Errorf("%s is no absolute path: begin it with /. It has %d characters, and is not shown because it may be something else", p.key, len([]rune(p.path))))
		}
	}
	if filepath.IsAbs(e.dataDir) {
		wrong = append(wrong, folder(e.dataDir))
	}
	return e, together(append(wrong, httpserver.CheckListenAddrs(e.https, e.plain, e.ops)))
}

// folder reports a data folder that is not there.
func folder(dir string) error {
	info, err := os.Stat(dir)
	if err == nil && !info.IsDir() {
		err = errors.New("it is a file")
	}
	if err == nil {
		return nil
	}
	if cause := errors.Unwrap(err); cause != nil { // it repeats the whole path
		err = cause
	}
	return fmt.Errorf("%s %q: %w: mount a folder there that belongs to the user forge-scout runs as", envDataDir, shown(dir), err)
}

// keyName is the key file as a log line names it: below the data folder by its path there, and
// elsewhere as a person has entered it.
func (e *env) keyName() string {
	if below, err := filepath.Rel(e.dataDir, e.keyPath); err == nil && filepath.IsLocal(below) {
		return below
	}
	return e.keyPath
}

// together are all of errs in one line, nil where none is an error.
func together(errs []error) (all error) {
	for _, err := range errs {
		switch {
		case err == nil:
		case all == nil:
			all = err
		default:
			all = fmt.Errorf("%w; %w", all, err)
		}
	}
	return all
}

func shown(path string) string { return textsafe.SanitizeSingleLineBounded(path, 256) }

// socket is ADMIN_SOCKET, as the admin command reads it too. Without it the socket lies
// in the data folder: whatever user the container runs as can write there, and in /run
// only root.
func socket(lookup func(string) (string, bool)) string {
	src := envx.Source{Lookup: lookup}
	return cmp.Or(src.String(envSocket), filepath.Join(cmp.Or(src.String(envDataDir), defaultDataDir), "admin", "admin.sock"))
}

// readOpsAddr is OPS_LISTEN_ADDR as the health command reads it too.
func readOpsAddr(lookup func(string) (string, bool)) string {
	return httpserver.ListenAddr(envx.Source{Lookup: lookup}.String(envOps), defaultOps)
}
