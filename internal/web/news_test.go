package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"concerts/internal/store"
)

const nbsp = "\xc2\xa0" // in « 20 h »

// newDot marks a « Quoi de neuf » item the member wasn't shown yet.
const newDot = `<span class="new-dot" aria-hidden="true"></span><span class="visually-hidden">Nouveau` + "\u202f" + `: </span>`

// newsBlocks lists the blocks of a page part, in order: the artist, then under « Cette semaine » why it is there.
func newsBlocks(body string) []string {
	var items []string
	re := regexp.MustCompile(`<h3>(?:` + regexp.QuoteMeta(newDot) + `)?<a href="[^"]+">([^<]+)</a></h3>\n<p class="meta">.*</p>\n(?:<p class="meta">([^<]+)</p>)?`)
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		item := m[1]
		if m[2] != "" {
			item += ": " + m[2]
		}
		items = append(items, item)
	}
	return items
}

func TestNews(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01 20:00 UTC
	at := func(s string) {
		t.Helper()
		to, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		ts.clock.Advance(to.Sub(ts.clock.Now()))
	}
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	answer := func(b *browser, id, status string) {
		t.Helper()
		b.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {status}, "back": {"list"}})
	}

	// Léa's own concerts, for « Bientôt » once today is 2026-06-09.
	demain := concertValues("Demain", "2026-06-10", "20:00", "La Cigale", "https://billets.example/demain", "")
	demain.Set("sold_out", "1")
	for _, c := range []url.Values{
		concertValues("Ce soir", "2026-06-09", "", "V", "", ""), // 1
		demain, // 2
		concertValues("Dans sept jours", "2026-06-16", "", "V", "https://billets.example/sept", ""), // 3
		concertValues("Dans huit jours", "2026-06-17", "", "V", "", ""),                             // 4
		concertValues("Certain", "2026-06-12", "", "V", "", ""),                                     // 5
	} {
		lea.postRedirect(t, g+"/concerts", c)
	}
	for _, id := range []string{"1", "2", "3", "4"} {
		answer(lea, id, "interested")
	}
	answer(lea, "5", "going")

	at("2026-06-01T22:30:00Z")
	tom.postRedirect(t, g+"/concerts", concertValues("Vieux", "2026-07-01", "", "V", "", "")) // 6: exactly 7 days old at the end
	answer(lea, "6", "going")                                                                 // hers: no news to her
	at("2026-06-01T22:30:01Z")
	pomme := concertValues("Pomme", "2026-07-02", "20:00", "La Cigale", "", "")
	pomme.Set("sold_out", "1")
	tom.postRedirect(t, g+"/concerts", pomme) // 7
	answer(tom, "7", "interested")
	tom.postRedirect(t, g+"/concerts", concertValues("Passé", "2026-06-05", "", "V", "", "")) // 8
	lea.postRedirect(t, g+"/concerts", concertValues("Mien", "2026-07-03", "", "V", "", ""))  // 9: her own
	answer(lea, "7", "going")
	at("2026-06-08T21:30:00Z") // 23:30 in Paris
	answer(tom, "6", "going")
	at("2026-06-08T22:15:00Z")                                                                 // 00:15 in Paris, 2026-06-09
	tom.postRedirect(t, g+"/concerts", concertValues("Récent", "2026-07-04", "", "V", "", "")) // 10
	at("2026-06-08T22:30:00Z")

	resp, body := lea.get(t, g+"/news")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	// The notifications and « Mon agenda » moved to « Réglages ».
	if got := strings.Join(headings(body), " | "); got != "Bientôt | Cette semaine" {
		t.Errorf("headings = %q", got)
	}
	assertLacks(t, body, `id="push"`, `id="agenda"`)
	soon, week, _ := strings.Cut(body, "Cette semaine</h2>")
	_, soon, _ = strings.Cut(soon, "Bientôt</h2>")
	assertContains(t, body, "<h1>Quoi de neuf</h1>", `<link rel="manifest" href="`+g+`/manifest.webmanifest">`)
	if got, want := strings.Join(newsBlocks(soon), " | "), "Demain | Dans sept jours"; got != want {
		t.Errorf("Bientôt = %q, want %q", got, want)
	}
	// Sold out: « Complet », no « Billetterie ». My answers, as on the cards, asking « Tu y vas ? », back here without JS.
	assertContains(t, soon, `<p class="meta">mer. 10 juin · 20`+nbsp+`h, La Cigale <span class="tag">Complet</span></p>`,
		`<p class="meta">mar. 16 juin, V · <a class="tickets" href="https://billets.example/sept" rel="noopener noreferrer">Billetterie<span class="visually-hidden"> pour Dans sept jours</span> ↗</a></p>`,
		`<div class="answer" role="group" aria-labelledby="c2-status-label"><span id="c2-status-label" class="legend">Tu y vas`+"\u202f"+`?</span>`,
		`<input type="hidden" name="back" value="news">`,
		`id="c2-interested" name="status" value="" aria-pressed="true">`, `J&#39;y vais<span class="visually-hidden"> pour Demain</span></button>`,
		`id="c3-going" name="status" value="going" aria-pressed="false">`)
	assertLacks(t, soon, "billets.example/demain", `class="who"`)
	assertContains(t, body, `<p id="answer-status" class="visually-hidden" role="status"></p>`)
	// A block per concert, by its newest event, ending with that event's day; its adder's answer goes unsaid.
	if got, want := strings.Join(newsBlocks(week), " | "), strings.Join([]string{
		"Récent: ajoutée par Tom · aujourd&#39;hui",
		"Vieux: Tom a répondu · hier",
		"Pomme: ajoutée par Tom · mar. 2 juin",
	}, " | "); got != want {
		t.Errorf("Cette semaine = %q, want %q", got, want)
	}
	// The status lines, as on the card: « toi » last, discs included.
	assertContains(t, week, `<p class="meta">jeu. 2 juil. · 20`+nbsp+`h, La Cigale <span class="tag">Complet</span></p>`,
		`Y vont`+"\u202f"+`: Tom, toi</p>`, `Y va`+"\u202f"+`: toi</p>`, `Intéresse`+"\u202f"+`: Tom</p>`, `<span class="disc tone-0 disc-me">`)
	assertLacks(t, week, "<h3>Aujourd")
	assertLacks(t, body, "Rien de neuf", "Passé", "Mien", "new=1")

	// « J'y vais » from « Bientôt »: htmx swaps the buttons alone and says it; without JS, back to « Quoi de neuf ».
	req := lea.postRequest(t, g+"/concerts/3/status", url.Values{"status": {"going"}, "back": {"news"}})
	req.Header.Set("HX-Request", "true")
	_, block := lea.do(t, req)
	assertContains(t, block, `id="c3-going" name="status" value="" aria-pressed="true">`, `<input type="hidden" name="back" value="news">`,
		`<p id="answer-status" data-hx-swap-oob="innerHTML">Dans sept jours`+"\u202f"+`: J&#39;y vais.</p>`)
	assertLacks(t, block, `class="who"`)
	resp, _ = lea.post(t, g+"/concerts/2/status", url.Values{"status": {"going"}, "back": {"news"}})
	if got, want := location(t, resp), g+"/news#soon-title"; got != want {
		t.Errorf("no-JS answer from « Bientôt »: back to %q, want %q", got, want)
	}

	// Nothing in the week: an empty state; « Bientôt » is gone when empty.
	at("2026-06-17T00:00:00Z")
	_, body = lea.get(t, g+"/news")
	assertContains(t, body, `<p class="empty">Rien de neuf cette semaine.</p>`)
	assertLacks(t, body, "Bientôt")
}

