package tenancy_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	betterauth "github.com/Zytera/better-auth-sdk-go"
	"github.com/Zytera/better-auth-sdk-go/plugins/tenancy"
)

// The files in testdata are verbatim responses of Zytera/auth v0.12.0
// (better-auth 1.7.30, better-auth-tenancy 4.1.0) running locally on made-up data.

func serve(t *testing.T, body string) *tenancy.Plugin {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return tenancy.New(betterauth.NewClient(&betterauth.Config{BaseURL: srv.URL}, nil))
}

func captured(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// page is what every list method boils down to: the ids it read and its counters.
type page struct {
	ids                  []string
	total, limit, offset int
}

func pageOf[T any](l *tenancy.List[T], err error, id func(T) string) (page, error) {
	if err != nil {
		return page{}, err
	}
	p := page{total: l.Total, limit: l.Limit, offset: l.Offset}
	for _, it := range l.Items {
		p.ids = append(p.ids, id(it))
	}
	return p, nil
}

func sliceOf[T any](items []T, err error, id func(T) string) (page, error) {
	return pageOf(&tenancy.List[T]{Items: items, Total: len(items)}, err, id)
}

// listCalls has every list method of the plugin.
var listCalls = []struct {
	capture string
	key     string // the envelope's array
	call    func(context.Context, *tenancy.Plugin) (page, error)
	count   int
	firstID string
	total   int
	limit   int
	offset  int
}{
	// Asked for limit=1&offset=1: the server ignored both and sent all three.
	{"member_user_memberships", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Member.GetUserMemberships(ctx, "user-anest", "", 1, 1)
		return pageOf(l, err, func(m tenancy.Member) string { return m.ID + "/" + m.UserID + "/" + m.ContextType })
	}, 3, "3PoWwAKEtgKl3VnoaR1bD2NY6DwVLDqr/user-anest/organization", 3, 0, 0},
	{"invitation_by_identifier", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Invitation.GetByIdentifier(ctx, "invitada@example.com", "")
		return pageOf(l, err, func(i tenancy.Invitation) string { return i.ID + "/" + *i.Identifier })
	}, 1, "AYdHPsGYamcftzrf0krrgnXO3Om1KPbi/invitada@example.com", 1, 0, 0},
	{"permission_grants", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Permission.ListGrants(ctx, "user-anest", 1, 0)
		return sliceOf(l, err, func(g tenancy.PermissionGrant) string { return g.UserID })
	}, 14, "user-anest", 14, 0, 0},
	{"permission_denies", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Permission.ListDenies(ctx, "user-anest", 1, 0)
		return sliceOf(l, err, func(d tenancy.PermissionDeny) string { return d.StatementID })
	}, 1, "team.edit", 1, 0, 0},
	{"permission_contexts", "contexts", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Permission.Contexts(ctx, tenancy.ContextsQuery{})
		return sliceOf(l, err, func(c tenancy.AccessibleContext) string { return c.Name })
	}, 4, "Hospital Ficticio", 4, 0, 0},
	// Asked for limit=1: with permission filtering on, the server does not paginate.
	{"organization_list", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Organization.List(ctx, tenancy.ListQuery{Limit: 1, Offset: 1})
		return pageOf(l, err, func(o tenancy.Organization) string { return o.Name })
	}, 2, "Hospital Ficticio", 2, 0, 0},
	{"team_list", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Team.List(ctx, tenancy.ContextOrganization, "o", tenancy.ListQuery{Limit: 1})
		return pageOf(l, err, func(tm tenancy.Team) string { return tm.Name })
	}, 2, "Cirugía", 2, 0, 0},
	{"member_list", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Member.List(ctx, tenancy.ContextTeam, "t", tenancy.ListQuery{Limit: 1})
		return pageOf(l, err, func(m tenancy.Member) string { return m.User.ID })
	}, 2, "user-jefa", 2, 0, 0},
	// These three do paginate.
	{"statement_list", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Statement.List(ctx, "", tenancy.ListQuery{Limit: 2, Offset: 1})
		return pageOf(l, err, func(s tenancy.Statement) string { return s.Category })
	}, 2, "organization", 110, 2, 1},
	{"role_list", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Role.List(ctx, tenancy.ContextTeam, "t", false, tenancy.ListQuery{Limit: 1})
		return pageOf(l, err, func(r tenancy.Role) string { return r.Name })
	}, 1, "Head of Service", 6, 1, 0},
	{"invitation_list", "items", func(ctx context.Context, p *tenancy.Plugin) (page, error) {
		l, err := p.Invitation.List(ctx, tenancy.ContextTeam, "t", "", tenancy.ListQuery{Limit: 10})
		return pageOf(l, err, func(i tenancy.Invitation) string { return i.Status })
	}, 1, "pending", 1, 10, 0},
}

func TestLists_CapturedResponses(t *testing.T) {
	for _, tc := range listCalls {
		t.Run(tc.capture, func(t *testing.T) {
			got, err := tc.call(context.Background(), serve(t, captured(t, tc.capture)))
			if err != nil {
				t.Fatal(err)
			}
			if len(got.ids) != tc.count || got.ids[0] != tc.firstID {
				t.Errorf("items: want %d starting with %q, got %q", tc.count, tc.firstID, got.ids)
			}
			if got.total != tc.total || got.limit != tc.limit || got.offset != tc.offset {
				t.Errorf("want total=%d limit=%d offset=%d, got %+v", tc.total, tc.limit, tc.offset, got)
			}
		})
	}
}

// A real "nothing here" is an empty list, not an error.
func TestGetUserMemberships_None(t *testing.T) {
	l, err := serve(t, captured(t, "member_user_memberships_empty")).
		Member.GetUserMemberships(context.Background(), "nobody", "", 0, 0)
	if err != nil || l.Items == nil || len(l.Items) != 0 || l.Total != 0 {
		t.Fatalf("want an empty list, got %+v %v", l, err)
	}
}

// The endpoints that answer with an array today may move to the envelope.
func TestGetUserMemberships_Envelope(t *testing.T) {
	body := `{"items":` + captured(t, "member_user_memberships") + `,"total":7,"limit":3,"offset":2}`
	l, err := serve(t, body).Member.GetUserMemberships(context.Background(), "user-anest", "", 3, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 3 || l.Total != 7 || l.Limit != 3 || l.Offset != 2 {
		t.Fatalf("bad decode: %+v", l)
	}
}

func TestLists_UnknownShapeIsAnError(t *testing.T) {
	for _, tc := range listCalls {
		for _, body := range []string{``, `null`, `{}`, `{"` + tc.key + `":null}`, `{"data":[]}`, `"x"`} {
			got, err := tc.call(context.Background(), serve(t, body))
			if !betterauth.IsInternalError(err) {
				t.Errorf("%s with body %q: want an internal error, got %+v %v", tc.capture, body, got, err)
			}
		}
	}
}

// The query carries emails and user ids, and errors end up in logs.
func TestListError_OmitsQuery(t *testing.T) {
	_, err := serve(t, `{}`).Invitation.GetByIdentifier(context.Background(), "invitada@example.com", "")
	if err == nil || strings.Contains(err.Error(), "invitada") || !strings.Contains(err.Error(), "/invitation/by-identifier") {
		t.Fatalf("want the route without its query, got %v", err)
	}
}
