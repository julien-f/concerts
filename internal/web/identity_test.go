package web

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

func TestJoin(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	b := ts.browser(t)
	b.join(t, secret, "Marc") // member 1, claimed
	long := strings.Repeat("é", 30)
	ts.browser(t).join(t, secret, long)     // 2, claimed
	free := ts.addMember(t, secret, "Free") // 3
	ts.addMember(t, secret, "Libre")        // 4
	code := "Ce nom est pris\u202f: si c'est toi, utilise un code depuis ton autre appareil."

	tests := []struct {
		name     string
		form     url.Values
		status   int
		contains []string
	}{
		{"new name, extra spaces collapsed", url.Values{"name": {"  Léa \u00a0 B. "}}, http.StatusSeeOther, nil},
		{"unclaimed member", url.Values{"member_id": {fmt.Sprint(free.ID)}}, http.StatusSeeOther, nil},
		{"unknown member", url.Values{"member_id": {"99"}}, http.StatusSeeOther, nil},
		// A tapped name claims nothing yet: a wrong tap would lock someone else's name.
		{"unclaimed name tapped asks again", url.Values{"pick": {"4"}, "next": {"/mine"}}, http.StatusOK,
			[]string{"Tu es bien Libre ?", `name="member_id" value="4">Oui, je suis Libre</button>`,
				`name="next" value="/mine"`, `href="/g/` + secret + `?next=%2fmine">Non, revenir à la liste</a>`}},
		{"unknown member tapped", url.Values{"pick": {"99"}}, http.StatusSeeOther, nil},
		{"claimed name tapped", url.Values{"pick": {"1"}}, http.StatusUnprocessableEntity, []string{code, `value="Marc "`}},
		{"claimed member confirmed", url.Values{"member_id": {"1"}}, http.StatusUnprocessableEntity,
			[]string{"<title>Erreur – ", code, `value="Marc "`, `aria-invalid="true"`}},
		{"claimed name typed: a code and an initial", url.Values{"name": {"marc"}}, http.StatusUnprocessableEntity,
			[]string{"<title>Erreur – ", code, "ajoute une initiale (ex. «\u202fMarc D.\u202f»)", `value="Marc "`, `aria-invalid="true"`, "autofocus"}},
		{"unclaimed name typed offers C'est moi", url.Values{"name": {"libre"}}, http.StatusUnprocessableEntity,
			[]string{"Libre est déjà dans la liste", `form="pick" name="member_id" value="4"`, `value="Libre "`}},
		{"duplicate at the length limit gets no space", url.Values{"name": {long}}, http.StatusUnprocessableEntity,
			[]string{`value="` + long + `"`}},
		{"empty", url.Values{"name": {"   "}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"punctuation first", url.Values{"name": {"-Marc"}}, http.StatusUnprocessableEntity, []string{"commençant par une lettre ou un chiffre"}},
		{"a number that is not a digit first", url.Values{"name": {"½Marc"}}, http.StatusUnprocessableEntity, []string{"commençant par une lettre ou un chiffre"}},
		{"too long", url.Values{"name": {strings.Repeat("é", 31)}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"zero-width character", url.Values{"name": {"Ma\u200brc"}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"bidi override", url.Values{"name": {"\u202eMarc"}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"invalid UTF-8", url.Values{"name": {"Ma\xffrc"}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"variation selector", url.Values{"name": {"Anna\ufe0f"}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"Hangul filler", url.Values{"name": {"\u3164"}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"braille blank", url.Values{"name": {"\u2800"}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
		{"leading combining mark", url.Values{"name": {"\u0301Anna"}}, http.StatusUnprocessableEntity, []string{"de 1 à 30 caractères"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := ts.browser(t)
			resp, body := b.post(t, "/g/"+secret+"/join", tt.form)
			if resp.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d; body:\n%s", resp.StatusCode, tt.status, body)
			}
			assertContains(t, body, tt.contains...)
			// Only a join that took a member signs the browser in.
			if signedIn := b.token(t) != ""; signedIn != (tt.status == http.StatusSeeOther && !strings.HasPrefix(tt.name, "unknown member")) {
				t.Errorf("signed in = %v", signedIn)
			}
		})
	}
}

// TestJoinClaims: a join takes the member for the browser's account; a claimed member is locked.
func TestJoinClaims(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ctx := context.Background()
	secret := ts.newGroup(t, "g")
	other := ts.newGroup(t, "other")
	g := "/g/" + secret
	free := ts.addMember(t, secret, "Léa")

	// Tapping an unclaimed name: a new account, this browser its device, the name gone from the list.
	lea := ts.browser(t)
	_, body := lea.postRedirect(t, g+"/join", url.Values{"member_id": {fmt.Sprint(free.ID)}})
	assertContains(t, body, `aria-label="Réglages"`)
	d, err := ts.store.DeviceAccount(ctx, lea.token(t))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ts.store.Member(ctx, 1, free.ID)
	if err != nil || m.AccountID != d.AccountID {
		t.Fatalf("Léa = %+v, %v; want claimed by account %d", m, err, d.AccountID)
	}
	_, body = ts.browser(t).get(t, g)
	assertLacks(t, body, `class="names"`, "Ton nom est dans la liste", "Pas dans la liste")

	// The same browser joining another group: the same account, no second device.
	lea.join(t, other, "Léa")
	if gs, err := ts.store.AccountGroups(ctx, d.AccountID); err != nil || len(gs) != 2 {
		t.Errorf("AccountGroups = %v, %v; want both groups", gs, err)
	}

	// A replayed join (back button, double tap) changes nothing and goes back to the group.
	resp, _ := lea.post(t, g+"/join", url.Values{"name": {"Autre"}, "next": {"/news"}})
	if loc := location(t, resp); loc != g+"/news" {
		t.Errorf("replayed join: Location = %q", loc)
	}
	if ms, _ := ts.store.Members(ctx, 1); len(ms) != 1 {
		t.Errorf("replayed join: members %+v", ms)
	}

	// The picker's former form field still joins (ADR 0016).
	resp, _ = ts.browser(t).post(t, g+"/me", url.Values{"name": {"Sam"}})
	if loc := location(t, resp); loc != g+"?account=new" {
		t.Errorf("POST /me: Location = %q", loc)
	}

	// The invitation lists unclaimed names only, with the heading.
	ts.addMember(t, secret, "Zoé")
	_, body = ts.browser(t).get(t, g)
	assertContains(t, body, "<h1>Rejoindre g</h1>", "Ton nom est dans la liste\u202f? Touche-le", "Pas dans la liste\u202f?",
		`aria-hidden="true">Z</span>Zoé</button>`, "Tu utilises déjà l'appli sur un autre téléphone ou ordinateur\u202f?")
	assertLacks(t, body, ">Léa</button>", ">Sam</button>")
}

// TestJoinReplay: a join whose response was lost (a double tap on a slow network cancels the first)
// signs the replaying browser in to the account it made, with the same render's join value, for 10 minutes.
func TestJoinReplay(t *testing.T) {
	t.Parallel()
	joinValue := regexp.MustCompile(`name="join" value="([A-Z2-7]{26})"`)
	taken := "Ce nom est pris : si c'est toi"
	tests := []struct {
		name    string
		free    bool // tap an unclaimed name rather than type a new one
		later   time.Duration
		other   bool // replay with another render's value
		replays bool
	}{
		{"new name", false, 0, false, true},
		{"free name", true, 0, false, true},
		{"new name after 10 minutes", false, 10*time.Minute + time.Second, false, false},
		{"free name after 10 minutes", true, 10*time.Minute + time.Second, false, false},
		{"another value", false, 0, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(t)
			ctx := context.Background()
			g := "/g/" + ts.newGroup(t, "g")
			form := url.Values{"name": {"Léa"}}
			if tt.free {
				form = url.Values{"member_id": {fmt.Sprint(ts.addMember(t, g[3:], "Léa").ID)}}
			}
			fields := 1 // the names form, then the name form
			if tt.free {
				fields = 2
			}
			value := func() string {
				_, body := ts.browser(t).get(t, g)
				m := joinValue.FindAllStringSubmatch(body, -1)
				if len(m) != fields {
					t.Fatalf("join fields: %v; want one per join form", m)
				}
				return m[0][1]
			}
			form.Set("join", value())
			first := ts.browser(t)
			first.postRedirect(t, g+"/join", form)
			want, err := ts.store.DeviceAccount(ctx, first.token(t))
			if err != nil {
				t.Fatal(err)
			}

			ts.clock.Advance(tt.later)
			if tt.other {
				form.Set("join", value())
			}
			replay := ts.browser(t) // the first response, with its cookie, never arrived
			resp, body := replay.post(t, g+"/join", form)
			if !tt.replays {
				if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, taken) || replay.token(t) != "" {
					t.Fatalf("status = %d, token %q; want 422 « Ce nom est pris »; body:\n%s", resp.StatusCode, replay.token(t), body)
				}
				return
			}
			if resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303; body:\n%s", resp.StatusCode, body)
			}
			got, err := ts.store.DeviceAccount(ctx, replay.token(t))
			if err != nil || got.AccountID != want.AccountID || got.ID == want.ID {
				t.Errorf("replay signed in to %+v, %v; want a new device of account %d", got, err, want.AccountID)
			}
			ms, err := ts.store.Members(ctx, 1)
			if err != nil || len(ms) != 1 || ms[0].AccountID != want.AccountID {
				t.Errorf("members = %+v, %v; want Léa alone, claimed once", ms, err)
			}
		})
	}
}

// Each name of the invitation follows its member's disc, hidden, so the button's name is the first name alone.
func TestInvitationDiscs(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	ts.addMember(t, secret, "Marc")
	ts.addMember(t, secret, "Martin")
	_, body := ts.browser(t).get(t, "/g/"+secret)
	assertContains(t, body,
		`<button class="button secondary block" name="pick" value="1"><span class="disc tone-0" aria-hidden="true">MC</span>Marc</button>`,
		`<button class="button secondary block" name="pick" value="2"><span class="disc tone-1" aria-hidden="true">MT</span>Martin</button>`)
}

// TestSeenOn: a member's visit records the Paris date, which list-members shows.
func TestSeenOn(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01 20:00 UTC, 22:00 in Paris
	b, secret := ts.member(t, "Marc")
	seen := func() string {
		t.Helper()
		m, err := ts.store.Member(context.Background(), 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		return m.SeenOn
	}
	if got := seen(); got != "2026-06-01" {
		t.Errorf("after joining: SeenOn = %q, want 2026-06-01", got)
	}
	ts.clock.Advance(3 * time.Hour) // 01:00 in Paris, still June 1 in UTC
	b.get(t, "/g/"+secret)
	if got := seen(); got != "2026-06-02" {
		t.Errorf("next Paris day: SeenOn = %q, want 2026-06-02", got)
	}
}

// TestJoinWithoutJS walks the invitation as a browser without JS: 303, then full pages.
func TestJoinWithoutJS(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")

	lea := ts.browser(t)
	body := lea.join(t, secret, "Léa")
	assertContains(t, body, "<!doctype html>", `aria-label="Réglages"`, "Aucune sortie")
	_, body = lea.get(t, "/g/"+secret+"/settings")
	assertContains(t, body, "tu es Léa")

	// Another phone: Léa is claimed, so neither listed nor taken by a tap.
	b := ts.browser(t)
	_, invitation := b.get(t, "/g/"+secret)
	assertLacks(t, invitation, ">Léa</button>")
	if resp, body := b.post(t, "/g/"+secret+"/join", url.Values{"member_id": {"1"}}); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("tapping a claimed member: status = %d; body:\n%s", resp.StatusCode, body)
	}

	// Signing out shows the invitation again.
	_, body = lea.postRedirect(t, "/g/"+secret+"/device/sign-out", nil)
	assertContains(t, body, "<h1>Rejoindre g</h1>")
}

// TestIdentityCookie: the account cookie names the member of its account in the group, nothing else does.
func TestIdentityCookie(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ctx := context.Background()
	secret := ts.newGroup(t, "g")
	other := ts.newGroup(t, "other")
	intrus := ts.browser(t)
	intrus.join(t, other, "Intrus")
	lea := ts.browser(t)
	lea.join(t, secret, "Léa")
	gone := ts.browser(t)
	gone.join(t, secret, "Gone")
	d, err := ts.store.DeviceAccount(ctx, gone.token(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.store.DeleteDevice(ctx, d.ID); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, cookie string
		identified   bool
	}{
		{"own account", lea.token(t), true},
		{"no cookie", "", false},
		{"account of another group", intrus.token(t), false},
		{"deleted device", gone.token(t), false},
		{"garbage", "x", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req, _ := http.NewRequest(http.MethodGet, ts.URL+"/g/"+secret, nil)
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: accountCookie, Value: tt.cookie}) //nolint:gosec // G124: request cookie, attributes unused
			}
			resp, body := ts.browser(t).do(t, req)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			// The header's gear only with an identity; the invitation shows otherwise.
			if got := strings.Contains(body, `aria-label="Réglages"`); got != tt.identified {
				t.Fatalf("identified = %v, want %v", got, tt.identified)
			}
			if invitation := strings.Contains(body, "<h1>Rejoindre g</h1>"); invitation == tt.identified {
				t.Fatalf("invitation shown = %v, want %v", invitation, !tt.identified)
			}
			if cc := resp.Header.Get("Cache-Control"); cc != "private, no-cache" {
				t.Errorf("Cache-Control = %q", cc)
			}
		})
	}

	resp, _ := ts.browser(t).post(t, "/g/"+secret+"/join", url.Values{"name": {"Sam"}})
	cs := resp.Cookies()
	if len(cs) != 1 || cs[0].Name != accountCookie {
		t.Fatalf("cookies = %+v, want the account cookie", cs)
	}
	if c := cs[0]; c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure || c.MaxAge != 400*24*3600 || len(c.Value) != 32 {
		t.Fatalf("cookie = %+v", c)
	}
}

// TestAccountCookieRefresh: a GET renews the account cookie once a Paris day, not on every request.
func TestAccountCookieRefresh(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 22:00 in Paris
	lea, secret := ts.member(t, "Léa")
	refreshed := func() bool {
		t.Helper()
		resp, _ := lea.get(t, "/g/"+secret)
		for _, c := range resp.Cookies() {
			if c.Name == accountCookie {
				if c.Value != lea.token(t) || c.MaxAge != 400*24*3600 {
					t.Errorf("refreshed cookie = %+v", c)
				}
				return true
			}
		}
		return false
	}
	// The page the join led to refreshed it.
	if refreshed() {
		t.Errorf("another visit the same day: refreshed again")
	}
	ts.clock.Advance(3 * time.Hour) // the next day in Paris
	if !refreshed() {
		t.Errorf("next day: not refreshed")
	}
	if refreshed() {
		t.Errorf("next day, second visit: refreshed again")
	}
}

func TestBaseURL(t *testing.T) {
	t.Parallel()
	ts := newTestServerWith(t, Config{BaseURL: "HTTPS://concerts.example"})
	resp, _ := ts.browser(t).post(t, "/g/"+ts.newGroup(t, "g")+"/join", url.Values{"name": {"Léa"}})
	if c := resp.Cookies(); len(c) != 1 || !c[0].Secure {
		t.Fatalf("cookies %+v: want a Secure cookie for an https base URL in any case", c)
	}

	// Links append /g/<secret> to it, and the proxy sends the whole host to the app.
	for _, bad := range []string{"", "concerts.example", "ftp://concerts.example", "https://", "https://h/sub",
		"https://h/?x", "https://h#x", "https://h#", "https://h:", "https://:443", "https://h:0", "https://h:99999", "https://u@h"} {
		if _, err := New(ts.store, slog.New(slog.DiscardHandler), Config{BaseURL: bad, Now: ts.clock.Now}); err == nil {
			t.Errorf("New(%q): want an error", bad)
		}
	}
}

// TestDeletedMemberCookie checks a deleted member's id is never reused by a newcomer.
func TestDeletedMemberCookie(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	troll := ts.browser(t)
	troll.join(t, secret, "Troll")
	g, _ := ts.store.GroupBySecret(context.Background(), secret)
	if err := ts.store.DeleteMember(context.Background(), g.ID, "Troll"); err != nil {
		t.Fatal(err)
	}
	ts.browser(t).join(t, secret, "Léa")
	if _, body := troll.get(t, "/g/"+secret); !strings.Contains(body, "<h1>Rejoindre g</h1>") {
		t.Fatalf("the deleted member's cookie names someone:\n%s", body)
	}
}

func TestGroupPostsRejected(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	for _, path := range []string{"/join", "/me", "/logout", "/join/code", "/device/code", "/device/sign-out"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			b := ts.browser(t)
			form := url.Values{"name": {"Léa"}}
			req := b.postRequest(t, "/g/"+secret+path, form)
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			if resp, _ := b.do(t, req); resp.StatusCode != http.StatusForbidden {
				t.Errorf("cross-site POST: status = %d, want 403", resp.StatusCode)
			}
			if resp, _ := b.post(t, "/g/"+NewSecret()+path, form); resp.StatusCode != http.StatusNotFound {
				t.Errorf("unknown secret: status = %d, want 404", resp.StatusCode)
			}
		})
	}
	if resp, _ := ts.browser(t).post(t, "/g/"+secret+"/join", url.Values{"name": {strings.Repeat("x", maxFormBytes)}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("oversized body: status = %d, want 400", resp.StatusCode)
	}
}

func TestMemberLimitMessage(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	g, _ := ts.store.GroupBySecret(context.Background(), secret)
	for i := range store.MaxMembers {
		if _, err := ts.store.CreateMember(context.Background(), g.ID, fmt.Sprint("m", i), 0); err != nil {
			t.Fatal(err)
		}
	}
	resp, body := ts.browser(t).post(t, "/g/"+secret+"/join", url.Values{"name": {"Léa"}})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "complet") {
		t.Fatalf("status = %d, body:\n%s", resp.StatusCode, body)
	}
}

