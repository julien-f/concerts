package web

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"concerts/internal/store"
)

// fakeClock is a settable clock, safe for concurrent use.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type testServer struct {
	*httptest.Server
	store  *store.Store
	dbPath string
	clock  *fakeClock
	logs   *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// exec runs SQL on the test database: bulk inserts in one statement, where hundreds of
// creates through the API would take a second.
func (ts *testServer) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", ts.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// newTestServer starts the real router on a fresh database with a fake clock.
func newTestServer(t *testing.T) *testServer {
	t.Helper()
	return newTestServerWith(t, Config{BaseURL: "http://example.test"})
}

// newTestServerWith is newTestServer with a chosen config; Now and Fetch are the test's.
func newTestServerWith(t *testing.T, cfg Config) *testServer {
	t.Helper()
	clock := &fakeClock{t: time.Date(2026, 6, 1, 20, 0, 0, 0, time.UTC)}
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(context.Background(), dbPath, clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	cfg.Now, cfg.Fetch = clock.Now, &http.Client{Transport: belleSites{}}
	h, err := New(st, slog.New(slog.NewTextHandler(logs, nil)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		_ = st.Close()
	})
	return &testServer{Server: srv, store: st, dbPath: dbPath, clock: clock, logs: logs}
}

// newGroup creates a group and returns its secret.
func (ts *testServer) newGroup(t *testing.T, name string) string {
	t.Helper()
	secret := NewSecret()
	if _, err := ts.store.CreateGroup(context.Background(), name, secret); err != nil {
		t.Fatal(err)
	}
	return secret
}

// concertURL is the public link path of the group's concert id.
func (ts *testServer) concertURL(t *testing.T, secret string, id int64) string {
	t.Helper()
	ctx := context.Background()
	g, err := ts.store.GroupBySecret(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ts.store.Concert(ctx, g.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	return "/c/" + c.Token
}

func (ts *testServer) get(t *testing.T, path string) (*http.Response, string) {
	t.Helper()
	return ts.browser(t).get(t, path)
}

// browser is a client with its own cookie jar that does not follow redirects,
// like a browser without JS whose every step the test checks.
type browser struct {
	ts     *testServer
	client *http.Client
}

func (ts *testServer) browser(t *testing.T) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{ts: ts, client: &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (b *browser) do(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	resp, err := b.client.Do(req) //nolint:gosec // G704: requests go to the test server only
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		checkWording(t, req.URL.Path, string(body))
	}
	return resp, string(body)
}

func (b *browser) get(t *testing.T, path string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, b.ts.URL+path, nil) //nolint:gosec // G704: always the test server, path from the test or its redirects
	if err != nil {
		t.Fatal(err)
	}
	return b.do(t, req)
}

// follow gets path and follows its redirects, e.g. a group concert URL to its public link.
func (b *browser) follow(t *testing.T, path string) (*http.Response, string) {
	t.Helper()
	resp, body := b.get(t, path)
	for i := 0; resp.StatusCode == http.StatusSeeOther; i++ {
		if i == 3 {
			t.Fatalf("GET %s: too many redirects", path)
		}
		resp, body = b.get(t, resp.Header.Get("Location"))
	}
	return resp, body
}

// postRequest builds a form submission.
func (b *browser) postRequest(t *testing.T, path string, form url.Values) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, b.ts.URL+path, strings.NewReader(form.Encode())) //nolint:gosec // G704: the test server's URL
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func (b *browser) post(t *testing.T, path string, form url.Values) (*http.Response, string) {
	t.Helper()
	return b.do(t, b.postRequest(t, path, form))
}

// postRedirect submits a form, expects a 303 and returns the page it leads to.
func (b *browser) postRedirect(t *testing.T, path string, form url.Values) (*http.Response, string) {
	t.Helper()
	resp, body := b.post(t, path, form)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST %s: status = %d, want 303; body:\n%s", path, resp.StatusCode, body)
	}
	return b.follow(t, resp.Header.Get("Location"))
}

// join creates a first name in the group, for this browser's account (a new one without), and returns the
// resulting page.
func (b *browser) join(t *testing.T, secret, name string) string {
	t.Helper()
	_, body := b.postRedirect(t, "/g/"+secret+"/join", url.Values{"name": {name}})
	return body
}

// token is the browser's account cookie, "" if none.
func (b *browser) token(t *testing.T) string {
	t.Helper()
	u, err := url.Parse(b.ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range b.client.Jar.Cookies(u) {
		if c.Name == accountCookie {
			return c.Value
		}
	}
	return ""
}

// addMember adds an unclaimed member to the group of secret, as before accounts.
func (ts *testServer) addMember(t *testing.T, secret, name string) store.Member {
	t.Helper()
	ctx := context.Background()
	g, err := ts.store.GroupBySecret(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	m, err := ts.store.CreateMember(ctx, g.ID, name, 0)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func concertValues(artist, date, tm, venue, ticket, onSale string) url.Values {
	return url.Values{"artist": {artist}, "date": {date}, "time": {tm}, "venue": {venue},
		"ticket_url": {ticket}, "on_sale_date": {onSale}}
}

// validConcert is a minimal valid concert form.
func validConcert() url.Values { return concertValues("A", "2026-07-01", "", "V", "", "") }

// member returns a browser identified as name in a fresh group, and the group secret.
func (ts *testServer) member(t *testing.T, name string) (*browser, string) {
	t.Helper()
	secret := ts.newGroup(t, "g")
	b := ts.browser(t)
	b.join(t, secret, name)
	return b, secret
}

func assertContains(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(body, s) {
			t.Errorf("body lacks %q:\n%s", s, body)
		}
	}
}

// assertOrder checks body holds each of want, each after the previous one.
func assertOrder(t *testing.T, body string, want ...string) {
	t.Helper()
	rest := body
	for _, s := range want {
		_, after, ok := strings.Cut(rest, s)
		if !ok {
			t.Errorf("body lacks %q after %q:\n%s", s, body[:len(body)-len(rest)], body)
			return
		}
		rest = after
	}
}

// location is the path and query a 303 points to.
func location(t *testing.T, resp *http.Response) string {
	t.Helper()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

func assertLacks(t *testing.T, body string, unwanted ...string) {
	t.Helper()
	for _, s := range unwanted {
		if strings.Contains(body, s) {
			t.Errorf("body has %q:\n%s", s, body)
		}
	}
}

// fillUpcoming adds store.MaxConcerts concerts dated today (2026-06-01) to group 1 in one statement.
func (ts *testServer) fillUpcoming(t *testing.T) {
	t.Helper()
	ts.exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO concerts (group_id, token, artist, date, venue, created_at)
		SELECT 1, lower(hex(randomblob(12))), 'A', '2026-06-01', 'V', '2026-01-01T00:00:00Z' FROM n`, store.MaxConcerts)
}
