package web

import (
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"concerts/internal/store"
)

// TestHelpPage: « Comment ça marche » states where the member is, feature by feature.
func TestHelpPage(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	_, settings := lea.get(t, g+"/settings")
	assertContains(t, settings, `<h2>Aide</h2>`+"\n"+`<p><a class="button secondary block" href="`+g+`/help">Comment ça marche</a></p>`)

	// New: nothing on yet, one device.
	_, body := lea.get(t, g+"/help")
	assertContains(t, body, "<title>Comment ça marche · g · Sorties</title>", "<h1>Comment ça marche</h1>",
		`<a href="`+g+`/help">Comment ça marche</a>`, // the footer
		`<p class="in-browser"><strong>Tu lis ceci dans le navigateur.</strong></p>`,
		// The install steps need the group's manifest, as on « Réglages ».
		`<link rel="manifest" href="`+g+`/manifest.webmanifest">`)
	assertContains(t, body, `<a class="button secondary" href="`+g+`/search">Chercher une sortie</a>`)
	// push.js, on every member page, takes #push for « Réglages »' notifications box.
	assertLacks(t, body, `id="push"`)
	if got := strings.Join(headings(body), " | "); got != "Les écrans | Installer l'appli | Répondre | Chercher une sortie | Être prévenu | Mon agenda | Places en trop | Donner son avis | Ajouter une sortie | Partager | Autres appareils | Une idée, un bug"+nnbsp+"?" {
		t.Errorf("headings = %q", got)
	}
	// The group has no « À l'affiche »: no word of it.
	assertLacks(t, body, `/listings"`)
	assertOrder(t, body, "<strong>Pas encore de réponse à une sortie à venir.</strong>", "<strong>Pas encore activées.</strong>",
		"<strong>Pas encore d'adresse d'agenda.</strong>", "<strong>Aucune sortie n'attend ton avis.</strong>",
		"<strong>Tu utilises l'appli sur 1 appareil.</strong>")

	// One upcoming answer; three past « J'y vais », one rated, and a past « Ça m'intéresse »: two wait for a rating.
	lea.postRedirect(t, g+"/concerts", validConcert())
	for _, date := range []string{"2026-05-01", "2026-05-02", "2026-05-03", "2026-05-04"} {
		lea.postRedirect(t, g+"/concerts", concertValues("Passé "+date, date, "", "V", "", ""))
	}
	for id, status := range map[string]string{"1": "going", "2": "going", "3": "going", "4": "going", "5": "interested"} {
		lea.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {status}})
	}
	lea.postRedirect(t, g+"/concerts/4/rating", url.Values{"rating": {"loved"}, "back": {"mine"}})
	// A calendar feed; a second device, subscribed to notifications, this one not.
	lea.postRedirect(t, g+"/agenda", nil)
	phone := ts.browser(t)
	if resp, _ := phone.typeCode(t, secret, lea.newCode(t, secret)); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("code on the phone: status = %d", resp.StatusCode)
	}
	if resp, body := phone.post(t, g+"/push", subscription(t, "https://fcm.googleapis.com/fcm/send/phone")); resp.StatusCode != http.StatusOK {
		t.Fatalf("subscribe the phone: status = %d; body:\n%s", resp.StatusCode, body)
	}
	_, body = lea.get(t, g+"/help")
	assertOrder(t, body, "<strong>Tu as répondu à 1 sortie à venir.</strong>", "<strong>Activées sur 1 appareil.</strong>",
		"<strong>Ton adresse d'agenda est créée.</strong>", "<strong>2 sorties passées attendent ton avis.</strong>",
		"<strong>Tu utilises l'appli sur 2 appareils.</strong>")

	// Without identity: the invitation.
	if resp, _ := ts.browser(t).get(t, g+"/help"); location(t, resp) != g {
		t.Errorf("without identity: Location = %q, want %q", location(t, resp), g)
	}
}