func TestOtherGroupsByName(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	here := ts.newGroup(t, "Ici")
	zoo := ts.newGroup(t, "Zoo")
	bar := ts.newGroup(t, "Bar")
	alpha := ts.newGroup(t, "alpha")
	lea := ts.browser(t)
	for _, g := range []string{here, zoo, bar, alpha} {
		lea.join(t, g, "Léa")
	}
	_, body := lea.get(t, "/g/"+here)
	i, j, k := strings.Index(body, ">alpha<"), strings.Index(body, ">Bar<"), strings.Index(body, ">Zoo<")
	if i < 0 || i > j || j > k {
		t.Errorf("want alpha, Bar, Zoo in order, got indexes %d, %d, %d", i, j, k)
	}
}

func TestOtherGroups(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ctx := context.Background()
	a := ts.newGroup(t, "Les copains")
	b := ts.newGroup(t, "Les collègues")
	c := ts.newGroup(t, "Escalade")
	link := func(secret, name string) string { return `<a href="/g/` + secret + `">` + name + `</a>` }
	id := func(secret string) int64 {
		g, err := ts.store.GroupBySecret(ctx, secret)
		if err != nil {
			t.Fatal(err)
		}
		return g.ID
	}

	// Léa joined B, only saw C's invitation, then joined A: A lists B alone, B lists A.
	lea := ts.browser(t)
	lea.join(t, b, "Léa")
	lea.get(t, "/g/"+c)
	body := lea.join(t, a, "Léa")
	assertContains(t, body, "Autres groupes", link(b, "Les collègues"))
	assertLacks(t, body, link(a, "Les copains"), "Escalade")
	_, body = lea.get(t, "/g/"+b)
	assertContains(t, body, link(a, "Les copains"))
	assertLacks(t, body, link(b, "Les collègues"), "Escalade")

	// A browser whose account is in one group sees no switcher.
	sam := ts.browser(t)
	sam.get(t, "/g/"+b)
	sam.join(t, a, "Sam")
	_, body = sam.get(t, "/g/"+a)
	assertLacks(t, body, "Autres groupes")

	// A GET moves the group cookie to Path=/ and expires its former Path=/c copy.
	resp, _ := lea.get(t, "/g/"+a)
	var paths []string
	for _, ck := range resp.Cookies() {
		if ck.Name == groupCookie(id(a)) {
			paths = append(paths, fmt.Sprintf("%s %s %d", ck.Path, ck.Value, ck.MaxAge))
		}
	}
	if want := []string{fmt.Sprintf("/ %s. %d", a, 400*24*3600), "/c  -1"}; strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Errorf("group cookies = %v, want %v", paths, want)
	}
	if v := resp.Header.Get("Vary"); v != "Cookie" {
		t.Errorf("Vary = %q, want Cookie", v)
	}

	// B's link comes from B's cookie: without a valid one, B is named without link.
	if err := ts.store.RotateSecret(ctx, id(c), NewSecret()); err != nil {
		t.Fatal(err)
	}
	account := accountCookie + "=" + lea.token(t)
	tests := []struct {
		name, cookies string
		linked        bool
	}{
		{"valid", fmt.Sprintf("g%d=%s.", id(b), b), true},
		{"none", "", false},
		{"another group's value", fmt.Sprintf("g%d=%s.", id(b), a), false},
		{"rotated secret", fmt.Sprintf("g%d=%s.", id(b), c), false},
		{"malformed", fmt.Sprintf("g%d=%s", id(b), b), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req, _ := http.NewRequest(http.MethodGet, ts.URL+"/g/"+a, nil)
			req.Header.Set("Cookie", account+"; "+tt.cookies)
			_, body := ts.browser(t).do(t, req)
			if tt.linked {
				assertContains(t, body, link(b, "Les collègues"))
			} else {
				assertContains(t, body, "<span>Les collègues</span>")
			}
		})
	}
}

