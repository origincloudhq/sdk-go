package iamv1beta1_test

import (
	"context"
	"errors"
	"testing"

	"go.origincloud.eu/sdk/core"
	iamv1beta1 "go.origincloud.eu/sdk/iam/v1beta1"
)

func TestARoleIsReadAtThePathItsNameMatches(t *testing.T) {
	rec := &recorder{body: `{}`}
	roles := iamv1beta1.NewRoleClient(newClient(t, rec))
	for i, c := range []struct{ name, path string }{
		{"roles/viewer", "/v1beta1/roles/viewer"},
		{"organizations/o1/roles/r1", "/v1beta1/organizations/o1/roles/r1"},
		{"projects/p1/roles/r1", "/v1beta1/projects/p1/roles/r1"},
		{"//iam.origincloudapis.eu/projects/p1/roles/r1", "/v1beta1/projects/p1/roles/r1"},
	} {
		if _, err := roles.GetRole(context.Background(), &iamv1beta1.GetRoleRequest{Name: c.name}); err != nil {
			t.Fatal(err)
		}
		if got := rec.calls[i]; got.method != "GET" || got.url.Path != c.path || got.url.RawQuery != "" {
			t.Errorf("%s: %s %s", c.name, got.method, got.url)
		}
	}
}

func TestRolesAreListedWithAndWithoutAParent(t *testing.T) {
	rec := &recorder{body: `{}`}
	roles := iamv1beta1.NewRoleClient(newClient(t, rec))
	for i, c := range []struct{ parent, path string }{
		{"", "/v1beta1/roles"},
		{"organizations/o1", "/v1beta1/organizations/o1/roles"},
		{"projects/p1", "/v1beta1/projects/p1/roles"},
	} {
		if _, err := roles.ListRoles(context.Background(), &iamv1beta1.ListRolesRequest{Parent: c.parent, PageSize: 5}); err != nil {
			t.Fatal(err)
		}
		if got := rec.calls[i]; got.url.Path != c.path || got.url.RawQuery != "pageSize=5" {
			t.Errorf("%q: %s", c.parent, got.url)
		}
	}
}

func TestARoleIsUpdatedAtThePathItsNameMatches(t *testing.T) {
	rec := &recorder{body: `{}`}
	roles := iamv1beta1.NewRoleClient(newClient(t, rec))
	req := &iamv1beta1.UpdateRoleRequest{
		Role:      &iamv1beta1.Role{Name: "//iam.origincloudapis.eu/organizations/o1/roles/r1"},
		RequestId: "given",
	}
	if _, err := roles.UpdateRole(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := rec.calls[0]; got.method != "PATCH" || got.url.Path != "/v1beta1/organizations/o1/roles/r1" ||
		got.url.RawQuery != "requestId=given" || !sameJSON(got.body, `{"name":"organizations/o1/roles/r1"}`) {
		t.Errorf("update: %s %s %s", got.method, got.url, got.body)
	}
	if req.GetRole().GetName() != "//iam.origincloudapis.eu/organizations/o1/roles/r1" {
		t.Errorf("the caller's request was changed: %v", req)
	}
}

func TestARoleRequestNoBindingMatchesIsNotSent(t *testing.T) {
	rec := &recorder{body: `{}`}
	roles := iamv1beta1.NewRoleClient(newClient(t, rec))
	ctx := context.Background()
	_, get := roles.GetRole(ctx, &iamv1beta1.GetRoleRequest{Name: "folders/f/roles/r"})
	_, empty := roles.GetRole(ctx, &iamv1beta1.GetRoleRequest{})
	_, list := roles.ListRoles(ctx, &iamv1beta1.ListRolesRequest{Parent: "folders/f"})
	_, update := roles.UpdateRole(ctx, &iamv1beta1.UpdateRoleRequest{})
	for _, c := range []struct {
		err            error
		field, message string
	}{
		{get, "name", `name must have one of the forms roles/*, organizations/*/roles/*, projects/*/roles/*, got "folders/f/roles/r"`},
		{empty, "name", `name must have one of the forms roles/*, organizations/*/roles/*, projects/*/roles/*, got ""`},
		{list, "parent", `parent must be empty or have one of the forms organizations/*, projects/*, got "folders/f"`},
		{update, "role.name", `role.name must have one of the forms organizations/*/roles/*, projects/*/roles/*, roles/*, got ""`},
	} {
		var e *core.Error
		if !errors.As(c.err, &e) {
			t.Fatalf("err = %v, want a *core.Error", c.err)
		}
		if e.Status != "INVALID_ARGUMENT" || e.Reason != "BAD_REQUEST" || e.Message != c.message ||
			len(e.FieldViolations) != 1 || e.FieldViolations[0].Field != c.field {
			t.Errorf("error = %+v", e)
		}
	}
	if len(rec.calls) != 0 {
		t.Errorf("sent %d calls, want none", len(rec.calls))
	}
}
