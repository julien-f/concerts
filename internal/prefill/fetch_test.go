package prefill

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestPublic(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]bool{
		"93.184.215.14": true, "2606:4700::1": true,
		"127.0.0.1": false, "::1": false, "::ffff:127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false,
		"192.168.1.1": false, "169.254.169.254": false, "fe80::1": false, "fd00::1": false, "100.64.0.1": false,
		"0.0.0.0": false, "0.1.2.3": false, "224.0.0.1": false, "255.255.255.255": false, "198.18.0.1": false,
		"64:ff9b::7f00:1": false, "2002:7f00:1::": false, "2001:0:7f00:1::": false, "::": false,
		"::7f00:1": false, "::a00:1": false, "::ffff:0:7f00:1": false, "fec0::1": false, "100::1": false,
		"2001:10::1": false, "2001:20::1": false, "5f00::1": false, "3fff::1": false,
	} {
		if got := public(netip.MustParseAddr(addr)); got != want {
			t.Errorf("public(%s) = %v, want %v", addr, got, want)
		}
	}
}

func TestDialControl(t *testing.T) {
	t.Parallel()
	for addr, ok := range map[string]bool{
		"93.184.215.14:443": true, "[2606:4700::1]:80": true,
		"93.184.215.14:22": false, "93.184.215.14:8080": false, "127.0.0.1:443": false, "[::ffff:10.0.0.1]:80": false,
	} {
		if err := dialControl("tcp", addr, nil); (err == nil) != ok {
			t.Errorf("dialControl(%s) = %v, want ok %v", addr, err, ok)
		}
	}
}

func TestCheckRedirect(t *testing.T) {
	t.Parallel()
	req := func(u string) *http.Request { pu, _ := url.Parse(u); return &http.Request{URL: pu} }
	via := []*http.Request{req("https://a.example")}
	if err := checkRedirect(req("https://b.example"), via); err != nil {
		t.Errorf("one https redirect: %v", err)
	}
	if err := checkRedirect(req("ftp://b.example"), via); err == nil {
		t.Error("redirect to ftp accepted")
	}
	// via holds the first request, then one per redirect followed.
	if err := checkRedirect(req("https://b.example"), append(via, via[0], via[0])); err != nil {
		t.Errorf("third redirect: %v", err)
	}
	if err := checkRedirect(req("https://b.example"), append(via, via[0], via[0], via[0])); err == nil {
		t.Error("fourth redirect accepted")
	}
	if err := checkRedirect(req("https://www.shotgun.live/events/x"), via); !errors.Is(err, ErrUnreadable) {
		t.Errorf("redirect to Shotgun: %v, want ErrUnreadable", err)
	}
}

// TestNewClientChecksDial: the real client runs dialControl (here refusing the test server's
// port; TestDialControl covers the addresses).
func TestNewClientChecksDial(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret")) }))
	t.Cleanup(srv.Close)
	_, _, err := Fetch(context.Background(), NewClient(), srv.URL+"/g/SECRET?token=T", now)
	if err == nil || !strings.Contains(err.Error(), "refusing to dial") {
		t.Fatalf("Fetch(%s) err = %v, want a refused dial", srv.URL, err)
	}
	// The error goes to logs: the host only, never the path or query.
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "token") {
		t.Errorf("error leaks the URL: %v", err)
	}
}