// The site's root lists the account's groups, opens the only one, and without any is a 404.
func TestStart(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	ctx := context.Background()
	a := ts.newGroup(t, "Les copains")
	b := ts.newGroup(t, "Les collègues")

	lea := ts.browser(t)
	lea.join(t, a, "Léa")
	lea.get(t, "/g/"+b) // an invitation seen is not a group of the account
	resp, _ := lea.get(t, "/")
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusSeeOther || loc != "/g/"+a {
		t.Errorf("one group: status = %d, Location = %q; want 303 to /g/%s", resp.StatusCode, loc, a)
	}

	lea.join(t, b, "Léa")
	resp, body := lea.get(t, "/")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Vary") != "Cookie" {
		t.Errorf("two groups: status = %d, Vary = %q; want 200 and Cookie", resp.StatusCode, resp.Header.Get("Vary"))
	}
	assertContains(t, body, "<h1>Tes groupes</h1>",
		`<a class="button block" href="/g/`+a+`">Les copains</a>`, `<a class="button block" href="/g/`+b+`">Les collègues</a>`)

	// Without the group cookies, the groups are named without link.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req.AddCookie(&http.Cookie{Name: accountCookie, Value: lea.token(t)}) //nolint:gosec // G124: request cookie, attributes unused
	_, body = ts.browser(t).do(t, req)
	assertContains(t, body, "<p>Les copains</p>", "<p>Les collègues</p>")

	// The account's members deleted: one group, then none.
	if err := ts.store.DeleteMember(ctx, 2, "Léa"); err != nil {
		t.Fatal(err)
	}
	if resp, _ := lea.get(t, "/"); location(t, resp) != "/g/"+a {
		t.Errorf("after leaving B: Location = %q", resp.Header.Get("Location"))
	}
	if err := ts.store.DeleteMember(ctx, 1, "Léa"); err != nil {
		t.Fatal(err)
	}
	if resp, _ := lea.get(t, "/"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("no member left: status = %d, want 404", resp.StatusCode)
	}
}