// Every member's tickets are listed, mine excepted, before the answer given at the same second.
func TestNewsTickets(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01 20:00 UTC
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	post := func(b *browser, field, value string) {
		t.Helper()
		b.postRedirect(t, g+"/concerts/1/"+field, url.Values{field: {value}, "back": {"list"}})
	}
	lea.postRedirect(t, g+"/concerts", concertValues("Pomme", "2026-07-02", "", "V", "", ""))
	post(lea, "status", "going")
	post(lea, "ticket", "spare2")
	ts.clock.Advance(time.Hour)
	_, body := lea.get(t, g+"/news")
	assertContains(t, body, "Rien de neuf cette semaine.", `data-latest=""`)

	ts.clock.Advance(time.Hour)
	post(tom, "status", "going")
	post(tom, "ticket", "spare1")
	_, body = lea.get(t, g+"/news")
	_, week, _ := strings.Cut(body, "Cette semaine</h2>")
	if got, want := strings.Join(newsBlocks(week), " | "), "Pomme: Tom a des places en trop · aujourd&#39;hui"; got != want {
		t.Errorf("Cette semaine = %q, want %q", got, want)
	}
	assertContains(t, week, `Places en trop`+"\u202f"+`: Tom, toi (2)</p>`)
	assertLacks(t, week, "Léa a")
	assertContains(t, body, `data-latest="2026-06-01T22:00:00Z"`)

	// A ticket on a concert I never answered is listed too, and moves the bell's dot alone.
	lea.postRedirect(t, g+"/concerts", concertValues("Zaz", "2026-07-03", "", "V", "", ""))
	ts.clock.Advance(time.Hour)
	tom.postRedirect(t, g+"/concerts/2/status", url.Values{"status": {"going"}, "back": {"list"}})
	ts.clock.Advance(time.Minute)
	tom.postRedirect(t, g+"/concerts/2/ticket", url.Values{"ticket": {"spare1"}, "back": {"list"}})
	_, body = lea.get(t, g+"/news")
	assertContains(t, body, ">Zaz</a></h3>", "Tom a des places en trop · aujourd&#39;hui", `data-latest="2026-06-01T23:01:00Z"`)
}

