// Package web holds the HTTP handlers, templates and static files.
package web

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"concerts/internal/prefill"
	"concerts/internal/push"
	"concerts/internal/store"
	"concerts/internal/validate"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static
var staticFS embed.FS

// NewSecret returns a fresh group link secret: 16 random bytes, base64url without padding.
func NewSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails, see crypto/rand.Read
	return base64.RawURLEncoding.EncodeToString(b)
}

// abs is the absolute URL of a path on this site, for links read outside it (previews, WhatsApp).
func (s *server) abs(path string) string {
	return s.baseURL + path
}

// GroupURL returns the shareable link of a group.
func GroupURL(baseURL, secret string) string {
	return strings.TrimSuffix(baseURL, "/") + "/g/" + secret
}

type server struct {
	store     *store.Store
	log       *slog.Logger
	pages     map[string]*template.Template
	static    staticAssets
	secure    bool   // cookies get the Secure attribute
	baseURL   string // public URL without trailing slash, for absolute links
	contact   string // « écris-nous directement » link; none if empty
	now       func() time.Time
	fetch     *http.Client // ticketing pages, for prefill
	fetches   *fetchLimiter
	codes     *codeLimiter // device codes typed on invitations
	venueName func(key string) string
	pushKey   string       // VAPID public key, for push.js
	pusher    *push.Sender // the « M'envoyer un essai » notification
	sw        string       // the service worker's script
	errs      *errCount
	lastErrs  *browserErrors
	routes    map[string]bool // every registered pattern; read-only once New returned
	version   string          // the build's commit, "" if unknown (buildVersion)
}

// Config is what the app takes from its environment.
type Config struct {
	BaseURL string // public URL, e.g. https://concerts.example.com
	// ContactURL is the other way to send ideas and bugs, beside the app's form: a mailto: or https URL, or ""
	// for no link.
	// Compiled in at build time, so the maintainer's address stays out of the public repository.
	ContactURL string
	Now        func() time.Time
	Fetch      *http.Client // for ticketing pages; prefill.NewClient() if nil
	// VenueName gives a followed venue's display name from its key; nil, or "" for a key no
	// longer known, shows the key itself.
	VenueName func(key string) string
	Push      *http.Client // for push services; push.NewClient() if nil
	Catalogue bool         // serves /catalog, the demo's sample of every style (catalogue.go)
}

// ParseBaseURL accepts only http(s)://host[:port], optionally with a trailing slash: absolute
// links append their path to it, and the app serves the whole host.
func ParseBaseURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || !validate.HTTPURL(u) || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || strings.Contains(s, "#") ||
		strings.HasSuffix(u.Host, ":") || !validPort(u.Port()) {
		return nil, fmt.Errorf("base URL %q: want http(s)://host", s)
	}
	return u, nil
}

func parseContactURL(s string) error {
	if s == "" {
		return nil
	}
	if u, err := url.Parse(s); err == nil && (u.Scheme == "mailto" && u.Opaque != "" || u.Scheme == "https" && u.Host != "") {
		return nil
	}
	return fmt.Errorf("contact URL %q: want mailto:… or https://…", s)
}

// validPort reports whether p, from url.URL.Port (digits only), is empty or 1–65535.
func validPort(p string) bool {
	n, err := strconv.Atoi(p)
	return p == "" || (err == nil && n >= 1 && n <= 65535)
}