// TestWelcome: the banner saying what to do first and that the name is now this browser's shows once, after the
// migration or the join that created its account; not after a code sign-in, a join from an existing account, nor on the next visit.
func TestWelcome(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	const banner = "Ton nom est réservé à cet appareil. Ailleurs"
	secret := ts.newGroup(t, "g")
	g := "/g/" + secret
	free := ts.addMember(t, secret, "Libre")

	// Joining with a new name, or a free one, leads to the page asked for with the banner.
	lea := ts.browser(t)
	resp, _ := lea.post(t, g+"/join", url.Values{"name": {"Léa"}, "next": {"/news"}})
	if got := location(t, resp); got != g+"/news?account=new" {
		t.Errorf("join: Location = %q, want the page asked for with the banner", got)
	}
	_, body := lea.get(t, location(t, resp))
	assertContains(t, body, "<title>Bienvenue – ", banner, "Bienvenue, Léa\u202f! Touche «\u202fJ'y vais\u202f» ou «\u202fÇa m'intéresse\u202f» sur une sortie\u202f: le groupe voit ta réponse.")
	_, body = ts.browser(t).postRedirect(t, g+"/join", url.Values{"member_id": {fmt.Sprint(free.ID)}})
	assertContains(t, body, banner, "Bienvenue, Libre\u202f! Ajoute la première sortie\u202f: le groupe pourra y répondre.")
	// Nothing to come but an import nobody answered, which « À l'affiche » alone shows.
	lea.postRedirect(t, g+"/concerts", concertValues("Past", "2026-05-31", "", "V", "", ""))
	ts.importInto(t, secret, "labobine", store.Concert{Artist: "Import", Date: "2026-06-20", Venue: "La Bobine"})
	_, body = lea.get(t, g+"?"+welcomeQuery)
	assertContains(t, body, "Ajoute la prochaine sortie")
	_, body = lea.get(t, g+"/listings?"+welcomeQuery)
	assertContains(t, body, "Touche «")
	// Answered, so listed, then cancelled: still none to come, there either.
	lea.postRedirect(t, g+"/concerts/2/status", url.Values{"status": {"going"}})
	ts.exec(t, "UPDATE concerts SET notice = 'cancelled' WHERE id = 2")
	for _, view := range []string{"", "/listings"} {
		_, body = lea.get(t, g+view+"?"+welcomeQuery)
		assertContains(t, body, "Ajoute la prochaine sortie")
	}
	lea.postRedirect(t, g+"/concerts", validConcert())
	_, body = lea.get(t, g+"?"+welcomeQuery)
	assertContains(t, body, "Touche «")
	// The next visit, from the bare link: no banner.
	_, body = lea.get(t, g)
	assertLacks(t, body, banner)

	// A code sign-in: no banner.
	code := lea.newCode(t, secret)
	phone := ts.browser(t)
	resp, _ = phone.typeCode(t, secret, code)
	_, body = phone.follow(t, location(t, resp))
	assertLacks(t, body, banner)

	// Joining another group from an existing account: no banner.
	other := ts.newGroup(t, "other")
	_, body = lea.postRedirect(t, "/g/"+other+"/join", url.Values{"name": {"Léa"}})
	assertLacks(t, body, banner)

	// The migration shows it in place, on a group page, or after the redirect of a notification or the
	// site root; then not again.
	ctx := context.Background()
	for _, path := range []func(secret string, groupID int64) string{
		func(s string, _ int64) string { return "/g/" + s },
		func(_ string, id int64) string { return fmt.Sprintf("/n/%d", id) },
		func(string, int64) string { return "/" },
	} {
		s, _, cookie := ts.oldGroup(t, "Zoé")
		grp, _ := ts.store.GroupBySecret(ctx, s)
		b := ts.browser(t)
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path(s, grp.ID), nil)
		req.Header.Set("Cookie", cookie)
		resp, body := b.do(t, req)
		if resp.StatusCode == http.StatusSeeOther {
			assertLacks(t, body, "Tes groupes") // the redirect alone, no page rendered after it

			_, body = b.get(t, location(t, resp))
		}
		assertContains(t, body, banner)
		_, body = b.get(t, "/g/"+s)
		assertLacks(t, body, banner)
	}
}
