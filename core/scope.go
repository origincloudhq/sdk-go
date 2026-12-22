package core

import (
	"context"
	"errors"
	"net/http"
	"sync"
)

// A TokenScope holds one consistency token for the calls made with it,
// apart from the client's: see [WithTokenScope]. The zero value is an empty
// scope, ready to use. It is safe for concurrent use, and must not be
// copied after first use.
type TokenScope struct {
	mu    sync.Mutex
	token string
}

// Token returns the consistency token the scope holds, or empty when it
// holds none.
func (s *TokenScope) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

// SetToken replaces the consistency token the scope holds, such as with one
// an earlier process kept; an empty token empties the scope.
func (s *TokenScope) SetToken(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token
}

// remove forgets refused if it is still the token held: one that replaced
// it in the meantime stays.
func (s *TokenScope) remove(refused string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == refused {
		s.token = ""
	}
}

type tokenScopeKey struct{}

// WithTokenScope returns a context whose calls use scope's consistency
// token instead of the client's: each presents the token the scope holds,
// none when it holds none, and the token it is answered with replaces the
// scope's. The client's token is neither sent nor changed. A nil scope
// takes away the scope ctx carries.
//
// An operation started with such a context keeps the scope: waiting on it
// uses the scope too, unless the context given to [Operation.Wait] carries
// another.
//
// When the API refuses the scope's token as malformed, which it does before
// the call does anything, the token is removed from the scope and the call
// is sent again without it.
func WithTokenScope(ctx context.Context, scope *TokenScope) context.Context {
	return context.WithValue(ctx, tokenScopeKey{}, scope)
}

// tokenScope returns the scope ctx carries, or nil when it carries none.
func tokenScope(ctx context.Context) *TokenScope {
	scope, _ := ctx.Value(tokenScopeKey{}).(*TokenScope)
	return scope
}

// The message of the 400 the API refuses a request with whose consistency
// token header isn't a token it issued, before the request does anything.
const malformedTokenMessage = "the Origin-Consistency-Token header must be a token a response of this API carried"

// refusedToken reports whether err is the API refusing the consistency
// token presented.
func refusedToken(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.HTTPStatus == http.StatusBadRequest && apiErr.Message == malformedTokenMessage
}
