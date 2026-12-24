package admin_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	betterauth "github.com/Zytera/better-auth-sdk-go"
	"github.com/Zytera/better-auth-sdk-go/plugins/admin"
)

func TestCreateUser(t *testing.T) {
	var gotMethod, gotPath string
	var body map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &body)
		w.Write([]byte(`{"user":{"id":"u1","email":"user@example.com","role":"user"}}`))
	}))
	defer srv.Close()

	c := betterauth.NewClient(
		&betterauth.Config{BaseURL: srv.URL},
		&betterauth.SessionToken{},
	)
	p := admin.New(c)

	user, err := p.CreateUser(context.Background(), admin.CreateUserInput{
		Email:    "user@example.com",
		Password: "s3cret!",
		Name:     "New User",
		Role:     "user",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if gotMethod != "POST" || gotPath != "/api/auth/admin/create-user" {
		t.Fatalf("bad route: %s %s", gotMethod, gotPath)
	}
	if body["email"] != "user@example.com" || body["password"] != "s3cret!" {
		t.Fatalf("bad body: %v", body)
	}
	if user.ID != "u1" {
		t.Fatalf("bad decode: %+v", user)
	}
}

func TestCreateUserValidation(t *testing.T) {
	c := betterauth.NewClient(
		&betterauth.Config{BaseURL: "http://localhost"},
		&betterauth.SessionToken{},
	)
	p := admin.New(c)

	_, err := p.CreateUser(context.Background(), admin.CreateUserInput{Password: "pass"})
	if err == nil {
		t.Fatal("expected error for missing email")
	}
	if !betterauth.IsValidationError(err) {
		t.Fatalf("expected validation error, got %T", err)
	}

	_, err = p.CreateUser(context.Background(), admin.CreateUserInput{Email: "a@b.com"})
	if err == nil {
		t.Fatal("expected error for missing password")
	}
	if !betterauth.IsValidationError(err) {
		t.Fatalf("expected validation error, got %T", err)
	}
}

func TestSetRoleValidation(t *testing.T) {
	c := betterauth.NewClient(
		&betterauth.Config{BaseURL: "http://localhost"},
		&betterauth.SessionToken{},
	)
	p := admin.New(c)

	if err := p.SetRole(context.Background(), "", "admin"); err == nil {
		t.Fatal("expected error for empty userID")
	}
	if err := p.SetRole(context.Background(), "u1", ""); err == nil {
		t.Fatal("expected error for empty role")
	}
}

// testdata/admin_list_users.json is a verbatim response of Zytera/auth v0.12.0
// (better-auth 1.7.30) running locally on made-up data, for limit=2&offset=1.
func TestListUsers(t *testing.T) {
	captured, err := os.ReadFile("testdata/admin_list_users.json")
	if err != nil {
		t.Fatal(err)
	}
	var gotQuery string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/admin/list-users", func(w http.ResponseWriter, r *http.Request) {
		// The real route only exists as GET.
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotQuery = r.URL.RawQuery
		w.Write(captured)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := betterauth.NewClient(
		&betterauth.Config{BaseURL: srv.URL},
		&betterauth.SessionToken{},
	)
	p := admin.New(c)

	res, err := p.ListUsers(context.Background(), admin.ListUsersQuery{
		Limit:       2,
		Offset:      1,
		SearchValue: "example.com",
		SearchField: "email",
	})
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if gotQuery != "limit=2&offset=1&searchField=email&searchValue=example.com" {
		t.Fatalf("bad query: %s", gotQuery)
	}
	if len(res.Users) != 2 || res.Users[0].ID != "user-admin" || res.Users[0].Role != "admin" {
		t.Fatalf("bad users: %+v", res.Users)
	}
	if res.Total != 6 || res.Limit != 2 || res.Offset != 1 {
		t.Fatalf("bad counters: %+v", res)
	}
}

func TestListUsers_UnknownShapeIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()

	p := admin.New(betterauth.NewClient(&betterauth.Config{BaseURL: srv.URL}, nil))
	if res, err := p.ListUsers(context.Background(), admin.ListUsersQuery{}); !betterauth.IsInternalError(err) {
		t.Fatalf("want an internal error, got %+v %v", res, err)
	}
}

func listUsersServer(t *testing.T, body string) (*admin.Plugin, *string) {
	t.Helper()
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return admin.New(betterauth.NewClient(&betterauth.Config{BaseURL: srv.URL}, nil)), &query
}

// Real answer of Better Auth 1.7.30 when its database query fails: 200, no users.
func TestListUsers_ServerQueryFailed(t *testing.T) {
	for _, q := range []admin.ListUsersQuery{{}, {Limit: 10}, {Limit: 10, Offset: 5}} {
		p, _ := listUsersServer(t, `{"users":[],"total":0}`)
		if res, err := p.ListUsers(context.Background(), q); !betterauth.IsInternalError(err) {
			t.Errorf("%+v: want an internal error, got %+v %v", q, res, err)
		}
	}
}

// Real answers of the same server when the query works and nothing matches.
func TestListUsers_Empty(t *testing.T) {
	for body, total := range map[string]int{
		`{"users":[],"total":0,"limit":100}`:             0, // no match
		`{"users":[],"total":1,"limit":100,"offset":50}`: 1, // past the end
	} {
		p, query := listUsersServer(t, body)
		res, err := p.ListUsers(context.Background(), admin.ListUsersQuery{})
		if err != nil || len(res.Users) != 0 || res.Total != total {
			t.Errorf("%s: want an empty list, got %+v %v", body, res, err)
		}
		if *query != "limit=100" {
			t.Errorf("want an explicit default limit, got %q", *query)
		}
	}
}
