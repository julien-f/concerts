package web

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"concerts/internal/push"
	"concerts/internal/store"
)

const nnbsp = "\xe2\x80\xaf" // before « : » and « ? »

// operatorEnv is a test server where Léa, in group « g », is the operator, by day (12:00 in Paris).
type operatorEnv struct {
	ts     *testServer
	lea    *browser
	secret string
	group  int64
	member int64
}

func newOperatorEnv(t *testing.T) *operatorEnv {
	t.Helper()
	ctx := context.Background()
	ts := newTestServer(t)
	ts.clock.Advance(-10 * time.Hour)
	lea, secret := ts.member(t, "Léa")
	g, err := ts.store.GroupBySecret(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	account, err := ts.store.SetOperator(ctx, g.ID, "Léa")
	if err != nil {
		t.Fatal(err)
	}
	m, err := ts.store.AccountMember(ctx, g.ID, account)
	if err != nil {
		t.Fatal(err)
	}
	return &operatorEnv{ts: ts, lea: lea, secret: secret, group: g.ID, member: m.ID}
}

func (e *operatorEnv) source(t *testing.T, key, kind string) {
	t.Helper()
	if err := e.ts.store.SourceResult(context.Background(), key, kind); err != nil {
		t.Fatal(err)
	}
}

// status is the operator's /status, checked to be a 200 never stored.
func (e *operatorEnv) status(t *testing.T) string {
	t.Helper()
	resp, body := e.lea.get(t, "/status")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /status: %d, Cache-Control %q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	return body
}

func TestOperatorStatus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newOperatorEnv(t)
	e.source(t, "mc2", store.SourceParser)
	as, err := e.ts.store.PendingAlerts(ctx)
	if err != nil || len(as) != 1 {
		t.Fatalf("alerts %+v, %v", as, err)
	}
	if err := e.ts.store.MarkTold(ctx, as[0]); err != nil {
		t.Fatal(err)
	}
	e.ts.clock.Advance(24 * time.Hour)
	for _, k := range []string{"belle-electrique", "mc2"} {
		e.source(t, k, store.SourceDown)
	}
	for _, k := range []string{"a", "b", store.SyncSource, store.BackupSource} {
		e.source(t, k, "")
	}
	body := e.status(t)
	assertOrder(t, body, "<h1>État du service</h1>", "En échec",
		"La Belle Électrique ne répond plus depuis le 02/06", "1 échec, alerte si encore demain", "Pas encore d&#39;alerte",
		// A told parser now down: still failing since the first day, told as a parser.
		"MC2 ne répond plus depuis le 01/06", "2 échecs de suite, réessayé à chaque synchro",
		"Alerte envoyée"+nnbsp+": « Le programme de MC2 a changé de forme"+nnbsp+": à corriger »",
		"2 salles, synchro, sauvegarde"+nnbsp+": OK",
		"Aucun appareil ne reçoit les alertes", "Espace libre"+nnbsp+": ",
		"Tes groupes", `href="/g/`+e.secret+`">g</a>`)
	assertLacks(t, body, "Aucune sauvegarde", "Aucune source", "mc2", "belle-electrique")
	assertContains(t, e.ts.logs.String(), `route="GET /status"`)
}

// The sync and the backup show stale from their last good run, before any notify marks them.
func TestOperatorStatusBackupAndStale(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	e.source(t, store.SyncSource, "")
	e.source(t, store.BackupSource, store.SourceFailed)
	e.ts.clock.Advance(36 * time.Hour)
	body := e.status(t)
	assertLacks(t, body, "La synchro n&#39;a pas tourné")
	assertContains(t, body, "synchro"+nnbsp+": OK")
	e.ts.clock.Advance(time.Second)
	body = e.status(t)
	assertOrder(t, body, "En échec",
		"La sauvegarde a échoué le 01/06", "1 échec de suite"+nnbsp+": disque plein"+nnbsp+"? scripts/admin logs",
		"La synchro n&#39;a pas tourné depuis le 01/06", "Timer arrêté"+nnbsp+"? scripts/admin logs")
	assertLacks(t, body, "OK", "Aucune sauvegarde")
	if srcs, err := e.ts.store.Sources(context.Background()); err != nil || srcs[1].State != "ok" {
		t.Errorf("sources %+v, %v: the page marked the sync stale", srcs, err)
	}
}

func TestOperatorStatusEdges(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	body := e.status(t)
	assertContains(t, body, "Aucune source lue pour l'instant.", "Aucune sauvegarde de nuit enregistrée.")
	assertLacks(t, body, "En échec", "OK")

	e.source(t, "mc2", "")
	assertContains(t, e.status(t), "1 salle"+nnbsp+": OK", "Aucune sauvegarde de nuit enregistrée.")

	// The account cookie alone: the group is listed, without a link.
	other := e.ts.browser(t)
	req, err := http.NewRequest(http.MethodGet, e.ts.URL+"/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", accountCookie+"="+e.lea.token(t))
	resp, body := other.do(t, req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("account cookie only: %d", resp.StatusCode)
	}
	assertContains(t, body, "Tes groupes", "<p>g</p>")
	assertLacks(t, body, `href="/g/`)
}