// Who acted names each member once, answers grouped; a deleted member's concert leaves the week.
func TestNewsWhy(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	join := func(name string) *browser {
		b := ts.browser(t)
		b.join(t, secret, name)
		return b
	}
	tom, nina, ines, zoe := join("Tom"), join("Nina"), join("Inès"), join("Zoé")
	post := func(b *browser, id, field, value string) {
		t.Helper()
		ts.clock.Advance(time.Minute)
		b.postRedirect(t, g+"/concerts/"+id+"/"+field, url.Values{field: {value}, "back": {"list"}})
	}
	tom.postRedirect(t, g+"/concerts", concertValues("Ajouté", "2026-07-01", "", "V", "", ""))  // 1
	lea.postRedirect(t, g+"/concerts", concertValues("Répondu", "2026-07-02", "", "V", "", "")) // 2
	zoe.postRedirect(t, g+"/concerts", concertValues("Parti", "2026-07-03", "", "V", "", ""))   // 3
	post(nina, "2", "status", "interested")
	post(ines, "2", "status", "going")
	post(nina, "1", "status", "interested")
	post(ines, "1", "status", "going")
	post(ines, "1", "ticket", "spare1")
	if err := ts.store.DeleteMember(t.Context(), 1, "Zoé"); err != nil {
		t.Fatal(err)
	}
	_, body := lea.get(t, g+"/news")
	_, week, _ := strings.Cut(body, "Cette semaine</h2>")
	if got, want := strings.Join(newsBlocks(week), " | "), strings.Join([]string{
		"Ajouté: ajoutée par Tom · Nina a répondu · Inès a des places en trop · aujourd&#39;hui",
		"Répondu: Inès, Nina ont répondu · aujourd&#39;hui",
	}, " | "); got != want {
		t.Errorf("Cette semaine = %q, want %q", got, want)
	}
}

