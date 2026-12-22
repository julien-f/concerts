package web

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"concerts/internal/store"
)

// tab is the tab bar's link to href, labelled label with its icon, current or not; not « Quoi de neuf »'s.
func tab(href, label string, current bool) string {
	icon := map[string]string{"Notre liste": "list", "À l'affiche": "calendar", "Mes sorties": "going"}[label]
	attr := ""
	if current {
		attr = ` aria-current="page"`
	}
	return `<a href="` + href + `"` + attr + `><svg class="icon" aria-hidden="true"><use href="#i-` + icon + `"/></svg>` + label + `</a>`
}

var currentTab = regexp.MustCompile(`<a [^>]*aria-current="page"[^>]*><svg[^>]*><use[^>]*/></svg>([^<]+)`)

// tabBar returns the page's tab bars and the labels of their current tabs.
func tabBar(body string) (bars []string, current []string) {
	for _, s := range strings.Split(body, `<nav class="tabbar" aria-label="Sections">`)[1:] {
		nav, _, _ := strings.Cut(s, "</nav>")
		bars = append(bars, nav)
		for _, m := range currentTab.FindAllStringSubmatch(nav, -1) {
			current = append(current, m[1])
		}
	}
	return bars, current
}

// TestTabBar: one tab bar on member pages, its current tab the view's; none on forms, the code and sign-out pages,
// nor for visitors. « À l'affiche » only where it has something, on every page.
func TestTabBar(t *testing.T) {
	t.Parallel()
	for _, affiche := range []bool{false, true} {
		ts := newTestServer(t) // concert 1 in each
		lea, secret := ts.member(t, "Léa")
		g := "/g/" + secret
		lea.postRedirect(t, g+"/concerts", validConcert())
		if affiche {
			ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Importé", Date: "2026-07-02", Venue: "Salle A"})
		}
		c := ts.concertURL(t, secret, 1)
		_, code := lea.post(t, g+"/device/code", nil)
		refresh := lea.postRequest(t, g+"/concerts/1/refresh", validConcert())
		refresh.Header.Set("HX-Request", "true")
		_, refreshed := lea.do(t, refresh)
		visitor := ts.browser(t)
		_, invitation := visitor.get(t, g)
		_, public := visitor.get(t, c)

		pages := []struct {
			name, path, current string // current: "" for no current tab
			bars                int
		}{
			{"list", g, "Notre liste", 1},
			{"mine", g + "/mine", "Mes sorties", 1},
			{"news", g + "/news", "Quoi de neuf", 1},
			{"concert page", c, "", 1},
			{"history", g + "/concerts/1/history", "", 1},
			{"settings", g + "/settings", "", 1},
			{"in-group 404", g + "/concerts/99", "", 1},
			{"new form", g + "/concerts/new", "", 0},
			{"edit form", g + "/concerts/1/edit", "", 0},
			{"sign-out", g + "/device/sign-out", "", 0},
		}
		if affiche {
			pages = append(pages, struct {
				name, path, current string
				bars                int
			}{"listings", g + "/listings", "À l'affiche", 1})
		}
		bodies := map[string]string{"code page": code, "form refresh (htmx)": refreshed, "invitation": invitation, "public page": public}
		for _, p := range pages {
			_, bodies[p.name] = lea.follow(t, p.path)
		}
		for _, p := range pages {
			bars, current := tabBar(bodies[p.name])
			if len(bars) != p.bars {
				t.Errorf("affiche %v, %s: %d tab bars, want %d", affiche, p.name, len(bars), p.bars)
				continue
			}
			if strings.Join(current, "|") != p.current {
				t.Errorf("affiche %v, %s: current tabs %q, want %q", affiche, p.name, current, p.current)
			}
			if len(bars) == 1 && strings.Contains(bars[0], g+`/listings"`) != affiche {
				t.Errorf("affiche %v, %s: « À l'affiche » tab shown %v", affiche, p.name, !affiche)
			}
		}
		for _, name := range []string{"code page", "form refresh (htmx)", "invitation", "public page"} {
			if bars, _ := tabBar(bodies[name]); len(bars) != 0 {
				t.Errorf("affiche %v, %s: %d tab bars, want none", affiche, name, len(bars))
			}
		}
		assertContains(t, bodies["form refresh (htmx)"], `<main>`) // the refresh did render the form
	}

	// The 500 page, a table gone.
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	ts.exec(t, "DROP TABLE statuses")
	resp, body := lea.get(t, "/g/"+secret)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", resp.StatusCode)
	}
	if bars, _ := tabBar(body); len(bars) != 0 {
		t.Errorf("500 page: %d tab bars", len(bars))
	}
}

// TestHeader: the magnifier, « + » and the gear, named by their labels; the magnifier and the gear current on their page; the member's name gone from
// the header, still first on « Réglages ».
func TestHeader(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	add := `<a class="add-top" href="` + g + `/concerts/new" aria-label="Ajouter une sortie"><svg`
	search := `<a class="search" href="` + g + `/search" aria-label="Chercher une sortie"`
	gear := `<a class="gear" href="` + g + `/settings" aria-label="Réglages"`
	header := func(path string) string {
		t.Helper()
		_, body := lea.get(t, path)
		_, h, _ := strings.Cut(body, `<header class="top">`)
		h, _, _ = strings.Cut(h, "</header>")
		return h
	}
	list := header(g)
	assertOrder(t, list, search+`><svg`, add, gear+`><svg`)
	assertContains(t, header(g+"/search"), search+` aria-current="page"><svg`, add, gear+`><svg`)
	assertLacks(t, list, "Léa", "aria-current")
	assertContains(t, header(g+"/settings"), add, gear+` aria-current="page"><svg`)
	_, settings := lea.get(t, g+"/settings")
	assertOrder(t, settings, "<h1>Réglages</h1>", "tu es Léa", "<h2")
}

// TestEmptyAdd: the empty « Notre liste » and « Mes sorties » name « Ajouter une sortie », for whoever wouldn't guess
// the header's « + »; a list with outings leaves it to the « + ».
func TestEmptyAdd(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	button := `<p><a class="button" href="` + g + `/concerts/new">+ Ajouter une sortie</a></p>`
	for _, path := range []string{g, g + "/mine"} {
		_, body := lea.get(t, path)
		assertContains(t, body, `<p class="empty">`, button)
	}
	lea.postRedirect(t, g+"/concerts", validConcert())
	_, body := lea.get(t, g)
	assertLacks(t, body, button)
	_, body = lea.get(t, g+"/mine")
	assertContains(t, body, "Touche «\u202fJ'y vais\u202f»", button)
}
