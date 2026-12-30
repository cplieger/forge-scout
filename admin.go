package main

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/envx"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
)

// socket is where the running app takes the commands of whoever runs the server.
func socket(dataDir string) string { return filepath.Join(dataDir, "admin", "admin.sock") }

// admin serves the commands for the day nobody can sign in, to processes of
// forge-scout's own user alone. Where the socket cannot be, the app runs without
// them.
func (a *app) admin(ctx context.Context, dataDir string, logger *slog.Logger) {
	ln, err := ownersock.Listen(ownersock.Config{Path: socket(dataDir), Logger: logger})
	if err != nil {
		logger.Error("app.admin.unavailable", "error", err, "hint", "forge-scout admin does not work: only the user forge-scout runs as may be able to write "+envDataDir.String()+" and its folder admin")
		return
	}
	mux := http.NewServeMux()
	mux.Handle(accessadmin.Path, accessadmin.Handler(accessadmin.Config{
		Program: program, Logger: logger, Accounts: func() *account.Service { return a.people },
	}))
	srv := httpserver.New(httpserver.Chain(mux, httpserver.Recoverer()))
	srv.ConnContext = ownersock.ConnContext
	a.runs(ctx, "the admin socket", func(ctx context.Context) error { return httpserver.Run(ctx, srv, ln) })
}

// command asks the running server for what p.args names.
func adminCommand(ctx context.Context, p *proc, args []string) int {
	dataDir := envx.Source{Lookup: p.lookup}.String(envDataDir)
	if dataDir == "" {
		dataDir = defaultDataDir
	}
	return accessadmin.Run(ctx, accessadmin.Command{Program: program, Socket: socket(dataDir), Args: args, Stdout: p.stdout, Stderr: p.stderr})
}

// adminDetail explains each of the commands.
func adminDetail() string {
	var b strings.Builder
	b.WriteString("For the day nobody can sign in. Run it on the server, as the user forge-scout\nruns as, while forge-scout runs. The secret goes to standard output, and every\nother word to standard error.\n\n")
	for _, v := range accessadmin.Verbs() {
		b.WriteString("  " + strings.TrimSpace(v.Name+" "+v.Args) + "\n    " + v.Help + "\n")
	}
	b.WriteString("\nIt finds the server by " + envDataDir.String() + ".\n\nExit codes: 0, 1 when it is refused or no server answers, 2 on a usage error.")
	return b.String()
}
