package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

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
		"Dernier passage"+nnbsp+": synchro le 02/06 à 12"+nbsp+"h, sauvegarde le 02/06 à 12"+nbsp+"h.",
		"Aucun appareil ne reçoit les alertes",
		"<h2>Serveur</h2>", "Aucune erreur depuis le démarrage du 01/06 à 22"+nbsp+"h.", "Espace libre"+nnbsp+": ",
		"Tes groupes", `href="/g/`+e.secret+`">g</a>`)
	assertLacks(t, body, "Aucune sauvegarde", "Aucune source", "mc2", "belle-electrique")
	assertContains(t, e.ts.logs.String(), `route="GET /status"`)
}

// The members' notifications: notify's last run to their browsers, each part only when non-zero.
func TestOperatorStatusMembers(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	assertContains(t, e.status(t), "<h2>Notifications des membres</h2>\n<p>Aucun envoi enregistré.</p>")
	at := "Dernier envoi le 01/06 à 12" + nbsp + "h" + nnbsp + ": "
	for _, tc := range []struct {
		name               string
		sent, gone, failed int
		want, lacks        string
	}{
		{"none took it yet", 0, 0, 2, at + "refusé par 2 appareils.", "Aucun envoi réussi enregistré."},
		{"all", 9, 3, 2, at + "transmis à 9 appareils, refusé par 2, 3 abonnements expirés retirés.", "Dernier envoi réussi"},
		{"one each", 1, 1, 1, at + "transmis à 1 appareil, refusé par 1, 1 abonnement expiré retiré.", "Dernier envoi réussi"},
		{"gone only", 0, 1, 0, at + "1 abonnement expiré retiré.", "Dernier envoi réussi le 01/06 à 12" + nbsp + "h."},
		{"refused by one", 0, 0, 1, at + "refusé par 1 appareil.", "Dernier envoi réussi le 01/06 à 12" + nbsp + "h."},
	} {
		if err := e.ts.store.RecordPushRun(context.Background(), tc.sent, tc.gone, tc.failed); err != nil {
			t.Fatal(err)
		}
		body := e.status(t)
		assertOrder(t, body, "<h2>Alertes</h2>", "<h2>Notifications des membres</h2>", tc.want, "<h2>Serveur</h2>")
		if tc.sent > 0 {
			assertLacks(t, body, tc.lacks)
		} else {
			assertContains(t, body, tc.lacks)
		}
		assertLacks(t, body, "En échec") // a refusal is told, never a red panel
	}
}

// The server's own errors are counted, by route pattern, never the path; a 404 is not one.
func TestOperatorStatusErrors(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	if resp, _ := e.lea.get(t, "/nope"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /nope: %d", resp.StatusCode)
	}
	e.ts.exec(t, "DROP TABLE statuses")
	e.ts.clock.Advance(time.Hour)
	if resp, _ := e.lea.get(t, "/g/"+e.secret); resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("group page without statuses: %d", resp.StatusCode)
	}
	body := e.status(t)
	server, _, _ := strings.Cut(body[strings.Index(body, "<h2>Serveur</h2>"):], "Tes groupes")
	assertContains(t, server, "1 erreur depuis le démarrage du 01/06 à 22"+nbsp+"h, la dernière le 01/06 à 13"+nbsp+"h (GET /g/{secret})"+nnbsp+": scripts/admin logs")
	assertLacks(t, server, e.secret)
	assertLacks(t, e.ts.logs.String(), e.secret)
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
	assertContains(t, body, "synchro"+nnbsp+": OK", "Dernier passage"+nnbsp+": synchro le 01/06 à 12"+nbsp+"h.")
	assertLacks(t, body, "sauvegarde le")
	e.ts.clock.Advance(time.Second)
	body = e.status(t)
	assertOrder(t, body, "En échec",
		"La sauvegarde a échoué le 01/06", "1 échec de suite"+nnbsp+": disque plein"+nnbsp+"? scripts/admin logs",
		"La synchro n&#39;a pas tourné depuis le 01/06", "Timer arrêté"+nnbsp+"? scripts/admin logs")
	assertLacks(t, body, nnbsp+": OK", "Dernier passage", "Aucune sauvegarde") // not a bare "OK": the random secret in « Tes groupes » can hold it
	if srcs, err := e.ts.store.Sources(context.Background()); err != nil || srcs[1].State != "ok" {
		t.Errorf("sources %+v, %v: the page marked the sync stale", srcs, err)
	}
}

