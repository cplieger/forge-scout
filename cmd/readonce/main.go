// Command readonce reads one site a few times with the code the app reads
// with, keeps what it finds in a store of its own, and prints what each round
// changed and cost as JSON. It changes nothing at the site, and it is no part
// of the image.
//
//	FORGE_TOKEN=... FORGE_DATA=<folder> FORGE_ROUNDS=4 readonce https://github.com owner [owner ...]
//
// FORGE_RUNS=yes reads the workflow runs too, FORGE_RUNS=only nothing else.
// FORGE_FINDINGS=yes reads the security findings with each whole round.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"sync"

	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/masked"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], masked.NewSecret(os.Getenv("FORGE_TOKEN")), os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "readonce:", err)
		os.Exit(1)
	}
}

// report counts the calls, and those answered "unchanged".
type report struct {
	Calls, Free int
	mu          sync.Mutex
}

func (r *report) count(unchanged bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Calls++
	if unchanged {
		r.Free++
	}
}

func run(ctx context.Context, args []string, token masked.Secret, out io.Writer) error {
	if len(args) < 2 || token.IsZero() || os.Getenv("FORGE_DATA") == "" {
		return errors.New("usage: FORGE_TOKEN=... FORGE_DATA=<folder> readonce <address> <owner> [owner ...]")
	}
	var rep report
	conn := forgeapi.Connection{WebBaseURL: args[0]}
	gate := &half.Gate{}
	hook := gate.Hook()
	counted := hook.After
	hook.After = func(ctx context.Context, a forgeapi.Attempt, ans forgeapi.Answer) {
		counted(ctx, a, ans)
		rep.count(ans.NotModified)
	}
	opts := []forgeapi.Option{forgeapi.WithMutations(false), forgeapi.WithLogger(slog.New(slog.DiscardHandler)), forgeapi.WithAttemptHook(hook)}
	src, err := forgeapi.NewStaticSource(conn, token, opts...)
	if err != nil {
		return err
	}
	conn.Credential = src
	c, err := forgeapi.Open(ctx, conn, opts...)
	if err != nil {
		return err
	}
	defer c.Close()
	r, err := sites.NewReader(ctx, c)
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(os.Getenv("FORGE_ROUNDS"))
	return rounds(ctx, r, args[0], args[1:], max(n, 1), os.Getenv("FORGE_DATA"), &rep, gate, out)
}