// Others' changes to concerts I answered, the sync's included, whatever my kinds; a deleted one leads to the undo.
func TestNewsChanges(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01 20:00 UTC
	ctx := t.Context()
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	ts.browser(t).join(t, secret, "Tom")
	const group, leaID, tomID = 1, 1, 2
	for _, c := range []url.Values{
		concertValues("Pomme", "2026-07-01", "20:00", "V", "", ""), // 1: going
		concertValues("Zaz", "2026-07-02", "", "V", "", ""),        // 2: interested
		concertValues("Air", "2026-07-03", "", "V", "", ""),        // 3: going, moved by me
		concertValues("Autre", "2026-07-04", "", "V", "", ""),      // 4: unanswered
	} {
		lea.postRedirect(t, g+"/concerts", c)
	}
	for id, status := range map[string]string{"1": "going", "2": "interested", "3": "going"} {
		lea.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {status}, "back": {"list"}})
	}
	move := func(member, id int64) {
		t.Helper()
		ts.clock.Advance(time.Minute)
		c, err := ts.store.Concert(ctx, group, id)
		if err != nil {
			t.Fatal(err)
		}
		c.Time = "22:00"
		if _, err := ts.store.UpdateConcert(ctx, group, member, id, c, "2026-06-01"); err != nil {
			t.Fatal(err)
		}
	}
	move(tomID, 1)
	ts.clock.Advance(time.Minute)
	if err := ts.store.DeleteConcert(ctx, group, tomID, 2); err != nil {
		t.Fatal(err)
	}
	move(leaID, 3)
	move(tomID, 4)
	neuf := store.Concert{Artist: "Neuf", Date: "2026-07-05", Venue: "Salle A"}
	ts.importInto(t, secret, "salle-a", neuf) // 5
	lea.postRedirect(t, g+"/concerts/5/status", url.Values{"status": {"going"}, "back": {"list"}})
	ts.clock.Advance(time.Minute)
	neuf.Date = "2026-07-06"
	ts.importInto(t, secret, "salle-a", neuf)
	air := store.Concert{Artist: "Report", Date: "2026-07-07", Venue: "Salle A"}
	ts.importInto(t, secret, "salle-a", air) // 6
	lea.postRedirect(t, g+"/concerts/6/status", url.Values{"status": {"interested"}, "back": {"list"}})
	ts.clock.Advance(time.Minute)
	air.Date, air.VenueNotice = "2026-07-08", store.Postponed
	ts.importInto(t, secret, "salle-a", air)
	later := store.Concert{Artist: "Date plus tard", Date: "2026-07-09", Venue: "Salle A"} // the new date in a later sync
	ts.importInto(t, secret, "salle-a", later)                                             // 7
	lea.postRedirect(t, g+"/concerts/7/status", url.Values{"status": {"going"}, "back": {"list"}})
	ts.clock.Advance(time.Minute)
	later.VenueNotice = store.Postponed
	ts.importInto(t, secret, "salle-a", later)
	ts.clock.Advance(time.Minute)
	later.Date = "2026-07-10"
	ts.importInto(t, secret, "salle-a", later)

	_, body := lea.get(t, g+"/news")
	_, week, _ := strings.Cut(body, "Cette semaine</h2>")
	if got, want := strings.Join(newsBlocks(week), " | "), strings.Join([]string{
		"Date plus tard: modifiée · reportée · aujourd&#39;hui",
		"Report: reportée · aujourd&#39;hui",
		"Neuf: modifiée · aujourd&#39;hui",
		"Zaz: supprimée par Tom · aujourd&#39;hui",
		"Pomme: modifiée par Tom · aujourd&#39;hui",
	}, " | "); got != want {
		t.Errorf("Cette semaine = %q, want %q", got, want)
	}
	assertContains(t, week, `<h3>`+newDot+`<a href="`+g+`?deleted=2">Zaz</a></h3>`, `<p class="meta">mer. 1 juil. · 22`+nbsp+`h, V</p>`)
	assertContains(t, body, `data-latest="2026-06-01T20:08:00Z"`)
}

func TestNewsAffiche(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	line := func(dot, text string) string {
		return `<p>` + dot + `<a href="` + g + `/listings?new=1">` + text + `</a></p>`
	}
	_, body := b.get(t, g+"/news")
	assertLacks(t, body, "new=1")
	// « Nouveautés des salles suivies » (on « Réglages ») only once a venue is followed.
	_, settings := b.get(t, g+"/settings")
	assertLacks(t, settings, `value="affiche"`)

	// Followed, nothing new yet (a venue's first import only shows it was followed).
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Premier", Date: "2026-07-01", Venue: "Salle A"})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, "Rien de neuf cette semaine.")
	assertLacks(t, body, "new=1")
	_, settings = b.get(t, g+"/settings")
	assertContains(t, settings, `value="affiche"`)

	ts.clock.Advance(24 * time.Hour)
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Neuf", Date: "2026-07-02", Venue: "Salle A"})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, line(newDot, "1 nouvelle sortie à l'affiche cette semaine"))
	assertLacks(t, body, "Rien de neuf")
	// Imported in the same second as that look, after it: still new, as times are whole seconds.
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Neuf 2", Date: "2026-07-03", Venue: "Salle A"})
	_, body = b.get(t, g+"/news")
	assertContains(t, body, line(newDot, "2 nouvelles sorties à l'affiche cette semaine"))
	// Seen a second later: no dot.
	ts.clock.Advance(time.Second)
	_, _ = b.get(t, g+"/news")
	_, body = b.get(t, g+"/news")
	assertContains(t, body, line("", "2 nouvelles sorties à l'affiche cette semaine"))
}

