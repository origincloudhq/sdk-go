package core

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"cloud.google.com/go/longrunning/autogen/longrunningpb"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
)

const refusal = `{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"` + malformedTokenMessage + `"}}`

// call sends a mutation that isn't idempotent, so that it is never retried.
func post(ctx context.Context, client *Client, path string) error {
	return client.Service("pvs", true).Call(ctx, Request{Method: http.MethodPost, Path: path}, &structpb.Struct{})
}

func TestConcurrentCallsKeepTheirScopesTokensApart(t *testing.T) {
	var (
		mu        sync.Mutex
		presented = map[string]string{}
		both      sync.WaitGroup
	)
	both.Add(2)
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		presented[r.URL.Path] = r.Header.Get(ConsistencyTokenHeader)
		mu.Unlock()
		// Neither is answered before both have arrived.
		both.Done()
		both.Wait()
		w.Header().Set(ConsistencyTokenHeader, "v1.answer-to"+r.URL.Path)
		_, _ = io.WriteString(w, `{}`)
	})
	client.SetConsistencyToken("v1.client")

	scopes := map[string]*TokenScope{"/a": new(TokenScope), "/b": new(TokenScope)}
	var done sync.WaitGroup
	for path, scope := range scopes {
		scope.SetToken("v1.held-by" + path)
		done.Go(func() {
			if err := post(WithTokenScope(context.Background(), scope), client, path); err != nil {
				t.Error(err)
			}
		})
	}
	done.Wait()

	for path, scope := range scopes {
		if presented[path] != "v1.held-by"+path || scope.Token() != "v1.answer-to"+path {
			t.Errorf("%s presented %q and holds %q", path, presented[path], scope.Token())
		}
	}
	if client.ConsistencyToken() != "v1.client" {
		t.Errorf("the client holds %q", client.ConsistencyToken())
	}
}

func TestAnEmptyScopePresentsNoToken(t *testing.T) {
	var presented []string
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		presented = append(presented, r.Header.Get(ConsistencyTokenHeader))
		if r.URL.Path == "/mutate" {
			w.Header().Set(ConsistencyTokenHeader, "v1.after-mutation")
		}
		_, _ = io.WriteString(w, `{}`)
	})
	client.SetConsistencyToken("v1.client")
	var scope TokenScope
	scoped := WithTokenScope(context.Background(), &scope)

	for _, c := range []struct {
		ctx  context.Context
		path string
	}{
		{scoped, "/read"},
		{scoped, "/mutate"},
		// An answer without a token leaves the scope's.
		{scoped, "/read"},
		{context.Background(), "/read"},
		// A nil scope takes the scope away.
		{WithTokenScope(scoped, nil), "/mutate"},
		{context.Background(), "/read"},
	} {
		if err := post(c.ctx, client, c.path); err != nil {
			t.Fatal(err)
		}
	}

	want := []string{"", "", "v1.after-mutation", "v1.client", "v1.client", "v1.after-mutation"}
	if strings.Join(presented, ",") != strings.Join(want, ",") {
		t.Fatalf("presented %q, want %q", presented, want)
	}
	if scope.Token() != "v1.after-mutation" {
		t.Fatalf("the scope holds %q", scope.Token())
	}
}

func TestARefusedTokenIsRemovedFromTheScopeOnly(t *testing.T) {
	var presented []string
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get(ConsistencyTokenHeader)
		presented = append(presented, token)
		if token != "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, refusal)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	})
	client.SetConsistencyToken("v1.client")
	var scope TokenScope
	scope.SetToken("stale")

	if err := post(WithTokenScope(context.Background(), &scope), client, "/x"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(presented, ",") != "stale," || scope.Token() != "" || client.ConsistencyToken() != "v1.client" {
		t.Fatalf("presented %q, the scope holds %q, the client %q", presented, scope.Token(), client.ConsistencyToken())
	}

	// Without a scope, the refusal is the call's answer, and the client
	// keeps its token.
	presented = nil
	err := post(context.Background(), client, "/x")
	if !refusedToken(err) || len(presented) != 1 || client.ConsistencyToken() != "v1.client" {
		t.Fatalf("err = %v, presented %q, the client holds %q", err, presented, client.ConsistencyToken())
	}
}

func TestAnyOtherRefusalKeepsTheScopesToken(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, badRequest)
	})
	var scope TokenScope
	scope.SetToken("v1.held")

	if err := post(WithTokenScope(context.Background(), &scope), client, "/x"); err == nil {
		t.Fatal("no error")
	}
	if scope.Token() != "v1.held" {
		t.Fatalf("the scope holds %q", scope.Token())
	}
}

func TestWaitUsesTheScopeTheOperationWasStartedIn(t *testing.T) {
	response, _ := anypb.New(&structpb.Struct{})
	var presented []string
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		presented = append(presented, r.Header.Get(ConsistencyTokenHeader))
		w.Header().Set(ConsistencyTokenHeader, "v1.done")
		writeOperation(t, w, &longrunningpb.Operation{
			Name: operationName, Done: true, Result: &longrunningpb.Operation_Response{Response: response},
		})
	})
	client.SetConsistencyToken("v1.client")
	start := func(scope *TokenScope) *Operation[*structpb.Struct] {
		return NewScopedOperation[*structpb.Struct](WithTokenScope(context.Background(), scope),
			client.Service("pvs", true), &longrunningpb.Operation{Name: operationName})
	}

	var started, other TokenScope
	started.SetToken("v1.started")
	if _, err := start(&started).Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if started.Token() != "v1.done" {
		t.Fatalf("the scope holds %q", started.Token())
	}

	// A scope given to Wait comes first.
	started.SetToken("v1.started")
	other.SetToken("v1.other")
	if _, err := start(&started).Wait(WithTokenScope(context.Background(), &other)); err != nil {
		t.Fatal(err)
	}
	if started.Token() != "v1.started" || other.Token() != "v1.done" {
		t.Fatalf("the scopes hold %q and %q", started.Token(), other.Token())
	}

	if strings.Join(presented, ",") != "v1.started,v1.other" || client.ConsistencyToken() != "v1.client" {
		t.Fatalf("presented %q, the client holds %q", presented, client.ConsistencyToken())
	}
}
