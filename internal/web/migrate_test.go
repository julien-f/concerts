package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"concerts/internal/store"
)

// oldGroup makes a group with an unclaimed member called name, as before accounts, and returns the
// browser cookie that named that member: "g<id>=<secret>.<member id>".
func (ts *testServer) oldGroup(t *testing.T, name string) (secret string, m store.Member, cookie string) {
	t.Helper()
	secret = ts.newGroup(t, "g")
	m = ts.addMember(t, secret, name)
	g, err := ts.store.GroupBySecret(context.Background(), secret)
	if err != nil {
		t.Fatal(err)
	}
	return secret, m, fmt.Sprintf("g%d=%s.%d", g.ID, secret, m.ID)
}

// migrated is the account cookie a response set, "" if none.
func migrated(resp *http.Response) string {
	for _, c := range resp.Cookies() {
		if c.Name == accountCookie && c.MaxAge > 0 {
			return c.Value
		}
	}
	return ""
}

// TestMigration: a browser from before accounts, sending its old group cookies on a page load, gets an
// account holding the members they name that are still unclaimed (plan item 7).
func TestMigration(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ctx := context.Background()
	claim := func(t *testing.T, secret string, m store.Member) {
		t.Helper()
		g, _ := ts.store.GroupBySecret(ctx, secret)
		if _, err := ts.store.ClaimMember(ctx, g.ID, m.ID, store.NewAccount); err != nil {
			t.Fatal(err)
		}
	}

	type request struct {
		path, cookies string
		header        map[string]string
	}
	tests := []struct {
		name   string
		setup  func(t *testing.T) request
		groups int // groups of the new account, 0: no account
		want   []string
	}{
		{"one group", func(t *testing.T) request {
			s, _, c := ts.oldGroup(t, "Léa")
			return request{path: "/g/" + s, cookies: c}
		}, 1, []string{`aria-label="Réglages"`}},
		{"three groups, one account", func(t *testing.T) request {
			s, _, a := ts.oldGroup(t, "Léa")
			_, _, b := ts.oldGroup(t, "Léa")
			_, _, c := ts.oldGroup(t, "Lou")
			return request{path: "/g/" + s, cookies: a + "; " + b + "; " + c}
		}, 3, []string{`aria-label="Réglages"`, "Autres groupes"}},
		{"forged cookie of a claimed member: the code first", func(t *testing.T) request {
			s, m, c := ts.oldGroup(t, "Léa")
			claim(t, s, m)
			return request{path: "/g/" + s, cookies: c}
		}, 0, []string{"<h1>Rejoindre g</h1>", "Tu as déjà ouvert l'appli sur un autre appareil depuis la mise à jour : demande-lui un code."}},
		{"two unclaimed, one claimed", func(t *testing.T) request {
			s, _, a := ts.oldGroup(t, "Léa")
			_, _, b := ts.oldGroup(t, "Léa")
			cs, m, c := ts.oldGroup(t, "Léa")
			claim(t, cs, m)
			return request{path: "/g/" + s, cookies: a + "; " + b + "; " + c}
		}, 2, []string{`aria-label="Réglages"`}},
		{"the g cookie wins over the member cookie", func(t *testing.T) request {
			s, _, c := ts.oldGroup(t, "Léa")
			marc := ts.addMember(t, s, "Marc")
			return request{path: "/g/" + s, cookies: fmt.Sprintf("%s; %s=%d", c, memberCookie, marc.ID)}
		}, 1, []string{`aria-label="Réglages"`}},
		{"rotated secret", func(t *testing.T) request {
			s, _, c := ts.oldGroup(t, "Léa")
			g, _ := ts.store.GroupBySecret(ctx, s)
			if err := ts.store.RotateSecret(ctx, g.ID, NewSecret()); err != nil {
				t.Fatal(err)
			}
			return request{path: "/", cookies: c}
		}, 0, nil},
		{"malformed values", func(t *testing.T) request {
			s, m, _ := ts.oldGroup(t, "Léa")
			g, _ := ts.store.GroupBySecret(ctx, s)
			return request{path: "/g/" + s, cookies: fmt.Sprintf("g%d=%s.x%d; g%d=%s%d", g.ID, s, m.ID, g.ID+1000, s, m.ID)}
		}, 0, []string{"<h1>Rejoindre g</h1>"}},
		{"another group's id in the name", func(t *testing.T) request {
			s, m, _ := ts.oldGroup(t, "Léa")
			other := ts.newGroup(t, "other")
			o, _ := ts.store.GroupBySecret(ctx, other)
			return request{path: "/g/" + other, cookies: fmt.Sprintf("g%d=%s.%d", o.ID, s, m.ID)}
		}, 0, nil},
		{"a member of another group", func(t *testing.T) request {
			_, m, _ := ts.oldGroup(t, "Léa")
			s, _, _ := ts.oldGroup(t, "Lou")
			g, _ := ts.store.GroupBySecret(ctx, s)
			return request{path: "/g/" + s, cookies: fmt.Sprintf("g%d=%s.%d", g.ID, s, m.ID)}
		}, 0, nil},
		{"the first 10 group cookies only", func(t *testing.T) request {
			var cs []string
			var first string
			for i := range 11 {
				s, _, c := ts.oldGroup(t, "Léa")
				if i == 0 {
					first = s
				}
				cs = append(cs, c)
			}
			return request{path: "/g/" + first, cookies: strings.Join(cs, "; ")}
		}, 10, nil},
		{"site root", func(t *testing.T) request {
			_, _, c := ts.oldGroup(t, "Léa")
			return request{path: "/", cookies: c}
		}, 1, nil},
		{"notification link", func(t *testing.T) request {
			s, _, c := ts.oldGroup(t, "Léa")
			g, _ := ts.store.GroupBySecret(ctx, s)
			return request{path: fmt.Sprintf("/n/%d", g.ID), cookies: c}
		}, 1, nil},
		{"htmx fragment", func(t *testing.T) request {
			s, _, c := ts.oldGroup(t, "Léa")
			return request{path: "/g/" + s, cookies: c, header: map[string]string{"HX-Request": "true"}}
		}, 0, nil},
		{"manifest", func(t *testing.T) request {
			s, _, c := ts.oldGroup(t, "Léa")
			return request{path: "/g/" + s + "/manifest.webmanifest", cookies: c, header: map[string]string{"Sec-Fetch-Dest": "manifest"}}
		}, 0, nil},
		{"an invalid account cookie", func(t *testing.T) request {
			s, _, c := ts.oldGroup(t, "Léa")
			return request{path: "/g/" + s, cookies: c + "; " + accountCookie + "=x"}
		}, 0, []string{"<h1>Rejoindre g</h1>"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rq := tt.setup(t)
			req, _ := http.NewRequest(http.MethodGet, ts.URL+rq.path, nil)
			req.Header.Set("Cookie", rq.cookies)
			for k, v := range rq.header {
				req.Header.Set(k, v)
			}
			resp, body := ts.browser(t).do(t, req)
			if resp.StatusCode >= 500 {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			assertContains(t, body, tt.want...)
			token := migrated(resp)
			if tt.groups == 0 {
				if token != "" {
					t.Fatalf("an account was created")
				}
				return
			}
			d, err := ts.store.DeviceAccount(ctx, token)
			if err != nil {
				t.Fatalf("account cookie %q: %v", token, err)
			}
			if gs, err := ts.store.AccountGroups(ctx, d.AccountID); err != nil || len(gs) != tt.groups {
				t.Errorf("account groups = %v, %v; want %d", gs, err, tt.groups)
			}
			// The page shows no name: whose member the account holds in the group shown.
			if g, err := ts.store.GroupBySecret(ctx, strings.TrimPrefix(rq.path, "/g/")); err == nil {
				if m, err := ts.store.AccountMember(ctx, g.ID, d.AccountID); err != nil || m.Name != "Léa" {
					t.Errorf("signed in as %q, %v; want Léa", m.Name, err)
				}
			}
		})
	}
}

// TestMigrationOnce: the old cookies are rewritten to the secret alone and the member cookie expired, so
// neither a second load nor a sign-out migrates again; the same cookies replayed make no second account.
func TestMigrationOnce(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret, m, cookie := ts.oldGroup(t, "Léa")
	g := "/g/" + secret
	raw := fmt.Sprintf("%s; %s=%d", cookie, memberCookie, m.ID)

	req, _ := http.NewRequest(http.MethodGet, ts.URL+g, nil)
	req.Header.Set("Cookie", raw)
	resp, _ := ts.browser(t).do(t, req)
	if migrated(resp) == "" {
		t.Fatal("no account")
	}
	var set []string
	for _, c := range resp.Cookies() {
		if c.Name != accountCookie {
			set = append(set, fmt.Sprintf("%s=%s %s %d", c.Name, c.Value, c.Path, c.MaxAge))
		}
	}
	for _, want := range []string{fmt.Sprintf("g1=%s. / %d", secret, 400*24*3600), "member= " + g + " -1"} {
		if !strings.Contains(strings.Join(set, ","), want) {
			t.Errorf("cookies set %v, want %q", set, want)
		}
	}

	// The same cookies again (a second tab, a copied profile): no second account, the code first.
	resp, body := ts.browser(t).do(t, req)
	if migrated(resp) != "" {
		t.Error("second migration: an account")
	}
	assertContains(t, body, "demande-lui un code")

	// A browser that migrated, then signed out: its cookies name no one any more, even once its member is
	// free again.
	secret, _, cookie = ts.oldGroup(t, "Lou")
	g = "/g/" + secret
	lea := ts.browser(t)
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	name, value, _ := strings.Cut(cookie, "=")
	lea.client.Jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value, Path: "/"}}) //nolint:gosec // G124: the test server is plain http
	if resp, _ := lea.get(t, g); migrated(resp) == "" {
		t.Fatal("no account")
	}
	lea.postRedirect(t, g+"/device/sign-out", nil)
	if err := ts.store.ReleaseMember(context.Background(), 2, "Lou"); err != nil {
		t.Fatal(err)
	}
	if resp, body := lea.get(t, g); migrated(resp) != "" || !strings.Contains(body, ">Lou</button>") {
		t.Errorf("after sign-out: migrated again, or Lou not free")
	}
}
