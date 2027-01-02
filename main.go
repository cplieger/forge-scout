// Package main is forge-scout v4: a web UI over the items waiting on you
// across GitHub, GitLab, Gitea and Forgejo instances.
//
// main is the composition root; all logic lives in internal/*.
package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/settings"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/core/memlimit"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/health/v2/probe"
	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storecmd"
)

// version is what BUILD_VERSION of the image says, which is written into the finished
// image, else what -ldflags "-X main.version=..." set at build time.
var version = "dev"

// program is the program's name in what its commands say.
const program = "forge-scout"

// proc is what run reads from the process.
type proc struct {
	lookup func(string) (string, bool)
	stdout io.Writer
	stderr io.Writer
	logger *slog.Logger
	// level and form are the logger's, which two settings change.
	level *slog.LevelVar
	form  *slogx.FormatVar
	// failed counts the lines at ERROR.
	failed *measure.LabeledCounter
	args   []string
}

// logging has each line that tells of an error say why a call failed in one word, as
// cause.
var logging = slogx.Options{Cause: httpclient.CauseWord}

func main() {
	version = cmp.Or(os.Getenv("BUILD_VERSION"), version)
	logging.Output = logTo(os.Args[1:])
	failed := measure.NewErrorsLogged()
	logging.Errors = func(event string) { failed.Inc(event) }
	level, form := slogx.Setup(logging)
	memlimit.Set(memlimit.Config{Beside: 2 * sqlitestore.MemoryPerFile}) // for the two files of the store
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, &proc{args: os.Args[1:], lookup: os.LookupEnv, stdout: os.Stdout, stderr: os.Stderr, logger: slog.Default(), level: level, form: form, failed: failed})
	stop()
	os.Exit(code)
}

// logAs has the log go on at the level and in the form that the settings have.
func (p *proc) logAs(v *settings.Values) {
	p.level.Set(v.Slog())
	p.form.Set(v.Form())
}

// logTo is where the log goes: to standard output, as it always has, and for a command to
// standard error, since its answer stands on standard output.
func logTo(args []string) io.Writer {
	if len(args) == 0 {
		return os.Stdout
	}
	return os.Stderr
}

// command is a verb of the command line: maxArgs is how many arguments it
// takes, less than 0 for any number, and detail is the text help <verb> prints.
type command struct {
	name, args, summary, detail string
	maxArgs                     int
}

var commands = []command{
	{
		name: "health", summary: "probe the running server's ops listener",
		detail: fmt.Sprintf(`Asks GET /healthz on the ops listener over loopback, at the port
OPS_LISTEN_ADDR names (default %s), and writes the reason to standard error
when it fails or takes over %s. The image's HEALTHCHECK runs it.

Exit codes: 0 when /healthz answers 2xx, 1 otherwise, 2 on a usage error.`, defaultOps, probe.Budget),
	},
	{name: "admin", args: "<command>", summary: "help somebody who cannot sign in", maxArgs: -1, detail: adminDetail()},
	{
		name: "store", args: "<command>", summary: "check the data, or bring a backup back, while forge-scout is stopped", maxArgs: -1,
		detail: `Looks after the data in DATA_DIR while forge-scout is stopped, above all on the
day it does not start. forge-scout store help lists its commands, such as check,
backups, restore and back.

Exit codes: 0 when it is done, 1 when it could not be done or something was
found, 2 on a usage error.`,
	},
	{
		name: "version", summary: "print the build's version",
		detail: `Prints the build's version to standard output, the version label of
forge_scout_build_info. It reads no variable and needs no running server.

Exit codes: 0, or 2 on a usage error.`,
	},
	{
		name: "help", args: "[command]", summary: "list the commands, or explain one", maxArgs: 1,
		detail: `With no command, lists the commands; with one, explains its arguments and
exit codes. It reads no variable and needs no running server.

Exit codes: 0, or 2 when it names an unknown command or more than one.`,
	},
}