func TestNewsIdentity(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	secret := ts.newGroup(t, "g")
	g := "/g/" + secret
	b := ts.browser(t)
	if resp, _ := b.get(t, g+"/news"); location(t, resp) != g+"?next=/news" {
		t.Errorf("without identity: to %s", resp.Header.Get("Location"))
	}
	if resp, _ := b.post(t, g+"/me", url.Values{"name": {"Léa"}, "next": {"/news"}}); location(t, resp) != g+"/news?account=new" {
		t.Errorf("after joining: to %s", resp.Header.Get("Location"))
	}
	if resp, _ := b.get(t, "/g/"+NewSecret()+"/news"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown secret: %d, want 404", resp.StatusCode)
	}
}

func TestBell(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01 20:00 UTC
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	// The « Quoi de neuf » tab, named by its label: push.js reveals the dot and its hidden « , du nouveau ».
	bell := `<a class="bell" href="` + g + `/news"`
	latest := regexp.MustCompile(`<a class="bell"[^>]* data-latest="([^"]*)"[^>]* data-group="1" data-member="1">`)
	latestOf := func(path string) string {
		t.Helper()
		_, body := lea.get(t, path)
		m := latest.FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("%s: no bell with data-latest", path)
		}
		return m[1]
	}
	if got := latestOf(g); got != "" {
		t.Errorf("empty group: data-latest %q", got)
	}

	// Léa's own concert is no news to her.
	lea.postRedirect(t, g+"/concerts", validConcert())
	if got := latestOf(g); got != "" {
		t.Errorf("own concert: data-latest %q", got)
	}
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	ts.clock.Advance(time.Minute)
	tom.postRedirect(t, g+"/concerts/1/status", url.Values{"status": {"going"}})
	for _, path := range []string{g, g + "/news", g + "/listings"} {
		if got := latestOf(path); got != "2026-06-01T20:01:00Z" {
			t.Errorf("%s: data-latest %q, want Tom's answer", path, got)
		}
	}
	_, news := lea.get(t, g+"/news")
	assertContains(t, news, bell+` aria-current="page"`)
	// push.js stores « seen » only from the current tab: data-up-to must sit on that same link.
	if tag := regexp.MustCompile(regexp.QuoteMeta(bell) + `[^>]*>`).FindString(news); !strings.Contains(tag, ` data-up-to="`) {
		t.Errorf("news tab without data-up-to: %s", tag)
	}

	// A new import newer than the newest event (after the venue's first sync).
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Premier", Date: "2026-07-01", Venue: "Salle A"})
	if got := latestOf(g); got != "2026-06-01T20:01:00Z" {
		t.Errorf("first sync: data-latest %q", got)
	}
	ts.clock.Advance(24 * time.Hour)
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Neuf", Date: "2026-07-02", Venue: "Salle A"})
	if got := latestOf(g); got != "2026-06-02T20:01:00Z" {
		t.Errorf("new import: data-latest %q", got)
	}

	// The tab is on every member page, its dot's data only on the views and « Quoi de neuf »; never for a visitor or
	// a cookie without a member.
	_, card := lea.get(t, ts.concertURL(t, secret, 1))
	assertContains(t, card, bell+`><svg class="icon" aria-hidden="true"><use href="#i-bell"/></svg>Quoi de neuf`+
		`<span class="dot" hidden><span class="visually-hidden">, du nouveau</span></span></a>`)
	visitor := ts.browser(t)
	_, invitation := visitor.get(t, g)
	_, public := visitor.get(t, ts.concertURL(t, secret, 1))
	_, stranger := ts.get(t, ts.concertURL(t, secret, 1))
	for name, body := range map[string]string{"invitation": invitation, "cookie without a member": public, "visitor": stranger} {
		if strings.Contains(body, `class="bell"`) {
			t.Errorf("%s: bell shown", name)
		}
	}
}

