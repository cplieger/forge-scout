package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
)

// admin serves the commands for the day nobody can sign in, to processes of
// forge-scout's own user alone. Where the socket cannot be, the app runs without
// them.
func (a *app) admin(e *env, logger *slog.Logger) {
	ln, err := ownersock.Listen(ownersock.Config{Path: e.socket, Logger: logger})
	if err != nil {
		logger.Error("app.admin.unavailable", "error", err, "detail", "forge-scout admin does not work: "+envSocket.String()+" has to be in a folder that forge-scout can write, and nobody else")
		return
	}
	mux := http.NewServeMux()
	mux.Handle(accessadmin.Path, accessadmin.Handler(accessadmin.Config{
		Program: program, Logger: logger, Accounts: func() *account.Service { return a.people },
		SetAddress: func(ctx context.Context, to string) (account.RulesImpact, error) {
			return a.signIn.SetAddress(ctx, a.people, to)
		},
		AddProxy: a.reach.AddProxy, ResetReach: a.reach.Reset,
		NewKey: func(ctx context.Context) (lost int, err error) {
			if lost, err = a.newKey(ctx); err != nil && !errors.Is(err, accessadmin.ErrKeyThere) {
				logger.Error("store.key.not_made", "setting", envKeyPath.String(), "path", e.keyName(), "error", err, "detail", "the command made no new key that counts: put right what the error names, then run it again. The folder of the key has to belong to the user forge-scout runs as")
			}
			return lost, err
		},
	}))
	srv := httpserver.New(httpserver.Chain(mux, httpserver.Recoverer()))
	srv.ConnContext = ownersock.ConnContext
	a.runs("admin", func(ctx context.Context) error { return httpserver.Run(ctx, srv, ln) })
}

// command asks the running server for what p.args names.
func adminCommand(ctx context.Context, p *proc, args []string) int {
	return accessadmin.Run(ctx, accessadmin.Command{Program: program, Socket: socket(p.lookup), Args: args, Stdout: p.stdout, Stderr: p.stderr})
}

// adminDetail explains each of the commands.
func adminDetail() string {
	var b strings.Builder
	b.WriteString("For the day nobody can sign in. Run it on the server, as the user forge-scout\nruns as, while forge-scout runs. The secret goes to standard output, and every\nother word to standard error.\n\n")
	for _, v := range accessadmin.Verbs() {
		b.WriteString("  " + strings.TrimSpace(v.Name+" "+v.Args) + "\n    " + v.Help + "\n")
	}
	b.WriteString("\nIt finds the server by " + envSocket.String() + ", or in the folder admin of " + envDataDir.String() + ".\n\nExit codes: 0, 1 when it is refused or no server answers, 2 on a usage error.")
	return b.String()
}