func TestOperatorStatusDelivery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newOperatorEnv(t)
	if err := e.ts.store.Subscribe(ctx, e.group, e.member, 0, "https://push.example/a", []byte("k"), []byte("a"), false); err != nil {
		t.Fatal(err)
	}
	assertContains(t, e.status(t), "Alertes envoyées à 1 appareil.")
	e.ts.clock.Advance(10 * time.Hour) // 22:00 in Paris
	assertContains(t, e.status(t), "La nuit, les alertes attendent 8"+nbsp+"h"+nnbsp+": coche « Aussi la nuit » pour les recevoir.")
	if err := e.ts.store.SetPushKinds(ctx, e.member, []string{push.KindNight}); err != nil {
		t.Fatal(err)
	}
	assertContains(t, e.status(t), "Alertes envoyées à 1 appareil.")
}

// Any browser but the operator's gets what an unknown path gives, and writes nothing.
func TestOperatorStatusHidden(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newOperatorEnv(t)
	tom := e.ts.browser(t)
	tom.join(t, e.secret, "Tom")
	free := e.ts.addMember(t, e.secret, "Zoé")
	noOperator := newOperatorEnv(t)
	if err := noOperator.ts.store.ClearOperator(ctx); err != nil {
		t.Fatal(err)
	}
	// A day later, so a cookie refresh would show as a write.
	e.ts.clock.Advance(24 * time.Hour)
	noOperator.ts.clock.Advance(24 * time.Hour)

	for _, tc := range []struct {
		name   string
		env    *operatorEnv
		cookie string // the Cookie header
		htmx   bool
	}{
		{"no cookie", e, "", false},
		{"unknown token", e, accountCookie + "=nope", false},
		{"another account", e, accountCookie + "=" + tom.token(t), false},
		{"no operator", noOperator, accountCookie + "=" + noOperator.lea.token(t), false},
		{"an old group cookie only", e, groupCookie(e.group) + "=" + e.secret + "." + strconv.FormatInt(free.ID, 10), false},
		{"htmx", e, accountCookie + "=" + tom.token(t), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			get := func(path string) (*http.Response, string) {
				t.Helper()
				req, err := http.NewRequest(http.MethodGet, tc.env.ts.URL+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				if tc.cookie != "" {
					req.Header.Set("Cookie", tc.cookie)
				}
				if tc.htmx {
					req.Header.Set("HX-Request", "true")
				}
				return tc.env.ts.browser(t).do(t, req)
			}
			before := dbState(t, tc.env.ts)
			got, gotBody := get("/status")
			if after := dbState(t, tc.env.ts); after != before {
				t.Errorf("/status wrote:\n%s\nthen:\n%s", before, after)
			}
			want, wantBody := get("/nope")
			if got.StatusCode != want.StatusCode || gotBody != wantBody {
				t.Errorf("/status: %d\n%s\nwant /nope's: %d\n%s", got.StatusCode, gotBody, want.StatusCode, wantBody)
			}
			for _, h := range []string{"Set-Cookie", "Cache-Control", "Vary", "HX-Refresh"} {
				if g, w := got.Header.Values(h), want.Header.Values(h); strings.Join(g, "\n") != strings.Join(w, "\n") {
					t.Errorf("%s: %q, want /nope's %q", h, g, w)
				}
			}
		})
	}
}

// dbState is what a request could write: device refreshes, accounts and claims.
func dbState(t *testing.T, ts *testServer) string {
	t.Helper()
	db, err := sql.Open("sqlite", ts.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var s string
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM accounts) || ' ' ||
		(SELECT coalesce(group_concat(id || ':' || coalesce(seen_on, ''), ','), '') FROM devices) || ' ' ||
		(SELECT coalesce(group_concat(id || ':' || coalesce(account_id, '') || ':' || coalesce(seen_on, ''), ','), '') FROM members)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDevicePageOperatorLink(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	tom := e.ts.browser(t)
	tom.join(t, e.secret, "Tom")
	const link = `<a class="button secondary block" href="/status">État du service</a>`
	_, body := e.lea.get(t, "/g/"+e.secret+"/device")
	assertContains(t, body, link)
	_, body = tom.get(t, "/g/"+e.secret+"/device")
	assertLacks(t, body, "/status")
	if err := e.ts.store.ClearOperator(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, body = e.lea.get(t, "/g/"+e.secret+"/device")
	assertLacks(t, body, "/status")
}