// New returns the app's HTTP handler; it fails if a template does not parse.
func New(st *store.Store, log *slog.Logger, cfg Config) (http.Handler, error) {
	u, err := ParseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if err := parseContactURL(cfg.ContactURL); err != nil {
		return nil, err
	}
	if h := u.Hostname(); u.Scheme == "http" && !strings.EqualFold(h, "localhost") && !net.ParseIP(h).IsLoopback() {
		log.Warn("plain http base URL: cookies lack Secure and shared links send the secret in clear; use https",
			"host", u.Host)
	}
	if cfg.Fetch == nil {
		cfg.Fetch = prefill.NewClient()
	}
	if cfg.Push == nil {
		cfg.Push = push.NewClient()
	}
	static, err := loadStatic()
	if err != nil {
		return nil, err
	}
	key, err := push.LoadKey(context.Background(), st)
	if err != nil {
		return nil, err
	}
	badge, err := static.url("badge.png")
	if err != nil {
		return nil, err
	}
	icon, err := static.url("icon-192.png")
	if err != nil {
		return nil, err
	}
	s := &server{pushKey: key.Public(), pusher: &push.Sender{Client: cfg.Push, Key: key, Subject: strings.TrimSuffix(cfg.BaseURL, "/"), Now: cfg.Now}, sw: strings.NewReplacer("@BADGE@", badge, "@ICON@", icon).Replace(serviceWorkerJS),
		store: st, log: log, static: static,
		secure: u.Scheme == "https", baseURL: strings.TrimSuffix(cfg.BaseURL, "/"), contact: cfg.ContactURL, now: cfg.Now,
		fetch: cfg.Fetch, fetches: newFetchLimiter(), codes: newCodeLimiter(), venueName: cfg.VenueName,
		errs: &errCount{started: cfg.Now()}, lastErrs: &browserErrors{last: map[[sha256.Size]byte]routeError{}},
		routes: map[string]bool{}}
	if info, ok := debug.ReadBuildInfo(); ok {
		s.version = buildVersion(info)
	}
	s.pages, err = parsePages(template.FuncMap{
		"static":        static.url,
		"abs":           s.abs,
		"stub":          stubOf,
		"familyClass":   familyClass,
		"ticketDate":    s.ticketDate,
		"when":          s.when,
		"frdate":        s.frDate,
		"frtime":        validate.FrTime,
		"datetime":      datetime,
		"lines":         lines,
		"noticeLabel":   noticeLabel,
		"noticeHint":    noticeHint,
		"noticedTitle":  noticedTitle,
		"venue":         s.venue,
		"contact":       func() string { return s.contact },
		"pushKey":       func() string { return s.pushKey },
		"pushKinds":     pushKinds,
		"pushQuiet":     pushQuiet,
		"feedbackState": push.FeedbackState,
		"storedTime":    storedTime,
		"googleAgenda":  func(c store.Concert) string { return googleAgenda(s.baseURL, c) },
	})
	if err != nil {
		return nil, err
	}

	mux := routeMux{http.NewServeMux(), s.routes}
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /static/{name}", s.serveStatic)
	mux.HandleFunc("GET /sw.js", s.serviceWorker)
	mux.HandleFunc("GET "+push.StatusPage, s.operatorStatus)
	mux.HandleFunc("POST "+push.StatusPage+"/test", s.askTest)
	mux.HandleFunc("POST "+push.StatusPage+"/feedback/{id}", s.answerFeedback)
	mux.HandleFunc("GET /n/{group}", s.openGroup(""))
	mux.HandleFunc("GET /n/{group}/listings", s.openGroup("/listings"))
	mux.HandleFunc("GET /n/{group}/news", s.openGroup("/news"))
	mux.HandleFunc("GET /n/{group}"+push.Feedback, s.openGroup(push.Feedback))
	mux.HandleFunc("GET /g/{secret}/manifest.webmanifest", s.inGroup(s.manifest))
	mux.HandleFunc("POST /g/{secret}/push", s.inGroup(requireMe(s.subscribe)))
	mux.HandleFunc("POST /g/{secret}/push/delete", s.inGroup(requireMe(s.unsubscribe)))
	mux.HandleFunc("POST /g/{secret}/push/kinds", s.inGroup(requireMe(s.setPushKinds)))
	mux.HandleFunc("POST /g/{secret}/push/test", s.inGroup(requireMe(s.testPush)))
	mux.HandleFunc("GET /g/{secret}", s.inGroup(s.home))
	mux.HandleFunc("GET /g/{secret}/mine", s.inGroup(s.mine))
	mux.HandleFunc("GET /g/{secret}/listings", s.inGroup(s.listings))
	mux.HandleFunc("GET /g/{secret}/search", s.inGroup(requireMe(s.search)))
	mux.HandleFunc("GET /g/{secret}/news", s.inGroup(requireMe(s.news)))
	mux.HandleFunc("POST /g/{secret}/agenda", s.inGroup(requireMe(s.newFeed)))
	mux.HandleFunc("POST /g/{secret}/join", s.inGroup(s.join))
	mux.HandleFunc("POST /g/{secret}/me", s.inGroup(s.join)) // the picker's form, before accounts (ADR 0016)
	mux.HandleFunc("POST /g/{secret}/join/code", s.inGroup(s.joinCode))
	mux.HandleFunc("GET /g/{secret}/settings", s.inGroup(requireMe(s.settings)))
	mux.HandleFunc("GET /g/{secret}/help", s.inGroup(requireMe(s.help)))
	mux.HandleFunc("GET /g/{secret}/feedback", s.inGroup(requireMe(s.feedback)))
	mux.HandleFunc("POST /g/{secret}/feedback", s.inGroup(requireMe(s.sendFeedback)))
	mux.HandleFunc("POST /g/{secret}/feedback/{id}/delete", s.inGroup(requireMe(s.deleteFeedback)))
	mux.HandleFunc("POST /g/{secret}/tips/{tip}", s.inGroup(requireMe(s.endTip)))
	mux.HandleFunc("POST /g/{secret}/logout", s.inGroup(requireMe(toSettings(http.StatusSeeOther)))) // « Ce n'est pas moi », before accounts: stale tabs
	mux.HandleFunc("GET /g/{secret}/device", s.inGroup(toSettings(http.StatusMovedPermanently)))
	mux.HandleFunc("POST /g/{secret}/device/code", s.inGroup(requireMe(s.deviceCode)))
	mux.HandleFunc("GET /g/{secret}/device/sign-out", s.inGroup(requireMe(s.signOutPage)))
	mux.HandleFunc("POST /g/{secret}/device/sign-out", s.inGroup(requireMe(s.signOut)))
	mux.HandleFunc("GET /g/{secret}/concerts/new", s.inGroup(requireMe(s.newConcert)))
	mux.HandleFunc("GET /g/{secret}/concerts/listen", s.inGroup(requireMe(s.listenFields)))
	mux.HandleFunc("POST /g/{secret}/concerts", s.inGroup(requireMe(s.createConcert)))
	mux.HandleFunc("GET /g/{secret}/concerts/{id}", s.inGroup(s.redirectToConcert))
	mux.HandleFunc("GET /g/{secret}/concerts/{id}/edit", s.inGroup(requireMe(s.editConcert)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}", s.inGroup(requireMe(s.updateConcert)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/refresh", s.inGroup(requireMe(s.refreshConcert)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/genre", s.inGroup(requireMe(s.addGenre)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/delete", s.inGroup(requireMe(s.deleteConcert)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/restore", s.inGroup(requireMe(s.restoreConcert)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/status", s.inGroup(requireMe(s.setStatus)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/rating", s.inGroup(requireMe(s.setRating)))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/ticket", s.inGroup(requireMe(s.setTicket)))
	mux.HandleFunc("GET /g/{secret}/concerts/{id}/history", s.inGroup(s.showHistory))
	mux.HandleFunc("POST /g/{secret}/concerts/{id}/revisions/{rev}/revert", s.inGroup(requireMe(s.revertConcert)))
	mux.HandleFunc("GET /c/{token}", s.publicConcert)
	mux.HandleFunc("GET /c/{token}/agenda.ics", s.agenda)
	// The mux matches no suffix inside a segment: the file name is a segment of its own.
	mux.HandleFunc("GET /agenda/{token}/concerts.ics", s.agendaFeed)
	if cfg.Catalogue {
		mux.HandleFunc("GET /catalog", s.catalogue)
		// The 500 page, for verify-ui.
		mux.HandleFunc("GET /catalog/error", func(w http.ResponseWriter, r *http.Request) {
			s.fail(w, r, errors.New("catalogue: sample error"))
		})
	}
	mux.HandleFunc("GET /{$}", s.start)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { s.notFound(w, r, nil) })
	return s.logRequests(securityHeaders(http.NewCrossOriginProtection().Handler(mux))), nil
}

// routeMux is a ServeMux that records the patterns it is given.
type routeMux struct {
	*http.ServeMux
	patterns map[string]bool
}

func (m routeMux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.patterns[pattern] = true
	m.ServeMux.HandleFunc(pattern, h)
}

// venue is the display name of a venue key, as « annoncé par » shows it.
func (s *server) venue(key string) string {
	if s.venueName == nil {
		return key
	}
	return cmp.Or(s.venueName(key), key)
}

// staticAssets maps each static file to a content-hashed name, so it can be cached forever.
type staticAssets struct {
	hashed map[string]string // file name -> hashed name
	bodies map[string][]byte // hashed name -> content
}

func loadStatic() (staticAssets, error) {
	a := staticAssets{hashed: map[string]string{}, bodies: map[string][]byte{}}
	entries, err := fs.ReadDir(staticFS, "static")
	if err != nil {
		return a, err
	}
	for _, e := range entries {
		body, err := staticFS.ReadFile("static/" + e.Name())
		if err != nil {
			return a, err
		}
		sum := sha256.Sum256(body)
		ext := path.Ext(e.Name())
		h := strings.TrimSuffix(e.Name(), ext) + "." + hex.EncodeToString(sum[:8]) + ext
		a.hashed[e.Name()] = h
		a.bodies[h] = body
	}
	return a, nil
}

// url returns the cacheable URL of a static file; templates call it as {{static "style.css"}}.
func (a staticAssets) url(name string) (string, error) {
	h, ok := a.hashed[name]
	if !ok {
		return "", fmt.Errorf("unknown static file %q", name)
	}
	return "/static/" + h, nil
}

func (s *server) serveStatic(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	body, ok := s.static.bodies[name]
	if !ok {
		s.notFound(w, r, nil)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
}

// parsePages builds one template per page, each combined with the layout and the shared partials.
func parsePages(funcs template.FuncMap) (map[string]*template.Template, error) {
	names, err := fs.Glob(templatesFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, n := range names {
		if n == "templates/layout.html" || n == "templates/partials.html" {
			continue
		}
		t, err := template.New("").Funcs(funcs).ParseFS(templatesFS, "templates/layout.html", "templates/partials.html", n)
		if err != nil {
			return nil, err
		}
		pages[strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")] = t
	}
	return pages, nil
}

// render writes a full page; it renders into a buffer first so a template error becomes a clean 500.
func (s *server) render(w http.ResponseWriter, r *http.Request, status int, page string, data any) {
	var buf bytes.Buffer
	if err := s.pages[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		s.fail(w, r, fmt.Errorf("render %s: %w", page, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// fail logs err and answers a 500 that reveals nothing: a page for a navigation, « Réessayer » on a
// GET, else plain text (htmx and fetch requests show it as a message). The page is executed here, not
// through render, which calls fail on a template error; a failed execution falls back to the text.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.log.ErrorContext(r.Context(), "internal error", "err", err)
	if r.Context().Err() == nil { // a client gone is not our error
		s.errs.add(s.now(), cmp.Or(r.Pattern, r.Method+" (unmatched)"))
		if c, err := r.Cookie(accountCookie); err == nil && r.Pattern != "" {
			s.lastErrs.add(c.Value, routeError{s.now(), r.Pattern})
		}
	}
	if navigation(r) {
		p := &errorPage{groupRequest: &groupRequest{Notice: "Erreur"}, Title: "Ça n'a pas marché",
			Text: "Une erreur de notre côté\u202f: réessaie dans un moment."}
		if r.Method == http.MethodGet {
			p.Retry = r.URL.RequestURI()
		} else {
			p.Hint = "Reviens à la page précédente pour réessayer."
		}
		p.Report, p.FormFailed = reportURL(r)
		var buf bytes.Buffer
		if s.pages["notfound"].ExecuteTemplate(&buf, "layout", p) == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = buf.WriteTo(w)
			return
		}
	}
	http.Error(w, "Erreur interne, réessaie plus tard.", http.StatusInternalServerError)
}

// navigation reports whether r loads a page in the browser: Sec-Fetch-Mode says so, and where it is
// missing (Safari before 16.4), any request but htmx's.
func navigation(r *http.Request) bool {
	mode := r.Header.Get("Sec-Fetch-Mode")
	return mode == "navigate" || (mode == "" && !isHTMX(r))
}

// The iPhone hint is for a home-screen app, which keeps opening the link it was added from.
// notFoundText is the same for an unknown, rotated or truncated secret and any other unknown path,
// so it reveals nothing; it sends whoever was cut off by a rotation to the operator, not to the members.
const notFoundText = "Si ce lien vient de ton groupe, il a peut-être changé ou été coupé : " +
	"demande le bon lien à la personne qui gère le groupe. Sur iPhone, si tu l'avais ajouté à l'écran d'accueil\u202f: " +
	"supprime l'appli et rajoute-la depuis le nouveau lien."

// notFound answers 404: inside a group (gr != nil), « Concert introuvable » with the group header
// and a way back; for an unknown secret, static file or path, « Page introuvable » and notFoundText.
// htmx, which swaps no 4xx, is told to reload instead (e.g. a concert deleted meanwhile).
func (s *server) notFound(w http.ResponseWriter, r *http.Request, gr *groupRequest) {
	switch {
	case isHTMX(r):
		w.Header().Set("HX-Refresh", "true") // the reload then gets the page
		http.Error(w, "Page introuvable.", http.StatusNotFound)
	case gr == nil:
		s.errorPage(w, r, nil, http.StatusNotFound, "Page introuvable", notFoundText)
	default:
		s.errorPage(w, r, gr, http.StatusNotFound, "Sortie introuvable", "Cette sortie a été supprimée ou n'existe pas.")
	}
}

// errorPage is an error shown as a page (notfound.html): the group header and « Revenir à notre
// liste » when the group is known, else the site's name only.
type errorPage struct {
	*groupRequest
	Title, Text string
	Hint        string // a paragraph of its own, after Text
	Retry       string // the URL « Réessayer » loads again, "" for none
	Report      string // the URL of « Signaler ce problème », "" for none
	FormFailed  bool   // that form's own error: only the contact link is left
}

// errorPage renders title and text as a page with status; gr may be nil.
func (s *server) errorPage(w http.ResponseWriter, r *http.Request, gr *groupRequest, status int, title, text string) {
	if gr == nil {
		gr = &groupRequest{}
	}
	gr.Notice = "Erreur"
	s.render(w, r, status, "notfound", &errorPage{groupRequest: gr, Title: title, Text: text})
}

// contentSecurityPolicy allows only same-origin resources and no inline code;
// htmx complies through its <meta name="htmx-config"> in the layout.
const contentSecurityPolicy = "default-src 'self'; style-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Robots-Tag", "noindex")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// logRequests logs the matched route pattern, never the raw path, so no spelling
// of a URL (//g/…, /./g/…) can put a group secret in the logs; no IP either.
func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// ServeMux sets r.Pattern on this same request; it stays empty when nothing matched.
		s.log.InfoContext(r.Context(), "request", "route", cmp.Or(r.Pattern, r.Method+" (unmatched)"), "status", rec.status)
	})
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		s.log.ErrorContext(r.Context(), "healthz", "err", err)
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok"))
}