func TestFetch(t *testing.T) {
	t.Parallel()
	dice, err := os.ReadFile("testdata/dice.html")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
			t.Errorf("request carries Cookie or Referer: %v", r.Header)
		}
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(dice)
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(dice)
		default:
			http.Error(w, "blocked", http.StatusForbidden)
		}
	}))
	t.Cleanup(srv.Close)
	// A plain client: the dial checks are TestNewClientChecksDial's job.
	res, _, err := Fetch(context.Background(), srv.Client(), srv.URL+"/page", now)
	if err != nil || res.Artist != "Les Hiboux + Nova Test" || res.Date != "2026-11-27" {
		t.Fatalf("Fetch = %+v, %v", res, err)
	}
	for _, path := range []string{"/json", "/challenge"} {
		if _, _, err := Fetch(context.Background(), srv.Client(), srv.URL+path, now); err == nil {
			t.Errorf("Fetch(%s): want an error", path)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestFetchFinalHost: the site rule is chosen by the page actually read, after redirects.
func TestFetchFinalHost(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("testdata/lilyade.html")
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(""))}
		switch r.URL.Host {
		case "a.example":
			resp.StatusCode = http.StatusFound
			resp.Header.Set("Location", "https://WWW.Lilyade.fr:443/evenements/x/")
		case "WWW.Lilyade.fr:443":
			resp.Header.Set("Content-Type", "text/html; charset=UTF-8")
			resp.Body = io.NopCloser(bytes.NewReader(page))
		default:
			resp.StatusCode = http.StatusNotFound
		}
		return resp, nil
	})}
	res, _, err := Fetch(context.Background(), client, "https://a.example/x", now)
	if err != nil || res.Date != "2026-12-05" || res.Venue != "L'Exemple" {
		t.Fatalf("Fetch = %+v, %v; want the lilyade.fr rule applied", res, err)
	}
}

// TestFetchHop: a La Belle Électrique venue page is read through the billetterie it links to,
// kept only from that host and with a date; else the venue page's result, with the reason.
func TestFetchHop(t *testing.T) {
	t.Parallel()
	venue, ticket := fixture(t, "belle-electrique-site.html"), fixture(t, "belle-electrique.html")
	const agenda = "https://billetterie.la-belle-electrique.com/agenda/747-Les-Hiboux?session=747"
	venueOnly := Result{Artist: "Les Hiboux + Nova Test", Date: "2026-11-28", Time: "20:00", Price: "27–32 €",
		Description: "Les Hiboux\nUne musique hybride."}
	tests := []struct {
		name    string
		serve   func(w http.ResponseWriter, r *http.Request) // the billetterie
		want    Result
		wantHop string // in the hop error, "" for none
	}{
		{"billetterie read", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.String() != agenda {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(ticket))
		}, Result{Artist: "Collectif Exemple : Soirée Test", Date: "2027-04-23", Time: "20:00",
			Venue: "La Salle Électrique Exemple", Address: "12, esplanade Exemple, 38000 Grenoble", Price: "26–29 €",
			Description: "Nova Test\nUne soirée, cinq figures du collectif.\nL'une d’elles chante. Elle revient avec un album. LivePuis un bis.", TicketURL: agenda}, "no event id or token"},
		{"billetterie missing", http.NotFound, venueOnly, "status 404"},
		{"no date there", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<title>Billetterie</title>")) },
			venueOnly, "no event date"},
		{"redirected off the pinned host", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/agenda", http.StatusFound)
		}, venueOnly, "redirected to evil.example"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "text/html")
				switch r.URL.Host {
				case "www.la-belle-electrique.com":
					_, _ = w.Write([]byte(venue))
				case "billetterie.la-belle-electrique.com":
					tt.serve(w, r)
				default: // evil.example serves the billetterie page, to be refused anyway
					_, _ = w.Write([]byte(ticket))
				}
				resp := w.Result()
				resp.Request = r
				return resp, nil
			})}
			res, hopErr, err := Fetch(context.Background(), client, "https://www.la-belle-electrique.com/fr/agenda/les-hiboux", now)
			if err != nil || !reflect.DeepEqual(res, tt.want) {
				t.Fatalf("Fetch = %+v, %v\nwant    %+v", res, err, tt.want)
			}
			switch {
			case tt.wantHop == "" && hopErr != nil:
				t.Errorf("hop error: %v", hopErr)
			case tt.wantHop != "" && (hopErr == nil || !strings.Contains(hopErr.Error(), tt.wantHop)):
				t.Errorf("hop error = %v, want %q", hopErr, tt.wantHop)
			case hopErr != nil && strings.Contains(hopErr.Error(), "session"):
				t.Errorf("hop error leaks the URL: %v", hopErr)
			}
		})
	}
}

