package main

import (
	"errors"
	"net/http"
	"slices"

	"github.com/cplieger/forge-scout/internal/server"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
)

// pages are what a browser gets: forge-scout's own, or while a file does not open, one that
// says what is wrong with it.
func pages(c *server.Config, broken []store.Broken) (http.Handler, error) {
	var missing []httpserver.OutageFile
	for _, b := range broken {
		if f := (httpserver.OutageFile{Setting: envDataDir.String(), Class: classOf(b.Err)}); !slices.Contains(missing, f) {
			missing = append(missing, f)
		}
	}
	if len(missing) == 0 {
		return httpserver.SPA(httpserver.SPAConfig{Errors: c.Errors, Logger: c.Logger, APIPrefix: wirespec.Prefix})
	}
	return httpserver.OutagePage(httpserver.OutageConfig{
		Errors: c.Errors, Title: program + " cannot work", App: program, APIPrefix: wirespec.Prefix, Files: missing, Restart: true,
	})
}

func classOf(err error) httpserver.OutageClass {
	switch {
	case errors.Is(err, sqlitestore.ErrDamaged):
		return httpserver.OutageDamaged
	case errors.Is(err, sqlitestore.ErrNewer):
		return httpserver.OutageNewer
	}
	return httpserver.OutageUnreadable
}