// « Quoi de neuf » dots what the member wasn't shown yet, on any device: the server keeps the newest shown.
func TestNewsSeen(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // 2026-06-01 20:00 UTC
	ctx := t.Context()
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	// Each look a second after the last event: what's in the current second stays new.
	look := func(path string) string {
		t.Helper()
		ts.clock.Advance(time.Second)
		_, body := lea.get(t, path)
		return body
	}
	dotted := func(path string) string {
		t.Helper()
		body := look(path)
		var out []string
		for _, m := range regexp.MustCompile(`<h3>`+regexp.QuoteMeta(newDot)+`<a href="[^"]+">([^<]+)</a>`).FindAllStringSubmatch(body, -1) {
			out = append(out, m[1])
		}
		return strings.Join(out, ", ")
	}
	seenOf := func(path string) string {
		t.Helper()
		_, body := lea.get(t, path)
		m := regexp.MustCompile(`<a class="bell"[^>]* data-seen="([^"]*)"`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("%s: no data-seen", path)
		}
		return m[1]
	}
	step := func() { t.Helper(); ts.clock.Advance(time.Minute) }
	answer := func(b *browser, id string) {
		t.Helper()
		step()
		b.postRedirect(t, g+"/concerts/"+id+"/status", url.Values{"status": {"going"}, "back": {"list"}})
	}

	// Nothing yet: nothing stored.
	_, _ = lea.get(t, g+"/news")
	if got := seenOf(g); got != "" {
		t.Errorf("empty week: data-seen %q", got)
	}
	step()
	tom.postRedirect(t, g+"/concerts", concertValues("Un", "2026-07-01", "", "V", "", ""))
	step()
	tom.postRedirect(t, g+"/concerts", concertValues("Deux", "2026-07-02", "", "V", "", ""))

	// A member created since the migration: all new the first time, then nothing, an event at exactly the stored time included.
	if got := dotted(g + "/news"); got != "Deux, Un" {
		t.Errorf("first look: dots on %q", got)
	}
	if got := seenOf(g); got != "2026-06-01T20:02:00Z" {
		t.Errorf("after the first look: data-seen %q", got)
	}
	if got := dotted(g + "/news"); got != "" {
		t.Errorf("second look: dots on %q", got)
	}
	answer(tom, "1")
	if got := dotted(g + "/news"); got != "Un" {
		t.Errorf("after Tom's answer: dots on %q", got)
	}

	// Neither HEAD nor « Nouvelle adresse »'s reload from a tab opened before « Mon agenda » moved to « Réglages »
	// store anything; the latter goes on there.
	answer(tom, "2")
	req, err := http.NewRequest(http.MethodHead, ts.URL+g+"/news", nil)
	if err != nil {
		t.Fatal(err)
	}
	lea.do(t, req)
	if resp, _ := lea.get(t, g+"/news?agenda=new"); resp.StatusCode != http.StatusSeeOther || location(t, resp) != g+"/settings?agenda=new#agenda" {
		t.Errorf("/news?agenda=new: %d to %q, want 303 to %s/settings?agenda=new#agenda", resp.StatusCode, location(t, resp), g)
	}
	if got := dotted(g + "/news"); got != "Deux" {
		t.Errorf("after HEAD and ?agenda: dots on %q", got)
	}

	// Added and changed: one block, one dot.
	step()
	tom.postRedirect(t, g+"/concerts", concertValues("Trois", "2026-07-03", "", "V", "", "")) // 3
	lea.postRedirect(t, g+"/concerts/3/status", url.Values{"status": {"going"}, "back": {"list"}})
	step()
	c, err := ts.store.Concert(ctx, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	c.Time = "21:00"
	if _, err := ts.store.UpdateConcert(ctx, 1, 2, 3, c, "2026-06-01"); err != nil {
		t.Fatal(err)
	}
	body := look(g + "/news")
	if got := strings.Count(body, `class="new-dot"`); got != 1 {
		t.Errorf("added and changed: %d dots, want 1", got)
	}
	assertContains(t, body, "modifiée par Tom · ajoutée par Tom · aujourd&#39;hui")

	// Another group: its own state; new imports alone dot their line and are stored.
	secretB := ts.newGroup(t, "B")
	gb := "/g/" + secretB
	lea.join(t, secretB, "Léa")
	ts.importInto(t, secretB, "salle-a", store.Concert{Artist: "Premier", Date: "2026-07-01", Venue: "Salle A"})
	ts.clock.Advance(24 * time.Hour)
	ts.importInto(t, secretB, "salle-a", store.Concert{Artist: "Neuf", Date: "2026-07-02", Venue: "Salle A"})
	seenA := seenOf(g)
	body = look(gb + "/news")
	assertContains(t, body, `<p>`+newDot+`<a href="`+gb+`/listings?new=1">1 nouvelle sortie`)
	if got := seenOf(gb); got != "2026-06-02T20:06:05Z" {
		t.Errorf("group B after imports: data-seen %q", got)
	}
	assertLacks(t, look(gb+"/news"), `class="new-dot"`)
	// Each member's own: Tom, who never looked, has none.
	_, tomPage := tom.get(t, g)
	assertContains(t, tomPage, `data-seen=""`)
	if got := seenOf(g); got != seenA {
		t.Errorf("group A moved with B: %q, was %q", got, seenA)
	}
}