// TestHop: the ticketing page wins field by field, the venue page fills its gaps, and the
// rebuilt link stays, listening links of both pages kept once each, the venue page's first; a page off the pinned host or without a date is refused.
func TestHop(t *testing.T) {
	t.Parallel()
	const link = "https://billetterie.example/agenda/1-x?session=1"
	page := Result{Artist: "Venue Artist", Date: "2027-01-01", Time: "20:00", Price: "10 €", Genre: "Rock", TicketURL: link,
		Listen: []Link{{"https://a.bandcamp.com/", false}}, SoldOut: new(true)}
	ticket := Result{Artist: "Ticket Artist", Date: "2027-01-02", Description: "Texte.", OnSaleDate: "2026-12-01",
		Listen: []Link{{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", true}, {"https://a.bandcamp.com/", false}}}
	got, err := Hop(page, ticket, "Billetterie.Example")
	want := Result{Artist: "Ticket Artist", Date: "2027-01-02", Time: "20:00", Price: "10 €", Genre: "Rock",
		Description: "Texte.", OnSaleDate: "2026-12-01", TicketURL: link,
		Listen: []Link{{"https://a.bandcamp.com/", false}, {"https://www.youtube.com/watch?v=dQw4w9WgXcQ", true}}, SoldOut: new(true)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Hop = %+v, %v\nwant  %+v", got, err, want)
	}
	ticket.SoldOut, want.SoldOut = new(false), new(false) // the ticketing page's wins
	if got, err = Hop(page, ticket, "billetterie.example"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Hop = %+v, %v\nwant  %+v", got, err, want)
	}
	if _, err := Hop(page, ticket, "evil.example"); err == nil || !strings.Contains(err.Error(), "redirected to evil.example") {
		t.Errorf("Hop off the pinned host: %v", err)
	}
	ticket.Date = ""
	if _, err := Hop(page, ticket, "billetterie.example"); err == nil {
		t.Error("Hop without a date: no error")
	}
}

// TestFetchHopLaSource: a La Source page hops to its billetterie (the same software as La Belle's).
func TestFetchHopLaSource(t *testing.T) {
	t.Parallel()
	venue, ticket := fixture(t, "lasource.html"), fixture(t, "belle-electrique.html")
	const agenda = "https://billetterie.lasource-fontaine.fr/agenda/1-NOVA-TEST?session=1"
	client := &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.String() {
		case "https://lasource-fontaine.fr/event/nova-test/":
			_, _ = w.Write([]byte(venue))
		case agenda:
			_, _ = w.Write([]byte(ticket))
		default:
			http.NotFound(w, r)
		}
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})}
	res, _, err := Fetch(context.Background(), client, "https://lasource-fontaine.fr/event/nova-test/", now)
	if err != nil || res.Date != "2027-04-23" || res.TicketURL != agenda {
		t.Fatalf("Fetch = %+v, %v; want the billetterie's event and link", res, err)
	}
}

// TestFetchHopFaceB: a concert at La Belle Électrique's second hall keeps it past the hop, whose
// billetterie names the house; the page trimmed from a live one (2027-01-02).
func TestFetchHopFaceB(t *testing.T) {
	t.Parallel()
	const page = `<title>Release Party • Holy Bones • La Face B</title><h1>Release Party • Holy Bones • La Face B</h1><p class="date-xl mt-0">05.03.27 / 20h</p>
		<p>La Face B - Rock</p><p class="h4">13 € - 16 € - 18 €</p>
		<a href="https://billetterie.la-belle-electrique.com/share/event/880-Release-Party"><span>Billetterie</span></a>
		<h2 class="lg:mb-10">Où ?</h2><address><h4 class="mb-2">La Face B</h4><p class="body my-0">42 Bd Clemenceau, 38100 Grenoble</p></address>`
	ticket := fixture(t, "belle-electrique.html")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "text/html")
		body := page
		if r.URL.Host == "billetterie.la-belle-electrique.com" {
			body = ticket
		}
		_, _ = w.Write([]byte(body))
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})}
	res, _, err := Fetch(context.Background(), client, "https://www.la-belle-electrique.com/fr/agenda/la-face-b-holy-bones", now)
	if err != nil || res.Price != "26–29 €" || res.Artist != "Holy Bones" || res.Venue != FaceB || res.Address != FaceBAddress {
		t.Fatalf("Fetch = %+v, %v; want the billetterie's price, Holy Bones at La Face B", res, err)
	}
}

