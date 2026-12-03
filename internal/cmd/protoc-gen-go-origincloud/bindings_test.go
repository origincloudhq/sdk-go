package main

import (
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/api/annotations"
)

func get(path string, additional ...*annotations.HttpRule) *annotations.HttpRule {
	return &annotations.HttpRule{Pattern: &annotations.HttpRule_Get{Get: path}, AdditionalBindings: additional}
}

// inOrder checks code holds each of wants after the one before it.
func inOrder(t *testing.T, code string, wants ...string) {
	t.Helper()
	rest := code
	for _, want := range wants {
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("%q is missing or out of order:\n%s", want, code)
		}
		rest = after
	}
}

func TestAMethodWithSeveralBindingsTriesThemInDeclaredOrder(t *testing.T) {
	code, err := generateScratch(t, scratchMethod("GetRole", ".scratch.Request",
		get("/v1/{name=roles/*}", get("/v1/{name=organizations/*/roles/*}"), get("/v1/{name=projects/*/roles/*}"))))
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, code,
		`c.service.RelativeName("name", req.GetName())`,
		`case core.PathMatches(n0, "roles/*"):`,
		`case core.PathMatches(n0, "organizations/*/roles/*"):`,
		`case core.PathMatches(n0, "projects/*/roles/*"):`,
		`core.PathField{Field: "name", Value: n0, Patterns: []string{"roles/*", "organizations/*/roles/*", "projects/*/roles/*"}},`,
		`c.service.Call(ctx, request, out)`)
	if strings.Count(code, "RelativeName(") != 1 {
		t.Errorf("name is read more than once:\n%s", code)
	}
}

func TestABindingWithoutVariablesNeedsEveryPathFieldEmpty(t *testing.T) {
	code, err := generateScratch(t, scratchMethod("ListRoles", ".scratch.Request",
		get("/v1/roles", get("/v1/{parent=organizations/*}/roles"), get("/v1/{parent=projects/*}/roles"))))
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, code,
		`case n0 == "":`,
		`core.Query(req)`,
		`case core.PathMatches(n0, "organizations/*"):`,
		`core.Query(req, "parent")`,
		`case core.PathMatches(n0, "projects/*"):`,
		`Patterns: []string{"organizations/*", "projects/*"}, Optional: true},`)
}

func TestEachBindingHasItsOwnVerbAndBody(t *testing.T) {
	rule := get("/v1/{name=files/*}", &annotations.HttpRule{Pattern: &annotations.HttpRule_Post{Post: "/v1/{parent=folders/*}"}, Body: "*"})
	code, err := generateScratch(t, scratchMethod("Fetch", ".scratch.Request", rule))
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, code,
		`case core.PathMatches(n0, "files/*"):`, `http.MethodGet`, `Query:`, `Idempotent: true`,
		`case core.PathMatches(n1, "folders/*"):`, `http.MethodPost`, `Body:   req,`, `default:`)
	_, post, _ := strings.Cut(code, "http.MethodPost")
	post, _, _ = strings.Cut(post, "default:")
	if strings.Contains(post, "Idempotent") {
		t.Errorf("the POST is repeatable:\n%s", code)
	}
}

func TestBindingsTheGeneratorRefuses(t *testing.T) {
	for want, rule := range map[string]*annotations.HttpRule{
		"nested additional_bindings": get("/v1/a", get("/v1/b", get("/v1/c"))),
		"every binding needs a path": get("/v1/a", &annotations.HttpRule{}),
		"google.api.HttpBody isn't supported": get("/v1/a",
			&annotations.HttpRule{Pattern: &annotations.HttpRule_Post{Post: "/v1/b"}, Body: "file"}),
		"isn't a field": get("/v1/a", get("/v1/{missing=files/*}")),
	} {
		_, err := generateScratch(t, scratchMethod("Fetch", ".scratch.Request", rule))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}
