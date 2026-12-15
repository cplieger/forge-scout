package wire

import (
	"net/http"
	"testing"
)

// TestNoOwnCodeAnswersAnAuthorizationStatus pins that every code of
// forge-scout's own set answers neither 401 nor 403. Those statuses mean
// access's guard refused the caller, and the binder sends each one to the
// guard's refusal audit. A forge refusing a connection's token is the
// connection's state, answered 409 like the forge's other refusals.
func TestNoOwnCodeAnswersAnAuthorizationStatus(t *testing.T) {
	for code, spec := range Specs() {
		if spec.Status == http.StatusUnauthorized || spec.Status == http.StatusForbidden {
			t.Errorf("%s answers %d; an upstream's refusal answers 409", code, spec.Status)
		}
	}
	if got := Specs()[CodeTokenForbidden].Status; got != http.StatusConflict {
		t.Errorf("token_forbidden answers %d, want 409", got)
	}
}