// TestFetchHopListen: after the hop, the venue page's listening links come first, then the
// billetterie's new ones; one on both pages is kept once.
func TestFetchHopListen(t *testing.T) {
	t.Parallel()
	links := func(page string, hrefs ...string) string {
		var b strings.Builder
		for _, h := range hrefs {
			b.WriteString(`<a href="` + h + `">x</a>`)
		}
		return strings.Replace(page, "</body>", b.String()+"</body>", 1)
	}
	venue := links(fixture(t, "lasource-listen.html"), "https://soundcloud.com/novatest")
	ticket := links(fixture(t, "belle-electrique.html"), "https://soundcloud.com/novatest", "https://www.youtube.com/@billetterie")
	const agenda = "https://billetterie.lasource-fontaine.fr/agenda/1-NOVA-TEST?session=1"
	client := &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.String() {
		case "https://lasource-fontaine.fr/event/nova-test/":
			_, _ = w.Write([]byte(venue))
		case agenda:
			_, _ = w.Write([]byte(ticket))
		default:
			http.NotFound(w, r)
		}
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})}
	res, _, err := Fetch(context.Background(), client, "https://lasource-fontaine.fr/event/nova-test/", now)
	want := []Link{{"https://www.youtube.com/channel/UCexe3iro9fSnuZLjsX4TNfw", false}, {"https://www.youtube.com/watch?v=TDZJEh6wxd8", true},
		{"https://soundcloud.com/novatest", false}, {"https://www.youtube.com/@billetterie", false}}
	if err != nil || res.TicketURL != agenda || !reflect.DeepEqual(res.Listen, want) {
		t.Fatalf("Fetch = %+v, %v\nwant Listen %v", res.Listen, err, want)
	}
}

func TestUnreadable(t *testing.T) {
	t.Parallel()
	for u, want := range map[string]bool{
		"https://shotgun.live/fr/events/x": true, "https://www.shotgun.live/events/x": true, "http://shotgun.live/": true,
		"https://SHOTGUN.LIVE./events/x": true, "https://shotgun.live:443/events/x": true,
		"https://shotgun.live.example/events/x": false, "https://evil-shotgun.live/": false, "https://example.com/shotgun.live": false,
		"ftp://shotgun.live/": false, "//shotgun.live/events/x": false, "": false,
		"https://www.helloasso.com/associations/x/evenements/y": true,
	} {
		if got := Unreadable(u); got != want {
			t.Errorf("Unreadable(%q) = %v, want %v", u, got, want)
		}
	}
}

// countingClient serves pages by host and counts the requests per host.
func countingClient(pages map[string]string, requests map[string]int) *http.Client {
	var mu sync.Mutex
	return &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		requests[r.URL.Host]++
		mu.Unlock()
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "text/html")
		if body, ok := pages[r.URL.Host]; ok {
			_, _ = w.Write([]byte(body))
		} else {
			http.NotFound(w, r)
		}
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})}
}

