// Command readonce reads one site once with the code the app reads with, and
// prints what waits for the person as JSON. It stores nothing and changes
// nothing. It is a tool for comparing two versions of forge-scout, and no
// part of the image.
//
//	FORGE_TOKEN=... readonce https://github.com owner [owner ...]
//
// With FORGE_ROUNDS and FORGE_DATA it reads that many rounds of repositories
// and open items instead, keeps them in a new store in that folder, and says
// what each round changed.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/masked"
)

// runDays is how far back runs are read.
const runDays = 8

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], masked.NewSecret(os.Getenv("FORGE_TOKEN")), os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "readonce:", err)
		os.Exit(1)
	}
}

// report is what a reading found.
type report struct {
	As      string            `json:"as"`
	Waiting []waiting         `json:"waiting"`
	Cut     map[string]string `json:"cut"`
	Counts  map[string]int    `json:"counts"`
	Items   []item            `json:"items"`
	Seconds float64           `json:"seconds"`
	Calls   int               `json:"calls"`
	Free    int               `json:"unchanged"`
}

// item is one open item, whether or not it waits.
type item struct {
	Repo   string   `json:"repo"`
	Kind   string   `json:"kind"`
	Why    string   `json:"why"`
	Labels []string `json:"labels"`
	Number int      `json:"number"`
}

type waiting struct {
	Since  time.Time    `json:"since,omitzero"`
	Reason needs.Reason `json:"reason"`
	Repo   string       `json:"repo"`
	Kind   string       `json:"kind"`
	What   string       `json:"what"`
	Number int          `json:"number,omitempty"`
}

func run(ctx context.Context, args []string, token masked.Secret, out io.Writer) error {
	if len(args) < 2 || token.IsZero() {
		return errors.New("usage: FORGE_TOKEN=... readonce <address> <owner> [owner ...]")
	}
	began := time.Now()
	rep := report{Cut: map[string]string{}, Counts: map[string]int{}}
	conn := forgeapi.Connection{WebBaseURL: args[0]}
	gate := &half.Gate{}
	hook := gate.Hook()
	counted := hook.After
	hook.After = func(ctx context.Context, a forgeapi.Attempt, ans forgeapi.Answer) {
		counted(ctx, a, ans)
		count(&rep, ans.NotModified)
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
	if n, _ := strconv.Atoi(os.Getenv("FORGE_ROUNDS")); n > 0 {
		return rounds(ctx, r, args[0], args[1:], n, os.Getenv("FORGE_DATA"), &rep, gate, out)
	}
	rep.As = r.Login()
	read(ctx, r, args[1:], time.Now(), &rep)
	rep.Seconds = time.Since(began).Seconds()
	enc := json.NewEncoder(out)
	enc.SetIndent("", " ")
	return enc.Encode(&rep)
}