func TestOperatorStatusEdges(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	body := e.status(t)
	assertContains(t, body, "Aucune source lue pour l'instant.", "Aucune sauvegarde de nuit enregistrée.")
	assertLacks(t, body, "En échec", nnbsp+": OK")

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
	if err := e.ts.store.Subscribe(ctx, 0, []store.PushTarget{{GroupID: e.group, MemberID: e.member}}, "https://push.example/a", []byte("k"), []byte("a")); err != nil {
		t.Fatal(err)
	}
	assertContains(t, e.status(t), "1 appareil abonné aux alertes.")
	e.ts.clock.Advance(10 * time.Hour)                               // 22:00 in Paris
	assertContains(t, e.status(t), "1 appareil abonné aux alertes.") // night too
}

func (e *operatorEnv) subscribe(t *testing.T) {
	t.Helper()
	if err := e.ts.store.Subscribe(context.Background(), 0, []store.PushTarget{{GroupID: e.group, MemberID: e.member}}, "https://push.example/a", []byte("k"), []byte("a")); err != nil {
		t.Fatal(err)
	}
}

func (e *operatorEnv) account(t *testing.T) int64 {
	t.Helper()
	d, err := e.ts.store.OperatorDelivery(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d.Account
}

const testButton = "M'envoyer une alerte d'essai"

func TestOperatorAskTest(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	assertContains(t, e.status(t), testButton)
	_, body := e.lea.postRedirect(t, "/status/test", nil)
	assertContains(t, body, "Essai demandé le 01/06 à 12"+nbsp+"h"+nnbsp+": en attente d&#39;un appareil abonné.")
	assertLacks(t, body, testButton, "En échec")
	e.ts.clock.Advance(time.Hour)
	assertLacks(t, e.status(t), "L&#39;essai n&#39;est pas parti") // no device: the wait is said, not a fault

	e.subscribe(t)
	e.ts.clock.Advance(-time.Hour + time.Minute)
	assertContains(t, e.status(t), "Essai demandé le 01/06 à 12"+nbsp+"h"+nnbsp+": il part au prochain passage des notifications (15"+nbsp+"min au plus).")
	e.lea.postRedirect(t, "/status/test", nil) // asked again at 12:01: the first time stays
	// From 12:01, to 12:20 (not yet overdue), 12:30 and the next day.
	for i, step := range []time.Duration{19 * time.Minute, 10 * time.Minute, 24 * time.Hour} {
		e.ts.clock.Advance(step)
		body := e.status(t)
		if i == 0 {
			assertLacks(t, body, "En échec")
			continue
		}
		assertOrder(t, body, "En échec", "L&#39;essai n&#39;est pas parti",
			"Demandé le 01/06 à 12"+nbsp+"h. Notifications arrêtées"+nnbsp+"? scripts/admin logs", "Alertes")
	}
}

// A test notify tried and every device refused did leave notify: « ne partent pas », not « pas parti ».
func TestOperatorStatusTestRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newOperatorEnv(t)
	e.subscribe(t)
	if err := e.ts.store.AskTestAlert(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := e.ts.store.OperatorDelivery(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e.ts.clock.Advance(15 * time.Minute)
	if err := e.ts.store.RecordAttempt(ctx, d.Account, 0, 1, d.TestAsked); err != nil {
		t.Fatal(err)
	}
	e.ts.clock.Advance(15 * time.Minute)
	body := e.status(t)
	assertOrder(t, body, "En échec", "Les alertes ne partent pas", "Alertes")
	assertLacks(t, body, "pas parti")
}

func TestOperatorStatusLastSend(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newOperatorEnv(t)
	e.subscribe(t)
	record := func(sent, failed int, asked string) {
		t.Helper()
		if err := e.ts.store.RecordAttempt(ctx, e.account(t), sent, failed, asked); err != nil {
			t.Fatal(err)
		}
	}
	record(2, 0, "")
	body := e.status(t)
	assertContains(t, body, "Dernier envoi le 01/06 à 12"+nbsp+"h"+nnbsp+": transmis à 2 appareils.")
	assertLacks(t, body, "En échec", "(essai)")

	if err := e.ts.store.AskTestAlert(ctx); err != nil {
		t.Fatal(err)
	}
	asked, err := e.ts.store.OperatorDelivery(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e.ts.clock.Advance(15 * time.Minute)
	record(1, 1, asked.TestAsked)
	body = e.status(t)
	assertContains(t, body, "Dernier envoi le 01/06 à 12"+nbsp+"h"+nbsp+"15 (essai)"+nnbsp+": transmis à 1 appareil, refusé par 1.", testButton)
	assertLacks(t, body, "En échec")

	// Refused everywhere, nothing waiting: the line only.
	record(0, 2, "")
	body = e.status(t)
	assertContains(t, body, "Dernier envoi le 01/06 à 12"+nbsp+"h"+nbsp+"15"+nnbsp+": refusé par 2 appareils.")
	assertLacks(t, body, "En échec", "ne partent pas")

	// An alert waits, every source else ok: the panel, first.
	e.source(t, "mc2", store.SourceParser)
	e.source(t, store.SyncSource, "")
	body = e.status(t)
	assertOrder(t, body, "En échec", "Les alertes ne partent pas",
		"Dernier envoi le 01/06 à 12"+nbsp+"h"+nbsp+"15"+nnbsp+": refusé par 2 appareils. Réessayé à chaque passage des notifications"+nnbsp+": scripts/admin logs",
		"Le programme de MC2 a changé de forme", "Alerte en attente d&#39;envoi", "synchro"+nnbsp+": OK")

	// The test waiting is enough too.
	e.source(t, "mc2", "")
	if as, err := e.ts.store.DueAlerts(ctx); err != nil || len(as) != 0 {
		t.Fatalf("due %+v, %v: an untold failure that recovered is never told", as, err)
	}
	assertLacks(t, e.status(t), "ne partent pas")
	if err := e.ts.store.AskTestAlert(ctx); err != nil {
		t.Fatal(err)
	}
	assertContains(t, e.status(t), "Les alertes ne partent pas")
}

// What a failing source's panel says it was told.
func TestOperatorStatusTold(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, e *operatorEnv)
		want  string
	}{
		{"under threshold", func(t *testing.T, e *operatorEnv) { e.source(t, "mc2", store.SourceDown) }, "Pas encore d&#39;alerte"},
		{"due", func(t *testing.T, e *operatorEnv) { e.source(t, "mc2", store.SourceParser) }, "Alerte en attente d&#39;envoi"},
		{"told", func(t *testing.T, e *operatorEnv) {
			e.source(t, "mc2", store.SourceParser)
			if _, err := e.ts.store.PendingAlerts(ctx); err != nil {
				t.Fatal(err)
			}
			if err := e.ts.store.MarkTold(ctx, store.Alert{Key: "mc2", State: "failing", Kind: store.SourceParser}); err != nil {
				t.Fatal(err)
			}
		}, "Alerte envoyée"},
		{"stale by time, told ok", func(t *testing.T, e *operatorEnv) {
			e.source(t, store.SyncSource, "")
			e.ts.clock.Advance(37 * time.Hour)
		}, "Alerte en attente d&#39;envoi"},
		{"stale by time, told failing stale", func(t *testing.T, e *operatorEnv) {
			e.source(t, store.SyncSource, "")
			if err := e.ts.store.MarkTold(ctx, store.Alert{Key: store.SyncSource, State: "failing", Kind: store.SourceStale}); err != nil {
				t.Fatal(err)
			}
			e.ts.clock.Advance(37 * time.Hour)
		}, "Alerte envoyée"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newOperatorEnv(t)
			tc.setup(t, e)
			assertOrder(t, e.status(t), "En échec", tc.want, "Alertes")
		})
	}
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
	for _, x := range []*operatorEnv{e, noOperator} {
		x.lea.postRedirect(t, "/g/"+x.secret+"/feedback", url.Values{"body": {"x"}})
	}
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
			send := func(method, path string) (*http.Response, string) {
				t.Helper()
				req, err := http.NewRequest(method, tc.env.ts.URL+path, strings.NewReader("state=done"))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if tc.cookie != "" {
					req.Header.Set("Cookie", tc.cookie)
				}
				if tc.htmx {
					req.Header.Set("HX-Request", "true")
				}
				return tc.env.ts.browser(t).do(t, req)
			}
			for _, r := range []struct{ method, path string }{{http.MethodGet, "/status"}, {http.MethodPost, "/status/test"}, {http.MethodPost, "/status/feedback/1"}} {
				before := dbState(t, tc.env.ts)
				got, gotBody := send(r.method, r.path)
				if after := dbState(t, tc.env.ts); after != before {
					t.Errorf("%s %s wrote:\n%s\nthen:\n%s", r.method, r.path, before, after)
				}
				want, wantBody := send(r.method, "/nope")
				if got.StatusCode != want.StatusCode || gotBody != wantBody {
					t.Errorf("%s %s: %d\n%s\nwant /nope's: %d\n%s", r.method, r.path, got.StatusCode, gotBody, want.StatusCode, wantBody)
				}
				for _, h := range []string{"Set-Cookie", "Cache-Control", "Vary", "HX-Refresh", "Allow", "Content-Type"} {
					if g, w := got.Header.Values(h), want.Header.Values(h); strings.Join(g, "\n") != strings.Join(w, "\n") {
						t.Errorf("%s %s: %s %q, want /nope's %q", r.method, r.path, h, g, w)
					}
				}
			}
		})
	}
}