// TestFetchUnreadable: a pasted Shotgun link is never requested; a venue page naming one gives
// its result with that link, no hop.
func TestFetchUnreadable(t *testing.T) {
	t.Parallel()
	requests := map[string]int{}
	client := countingClient(map[string]string{"shotgun.live": fixture(t, "olympia.html"),
		"www.amperage.fr": fixture(t, "amperage.html")}, requests)
	_, hopErr, err := Fetch(context.Background(), client, "https://shotgun.live/fr/events/x?token=1", now)
	if !errors.Is(err, ErrUnreadable) || hopErr != nil || len(requests) != 0 {
		t.Fatalf("Fetch = %v, %v, requests %v; want ErrUnreadable and none", hopErr, err, requests)
	}
	if strings.Contains(err.Error(), "token") {
		t.Errorf("error leaks the URL: %v", err)
	}
	// A short link redirecting to Shotgun: the redirect is not followed.
	short := &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "short.example" {
			t.Errorf("requested %s", r.URL.Host)
		}
		w := httptest.NewRecorder()
		http.Redirect(w, r, "https://shotgun.live/events/x", http.StatusMovedPermanently)
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})}
	if _, _, err := Fetch(context.Background(), short, "https://short.example/x", now); !errors.Is(err, ErrUnreadable) {
		t.Errorf("Fetch via a redirect = %v, want ErrUnreadable", err)
	}
	res, hopErr, err := Fetch(context.Background(), client, "https://www.amperage.fr/evenements/nova-test-8/", now)
	if err != nil || hopErr != nil || res.TicketURL != "https://shotgun.live/events/nova-test-8" || res.Price != "5–10 €" ||
		requests["shotgun.live"] != 0 || requests["www.amperage.fr"] != 1 {
		t.Fatalf("Fetch = %+v, %v, %v, requests %v", res, hopErr, err, requests)
	}
}

// TestFetchNoHop: a page naming a billetterie off hopHosts (AgendaTrad, which anyone publishes
// on) gives its own result with that link: no request to it.
func TestFetchNoHop(t *testing.T) {
	t.Parallel()
	requests := map[string]int{}
	client := countingClient(map[string]string{"agendatrad.org": fixture(t, "agendatrad.html"),
		"billetterie.example": fixture(t, "olympia.html")}, requests)
	res, hopErr, err := Fetch(context.Background(), client, "https://agendatrad.org/e_2026-12/bal-exemple.x1", now)
	if err != nil || hopErr != nil || res.TicketURL != "https://billetterie.example/bal-exemple-ri1.html" || res.Venue != "Salle Exemple" ||
		requests["billetterie.example"] != 0 || requests["agendatrad.org"] != 1 {
		t.Fatalf("Fetch = %+v, %v, %v, requests %v", res, hopErr, err, requests)
	}
}

// TestFetchResale: a sold-out venue page naming Reelax gives its own result with that link, no hop.
func TestFetchResale(t *testing.T) {
	t.Parallel()
	requests := map[string]int{}
	client := countingClient(map[string]string{"www.la-belle-electrique.com": fixture(t, "belle-electrique-sold-out.html")}, requests)
	res, hopErr, err := Fetch(context.Background(), client, "https://www.la-belle-electrique.com/fr/agenda/les-hiboux", now)
	if err != nil || hopErr != nil || res.TicketURL != "https://reelax-tickets.com/e/n/les-hiboux-la-belle-electrique" ||
		res.Description == "" || len(requests) != 1 {
		t.Fatalf("Fetch = %+v, %v, %v, requests %v", res, hopErr, err, requests)
	}
	if _, _, err := Fetch(context.Background(), client, "https://reelax-tickets.com/e/n/x", now); !errors.Is(err, ErrResale) || len(requests) != 1 {
		t.Errorf("Fetch of a Reelax link = %v, requests %v; want ErrResale and none", err, requests)
	}
	// A billetterie sending to Reelax once sold out: the redirect is not followed.
	redirecting := &http.Client{CheckRedirect: checkRedirect, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "billetterie.example" {
			t.Errorf("requested %s", r.URL.Host)
		}
		w := httptest.NewRecorder()
		http.Redirect(w, r, "https://reelax-tickets.com/e/n/x", http.StatusFound)
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})}
	if _, _, err := Fetch(context.Background(), redirecting, "https://billetterie.example/x", now); !errors.Is(err, ErrResale) {
		t.Errorf("Fetch via a redirect = %v, want ErrResale", err)
	}
}