// run dispatches the command in p.args and returns the process exit code:
// no command serves until ctx is done, and a command of commands runs once.
// A usage error is exit 2 with its reason on stderr and one
// app.command.refused line, each naming the refused argument by its position
// and never its text; only serve and health read the environment.
func run(ctx context.Context, p *proc) int {
	if len(p.args) == 0 {
		return serve(ctx, p)
	}
	name, rest := p.args[0], p.args[1:]
	c, ok := lookup(name)
	if !ok {
		return usageError(p, 1, "is no command; forge-scout help lists the commands")
	}
	if c.maxArgs >= 0 && len(rest) > c.maxArgs {
		return usageError(p, 2+c.maxArgs, fmt.Sprintf("is one too many for %s; forge-scout help %s explains its arguments", name, name))
	}
	switch name {
	case "health":
		return probeHealth(p)
	case "admin":
		return adminCommand(ctx, p, rest)
	case "store":
		return storeCommand(ctx, p, rest)
	case "version":
		fmt.Fprintln(p.stdout, version)
		return 0
	}
	return help(p, rest)
}

func lookup(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// usageError refuses the argument at position, counted as os.Args counts
// it, with reason, which names the command at most: an argument can be a
// secret pasted into the wrong place.
func usageError(p *proc, position int, reason string) int {
	p.logger.Warn("app.command.refused", "position", position)
	fmt.Fprintf(p.stderr, "forge-scout: argument %d %s\n", position, reason)
	return 2
}

// help prints the command list with no topic, or the topic's usage and
// detail; an unknown topic is a usage error.
func help(p *proc, topic []string) int {
	if len(topic) == 0 {
		fmt.Fprint(p.stdout, `Usage: forge-scout [command]

With no command, forge-scout runs the server until it gets SIGTERM or
SIGINT. It exits 0 after a clean stop, and 1 when the start or a listener
fails.

Commands:
`)
		for _, c := range commands {
			fmt.Fprintf(p.stdout, "  %-16s %s\n", usageLine(c), c.summary)
		}
		fmt.Fprintln(p.stdout, "\nRun forge-scout help <command> for its arguments and exit codes.")
		return 0
	}
	c, ok := lookup(topic[0])
	if !ok {
		return usageError(p, 2, "is no help topic; forge-scout help lists the commands")
	}
	fmt.Fprintf(p.stdout, "Usage: forge-scout %s\n\n%s\n", usageLine(c), c.detail)
	return 0
}

func usageLine(c command) string {
	if c.args == "" {
		return c.name
	}
	return c.name + " " + c.args
}

// probeHealth asks the ops listener's /healthz on loopback: 0 when it
// answers 2xx, 1 otherwise, the reason on stderr.
func probeHealth(p *proc) int {
	return probe.CheckSetting(p.stderr, probe.Budget, envOps.String(), readOpsAddr(p.lookup), "/healthz")
}

// storeCommand is store, over the files that forge-scout itself opens.
func storeCommand(ctx context.Context, p *proc, args []string) int {
	e, err := readEnv(p.lookup)
	if err != nil {
		fmt.Fprintf(p.stderr, "forge-scout: %v\n", err)
		return 2
	}
	chosen, err := settings.New()
	if err != nil {
		fmt.Fprintf(p.stderr, "forge-scout: %v\n", err)
		return 1
	}
	signIn, _, err := accounts.SignIn(&accounts.WayIn{Logger: p.logger})
	if err != nil {
		fmt.Fprintf(p.stderr, "forge-scout: %v\n", err)
		return 1
	}
	c := store.Config{
		Data: e.dataDir, Version: version, Logger: p.logger, Signs: []string{e.keyPath},
		Settings: chosen.All(), SignIn: signIn.Settings(),
		KeyGone: func() bool {
			_, err := sealed.OpenKeyFileReadOnly(ctx, e.keyPath, sealed.WithLogger(slog.New(slog.DiscardHandler)))
			return err != nil
		},
	}
	return storecmd.Run(ctx, c.Backups(), args, p.stdout, p.stderr)
}
