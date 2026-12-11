// Package admin is the admin socket: HTTP over a unix socket that only
// processes of forge-scout's own user can reach.
package admin

import (
	"log/slog"
	"net"
	"net/http"

	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/ownersock"
)

// Listen binds the socket at path, in a directory of its own that it
// creates at 0700 when missing. A directory open to group or other fails
// with filesafe.ErrModeTooOpen, and a socket another live process answers
// on refuses the start. Closing the listener removes the socket.
func Listen(path string, logger *slog.Logger) (net.Listener, error) {
	return ownersock.Listen(ownersock.Config{Path: path, Logger: logger})
}

// Server is the socket's server. It answers every request not_found until
// the socket has verbs.
func Server(logger *slog.Logger) *http.Server {
	srv := httpserver.New(httpserver.Chain(httpserver.NotFound(nil),
		httpserver.Logging(httpserver.WithLogger(logger)),
		httpserver.Recoverer(httpserver.WithRecoverLogger(logger)),
	), httpserver.WithSlogErrorLog(slog.LevelWarn))
	srv.ConnContext = ownersock.ConnContext
	return srv
}