// dbState is what a request could write: device refreshes, accounts and claims, the operator's row, answers.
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
		(SELECT coalesce(group_concat(id || ':' || coalesce(account_id, '') || ':' || coalesce(seen_on, ''), ','), '') FROM members) || ' ' ||
		(SELECT coalesce(group_concat(account_id || ':' || coalesce(test_asked, '') || ':' || coalesce(tried, ''), ','), '') FROM operator) || ' ' ||
		(SELECT coalesce(group_concat(state || ':' || coalesce(answered_at, ''), ','), '') FROM feedback)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSettingsOperatorLink(t *testing.T) {
	t.Parallel()
	e := newOperatorEnv(t)
	tom := e.ts.browser(t)
	tom.join(t, e.secret, "Tom")
	const link = `<a class="button secondary block" href="/status">État du service</a>`
	_, body := e.lea.get(t, "/g/"+e.secret+"/settings")
	assertContains(t, body, link)
	if got := strings.Join(headings(body), " | "); got != "Notifications sur cet appareil | Mon agenda | Appareils | Membres du groupe | Aide | Alertes du service | Se déconnecter" {
		t.Errorf("operator's headings = %q", got)
	}
	_, body = tom.get(t, "/g/"+e.secret+"/settings")
	assertLacks(t, body, "/status")
	if err := e.ts.store.ClearOperator(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, body = e.lea.get(t, "/g/"+e.secret+"/settings")
	assertLacks(t, body, "/status")
}
