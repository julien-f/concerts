package web

import (
	"bytes"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestRoutes(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "Gig buddies")

	tests := []struct {
		name     string
		path     string
		status   int
		contains []string
	}{
		{"healthz", "/healthz", http.StatusOK, []string{"ok"}},
		{"known secret", "/g/" + secret, http.StatusOK, []string{`lang="fr"`, "Gig buddies", "Qui es-tu", "Pas de compte ni de mot de passe\u202f: ce lien suffit. Garde-le entre vous.", "/static/htmx-2.0.11.min.", "/static/style.", `"allowEval":false`}},
		{"unknown secret", "/g/" + NewSecret(), http.StatusNotFound, nil},
		{"unhashed static name", "/static/style.css", http.StatusNotFound, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp, body := ts.get(t, tt.path)
			if resp.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.status)
			}
			for _, s := range tt.contains {
				if !strings.Contains(body, s) {
					t.Errorf("body lacks %q", s)
				}
			}
		})
	}
}

func TestStaticAssets(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	_, page := ts.get(t, "/g/"+ts.newGroup(t, "g"))

	tests := []struct {
		pattern     string
		contentType string
		contains    string
	}{
		{`/static/style\.[0-9a-f]{16}\.css`, "text/css; charset=utf-8", ":root"},
		{`/static/htmx-2\.0\.11\.min\.[0-9a-f]{16}\.js`, "text/javascript; charset=utf-8", "htmx"},
		{`/static/og\.[0-9a-f]{16}\.png`, "image/png", "\x89PNG"},
		{`/static/apple-touch-icon\.[0-9a-f]{16}\.png`, "image/png", "\x89PNG"},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			t.Parallel()
			path := regexp.MustCompile(tt.pattern).FindString(page)
			if path == "" {
				t.Fatalf("page does not reference %s", tt.pattern)
			}
			resp, body := ts.get(t, path)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			for k, want := range map[string]string{
				"Cache-Control": "public, max-age=31536000, immutable",
				"Content-Type":  tt.contentType,
			} {
				if got := resp.Header.Get(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
			if !strings.Contains(body, tt.contains) {
				t.Errorf("body lacks %q", tt.contains)
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")

	for _, path := range []string{"/healthz", "/g/" + secret, "/g/unknown", "/static/style.css", "/nope"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			resp, _ := ts.get(t, path)
			for k, want := range map[string]string{
				"Referrer-Policy":         "no-referrer",
				"X-Robots-Tag":            "noindex",
				"X-Content-Type-Options":  "nosniff",
				"Content-Security-Policy": contentSecurityPolicy,
			} {
				if got := resp.Header.Get(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
		})
	}
}

func TestLogsNeverContainSecret(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	// Unclean spellings get a ServeMux redirect; unknown paths, the catch-all's 404.
	for _, p := range []string{"/g/" + secret, "/g/" + secret + "/sub", "//g/" + secret, "/./g/" + secret, "/g/" + secret + "/../x"} {
		ts.get(t, p)
	}
	ts.browser(t).post(t, "/g/"+secret+"/me", url.Values{"name": {"Léa"}})

	logs := ts.logs.String()
	if strings.Contains(logs, secret) {
		t.Fatalf("logs leak the secret:\n%s", logs)
	}
	for _, want := range []string{`route="GET /g/{secret}"`, `route="POST /g/{secret}/me"`, `route="GET /"`} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs lack %s:\n%s", want, logs)
		}
	}
}

func TestPlainHTTPBaseURLWarns(t *testing.T) {
	t.Parallel()
	for base, warn := range map[string]bool{
		"http://concerts.example.com":  true,
		"https://concerts.example.com": false,
		"http://localhost:8080":        false,
		"http://127.0.0.1:8080":        false,
		"http://[::1]:8080":            false,
		"http://LOCALHOST:8080":        false,
		"http://192.168.1.5":           true,
	} {
		t.Run(base, func(t *testing.T) {
			t.Parallel()
			ts := newTestServerWith(t, Config{BaseURL: base})
			if got := strings.Contains(ts.logs.String(), "level=WARN"); got != warn {
				t.Errorf("warning logged = %v, want %v:\n%s", got, warn, ts.logs.String())
			}
		})
	}
}

// TestPreviewImages guards a bad regeneration by scripts/og-image.mjs (wrong size, 2× render, photo).
func TestPreviewImages(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		width, height int
		maxBytes      int
	}{
		{"og.png", 1200, 630, 50_000},
		{"apple-touch-icon.png", 180, 180, 10_000},
	} {
		body, err := staticFS.ReadFile("static/" + tt.name)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if cfg.Width != tt.width || cfg.Height != tt.height {
			t.Errorf("%s is %d×%d, want %d×%d", tt.name, cfg.Width, cfg.Height, tt.width, tt.height)
		}
		if len(body) > tt.maxBytes {
			t.Errorf("%s weighs %d bytes, want at most %d", tt.name, len(body), tt.maxBytes)
		}
	}
}

// TestDatabaseDown: a failing database gives a generic 500 page, details only in the log,
// and /healthz says so.
func TestDatabaseDown(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	g := "/g/" + secret
	if err := ts.store.Close(); err != nil { // the cleanup's second Close only returns an error
		t.Fatal(err)
	}
	const text = "Erreur interne, réessaie plus tard."
	page := []string{"<title>Erreur – Ça n&#39;a pas marché · Concerts</title>", `<span class="brand">Concerts</span>`,
		"<h1>Ça n&#39;a pas marché</h1>", "<p>Une erreur de notre côté\u202f: réessaie dans un moment.</p>"}
	for _, tt := range []struct {
		name, method, path string
		headers            map[string]string
		want               []string // the page's lines; nil: the plain text
		lacks              []string
	}{
		{"navigating GET: the page, « Réessayer » with the query", "GET", g + "?genre=jazz", map[string]string{"Sec-Fetch-Mode": "navigate"},
			append(page, `<a class="button block" href="`+g+`?genre=jazz">Réessayer</a>`), []string{"Reviens à la page précédente"}},
		{"navigating POST: the page, no « Réessayer »", "POST", g + "/me", map[string]string{"Sec-Fetch-Mode": "navigate"},
			append(page, "<p>Reviens à la page précédente pour réessayer.</p>"), []string{"Réessayer</a>"}},
		{"no Sec-Fetch-Mode (old Safari): the page", "GET", g, nil, page, nil},
		{"fetch POST: the text", "POST", g + "/push/kinds", map[string]string{"Sec-Fetch-Mode": "cors"}, nil, nil},
		{"htmx: the text", "POST", g + "/concerts/1/status", map[string]string{"HX-Request": "true"}, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(tt.method, ts.URL+tt.path, strings.NewReader("name=L%C3%A9a"))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", ts.URL)
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			body := string(b)
			if resp.StatusCode != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500", resp.StatusCode)
			}
			if tt.want == nil {
				if strings.TrimSpace(body) != text {
					t.Errorf("body = %q, want the plain text", body)
				}
				return
			}
			assertContains(t, body, tt.want...)
			assertLacks(t, body, append(tt.lacks, "database is closed", "← Notre liste")...)
		})
	}
	if !strings.Contains(ts.logs.String(), "database is closed") {
		t.Errorf("log lacks the cause:\n%s", ts.logs.String())
	}
	if resp, _ := ts.get(t, "/healthz"); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("/healthz: status = %d, want 503", resp.StatusCode)
	}
}