// TestHelpEntries: the welcome banner leads to the page and to installing, the empty « Mes sorties » to the page.
func TestHelpEntries(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	_, body := lea.get(t, g+"?"+welcomeQuery)
	assertContains(t, body, `<a class="button secondary" href="`+g+`/help">Comment ça marche</a>`,
		`<a class="button secondary" href="`+g+`/help#install">Installer l'appli</a>`)
	_, body = lea.get(t, g+"/mine")
	assertContains(t, body, `apparaîtra ici. <a href="`+g+`/help">Comment ça marche</a></p>`)
}

var (
	mainPart    = regexp.MustCompile(`(?s)<main>.*</main>`)
	hrefAttr    = regexp.MustCompile(`href="([^"]*)"`)
	quotedLabel = regexp.MustCompile("«\u202f([^»]+?)\u202f»")
	// The phones' own menus, which the app has no copy of.
	phoneLabels = map[string]bool{"Sur l'écran d'accueil": true, "Installer": true, "Ajouter à l'écran d'accueil": true}
)

// TestHelpLinks keeps « Comment ça marche » true: every link of its content leads within the group (200, or a
// redirect there) to an existing target, and every label it quotes is one the app shows: an element's whole text in
// another template, or a whole string in the package's Go code (button labels).
func TestHelpLinks(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Annoncé", Date: "2026-07-01", Venue: "Salle A"})
	_, body := lea.get(t, g+"/help")
	assertContains(t, body, `<a href="`+g+`/listings">À l'affiche</a>`)
	links := hrefAttr.FindAllStringSubmatch(mainPart.FindString(body), -1)
	if len(links) < 2*len(headings(body)) {
		t.Fatalf("%d links, want at least two per section", len(links))
	}
	// Every heading links to itself, for a long press's « Copier le lien ».
	if n, want := strings.Count(body, `<a class="self" href="#`), len(headings(body)); n != want {
		t.Errorf("%d headings link to themselves, want all %d", n, want)
	}
	// The table of contents: every section, in order.
	_, toc, _ := strings.Cut(body, `aria-label="Sommaire">`)
	toc, _, _ = strings.Cut(toc, "</div>")
	var entries []string
	for _, m := range regexp.MustCompile(`<a href="#\w+">([^<]*)</a>`).FindAllStringSubmatch(toc, -1) {
		entries = append(entries, m[1])
	}
	if !slices.Equal(entries, headings(body)) {
		t.Errorf("table of contents = %q, want the headings %q", entries, headings(body))
	}
	for _, m := range links {
		u, err := url.Parse(html.UnescapeString(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		if u.Path == "" { // a heading's link to itself, or the table of contents'
			if !strings.Contains(body, `id="`+u.Fragment+`"><a class="self" href="#`+u.Fragment+`">`) {
				t.Errorf("%s: no heading of the page links to itself there", u)
			}
			continue
		}
		resp, target := lea.get(t, u.RequestURI())
		switch {
		case resp.StatusCode == http.StatusOK:
		case resp.StatusCode >= 300 && resp.StatusCode < 400 && strings.HasPrefix(resp.Header.Get("Location"), g):
			continue
		default:
			t.Errorf("%s: status %d, Location %q", u, resp.StatusCode, resp.Header.Get("Location"))
			continue
		}
		if u.Fragment != "" && !strings.Contains(target, `id="`+u.Fragment+`"`) {
			t.Errorf("%s: no element #%s there", u, u.Fragment)
		}
	}

	src, err := os.ReadFile("templates/help.html")
	if err != nil {
		t.Fatal(err)
	}
	var others strings.Builder
	for _, pattern := range []string{"templates/*.html", "*.go"} {
		names, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if n == "templates/help.html" || strings.HasSuffix(n, "_test.go") {
				continue
			}
			b, err := os.ReadFile(n)
			if err != nil {
				t.Fatal(err)
			}
			others.Write(b)
		}
	}
	labels := quotedLabel.FindAllStringSubmatch(string(src), -1)
	if len(labels) == 0 {
		t.Fatal("no quoted label found: the pattern is out of step with the template")
	}
	for _, m := range labels {
		l := m[1]
		if !phoneLabels[l] && !strings.Contains(others.String(), ">"+l+"<") && !strings.Contains(others.String(), `"`+l+`"`) {
			t.Errorf("« %s » is no label of the app", l)
		}
	}
}
