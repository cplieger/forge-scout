package poll

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
)

// How long after one refresh the next one can begin: of one connection, and of
// all.
const (
	oneAgain = 15 * time.Second
	allAgain = time.Minute
)

const codeTooSoon errcode.Code = "refresh_too_soon"

// RefreshRequest says what to read now.
type RefreshRequest struct {
	// Connection is the id of one, and without it all are read.
	Connection *wire.ConnectionID `json:"connection,omitempty"`
}

// Calls are the calls that start a reading.
func (r *Rounds) Calls() *httpwire.Adapter {
	const name = "refresh"
	return &httpwire.Adapter{
		Name: name, Watch: r.watch,
		Specs: map[errcode.Code]httpwire.Spec{
			codeTooSoon: {Status: http.StatusTooManyRequests, RetryAfter: allAgain, Remediation: "Wait as long as Retry-After says: the last refresh has just begun.", NoEffect: true},
		},
		Owners: []*httpwire.Owner{storewire.Owner()},
		Endpoints: []httpwire.Endpoint{{
			Name: "connections.refresh", Method: http.MethodPost, Path: "/connections/refresh", Access: wire.Right(accounts.RightTriage), Adapter: name,
			Request: reflect.TypeFor[RefreshRequest](), Codes: []errcode.Code{wire.CodeConnectionUnknown, codeTooSoon},
			Summary: "Read the connections now", Description: "Begins to read one connection, or all of them, from the start, and does not wait for the end: reading.read_at in connections.list moves when it is over. It tries again a connection that had stopped, too. One can be read again after 15 seconds, all after a minute.",
		}},
		Bindings: []httpwire.Binding{httpwire.Bind("connections.refresh", r.refresh)},
	}
}

func (r *Rounds) refresh(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, RefreshRequest, httpwire.None]) (httpwire.None, error) {
	id, again := int64(0), allAgain
	if c.Body.Connection != nil {
		at, err := r.c.Store.ConnectionAt(ctx, string(*c.Body.Connection))
		if errors.Is(err, keep.ErrNoConnection) {
			return httpwire.None{}, &httpwire.Error{Code: wire.CodeConnectionUnknown, Message: "no connection has this id"}
		}
		if err != nil {
			return httpwire.None{}, err
		}
		id, again = at.ID, oneAgain
	}
	if wait := r.allow(id, again); wait > 0 {
		return httpwire.None{}, &httpwire.Error{Code: codeTooSoon, Message: "a refresh has just begun", RetryAfter: wait}
	}
	r.Refresh(id)
	return httpwire.None{}, nil
}

// allow takes the turn of a refresh of connection, or answers how long to wait
// for it.
func (r *Rounds) allow(connection int64, again time.Duration) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if wait := again - now.Sub(r.asked[connection]); wait > 0 {
		return wait
	}
	r.asked[connection] = now
	return 0
}
