package web

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"concerts/internal/store"
)

// TestConcertLifecycle walks add, show, edit, delete and undo as a browser without JS.
func TestConcertLifecycle(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // clock: 2026-06-01
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret

	_, body := b.postRedirect(t, g+"/concerts", concertValues("Fontaines D.C.", "2026-06-13", "20:30", "Zénith Paris", "https://tickets.example/f?a=1&b=2", "2026-06-05"))
	assertContains(t, body, "<!doctype html>", "<title>Sortie ajoutée – ", "Sortie ajoutée\u202f: Fontaines D.C.",
		// The stub shows the date: the meta line keeps it for screen readers only.
		`<time datetime="2026-06-13T20:30"><span class="visually-hidden">sam. 13 juin · </span>20`+"\u00a0h\u00a0"+`30</time> · Zénith Paris`,
		// The share text holds the absolute concert link, %20-encoded.
		"https://wa.me/?text=Fontaines%20D.C.%2C%20sam.%2013%20juin", "http%3A%2F%2Fexample.test"+strings.ReplaceAll(ts.concertURL(t, secret, 1), "/", "%2F"),
		// The same « Partager » as the concert page.
		`data-share-url="http://example.test`+ts.concertURL(t, secret, 1)+`"`, `<script src="/static/share.`)
	assertLacks(t, body, "ajouté par") // the concert page shows it
	_, body = b.get(t, g)
	assertLacks(t, body, "share.js", "Partager")

	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, "<h1>Fontaines D.C.</h1>", "ajoutée par Léa", "sam. 13 juin · 20\u00a0h\u00a030", `href="https://tickets.example/f?a=1&amp;b=2"`, "<dt>Mise en vente</dt>\n<dd><time datetime=\"2026-06-05\">ven. 5 juin</time></dd>", "Modifier",
		`<header class="head">`, // no genre: « Autres », the neutral head
		// The stub, drawn for the eyes; the year only when it is not this one.
		"<span class=\"stub-label\" aria-hidden=\"true\"><span>sam.</span><b>13</b><span>juin</span><span class=\"hour\">20\u00a0h\u00a030</span></span>",
		// « Partager »: WhatsApp without JS, the share sheet's text and link for share.js.
		`href="https://wa.me/?text=Fontaines%20D.C.%2C%20sam.%2013%20juin`,
		"data-share-text=\"Fontaines D.C., sam. 13 juin · 20\u00a0h\u00a030, Zénith Paris\" data-share-url=\"http://example.test"+ts.concertURL(t, secret, 1)+`">`,
		`<script src="/static/share.`)
	// Reading order: « Écouter », who goes and my answers, the facts; who added it beside « Modifier ».
	assertOrder(t, body, `<p class="listen">`, `<div class="statuses">`, `id="c1-going"`, `<div class="facts">`, "Billetterie</a>", "</article>", "ajoutée par Léa", ">Modifier<")

	// The edit form, and its re-rendering after an invalid edit, post back to this concert.
	_, body = b.get(t, g+"/concerts/1/edit")
	assertContains(t, body, "<title>Modifier la sortie", `action="`+g+`/concerts/1"`, `value="Fontaines D.C."`, `value="20:30"`,
		`value="https://tickets.example/f?a=1&amp;b=2"`, `value="2026-06-05"`)
	resp, body := b.post(t, g+"/concerts/1", concertValues(" ", "2026-06-13", "20:30", "Zénith Paris", "", ""))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid edit: status = %d, want 422", resp.StatusCode)
	}
	assertContains(t, body, "<title>Erreur – Modifier la sortie", `action="`+g+`/concerts/1"`, `value="2026-06-13"`, `value="Zénith Paris"`,
		`id="artist" name="artist" type="text" value="" required maxlength="100" placeholder="Artiste, pièce, film, rando…" aria-invalid="true" aria-describedby="artist-error" autofocus`,
		`<p id="artist-error" class="error">Indique ce que c&#39;est (100 caractères au plus).</p>`)

	_, body = b.postRedirect(t, g+"/concerts/1", concertValues("Fontaines D.C.", "2027-01-09", "9:05", "Olympia", "", ""))
	assertContains(t, body, "<title>Sortie modifiée – ", "Modifications enregistrées", "<h1>Fontaines D.C.</h1>",
		"sam. 9 janv. 2027 · 9\u00a0h\u00a005", `datetime="2027-01-09T09:05"`, "Olympia",
		"<span>janv.</span><span>2027</span><span class=\"hour\">9\u00a0h\u00a005</span>",
		`/concerts/1/delete" class="end"><button class="button danger"><svg class="icon" aria-hidden="true"><use href="#i-trash"/></svg>Supprimer la sortie</button>`)
	if strings.Contains(body, "Billetterie") || strings.Contains(body, "Mise en vente") {
		t.Errorf("cleared optional fields still shown:\n%s", body)
	}

	_, body = b.postRedirect(t, g+"/concerts/1/delete", nil)
	assertContains(t, body, "Sortie supprimée pour tout le groupe\u202f: Fontaines D.C.", `/concerts/1/restore"><button class="button secondary">Annuler la suppression</button>`, "Aucune sortie")
	// Another member, from the deletion's notification (/n/<group>?deleted=1), is told who did it.
	tom := ts.browser(t)
	tom.join(t, secret, "Tom")
	_, body = tom.get(t, g+"?deleted=1")
	assertContains(t, body, "<p>Léa a supprimé Fontaines D.C..</p>", `/concerts/1/restore"><button`)
	if resp, _ := b.get(t, g+"/concerts/1"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleted concert page: status = %d, want 404", resp.StatusCode)
	}
	if resp, _ := b.post(t, g+"/concerts/1", concertValues("X", "2027-01-09", "", "V", "", "")); resp.StatusCode != http.StatusNotFound {
		t.Errorf("editing a deleted concert: status = %d, want 404", resp.StatusCode)
	}

	_, body = b.postRedirect(t, g+"/concerts/1/restore", nil)
	assertContains(t, body, "<title>Sortie rétablie – ", "Sortie rétablie\u202f: Fontaines D.C.", `id="c1"`)
	// The banner follows the state: once restored, « Annuler » is gone.
	if _, body = b.get(t, g+"?deleted=1"); strings.Contains(body, "restore") {
		t.Errorf("restored concert still offers « Annuler »")
	}
	if resp, _ := b.post(t, g+"/concerts/1/restore", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("second restore: status = %d, want 404", resp.StatusCode)
	}
}

// TestConcertKnownVenue: « Salle » offers the group's venues, most used first; a venue typed
// otherwise spelled is saved as the group spells it most, on add and on edit.
func TestConcertKnownVenue(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret

	if _, body := b.get(t, g+"/concerts/new"); strings.Contains(body, `<datalist id="venues">`) {
		t.Errorf("empty venue datalist rendered")
	}
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "A", Date: "2026-06-10", Venue: "La Belle Électrique"},
		store.Concert{Artist: "B", Date: "2026-06-11", Venue: "La Belle Électrique"},
		store.Concert{Artist: "C", Date: "2026-06-12", Venue: "L'Olympia"})
	b.postRedirect(t, g+"/concerts", concertValues("Zaz", "2026-06-13", "", "la belle electrique", "", "")) // 4
	b.postRedirect(t, g+"/concerts", concertValues("Nova", "2026-06-14", "", "Ailleurs", "", ""))           // 5
	b.postRedirect(t, g+"/concerts/5", concertValues("Nova", "2026-06-14", "", "L’OLYMPIA", "", ""))
	for id, want := range map[string]string{"4": "<dd>La Belle Électrique</dd>", "5": "<dd>L&#39;Olympia</dd>"} {
		_, body := b.follow(t, g+"/concerts/"+id)
		assertContains(t, body, want)
	}
	_, body := b.get(t, g+"/concerts/new")
	assertContains(t, body, `list="venues"`, `<datalist id="venues"><option value="La Belle Électrique"><option value="L&#39;Olympia"></datalist>`)
}

func TestConcertAddress(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret

	form := concertValues("Zaz", "2026-06-13", "", "L'Olympia", "", "")
	form.Set("address", " 28 bd des Capucines & co, Paris ")
	b.postRedirect(t, g+"/concerts", form)
	_, body := b.follow(t, g+"/concerts/1")
	assertContains(t, body, "<dd>L&#39;Olympia\n<p class=\"meta\">28 bd des Capucines &amp; co, Paris</p>\n<a href=",
		`href="https://www.openstreetmap.org/search?query=L%27Olympia%2C&#43;28&#43;bd&#43;des&#43;Capucines&#43;%26&#43;co%2C&#43;Paris"`)
	_, body = b.get(t, g+"/concerts/1/edit")
	assertContains(t, body, `id="address" name="address" type="text" value="28 bd des Capucines &amp; co, Paris" maxlength="100" autocomplete="off"`)

	b.postRedirect(t, g+"/concerts/1", concertValues("Zaz", "2026-06-13", "", "L'Olympia", "", ""))
	if _, body = b.follow(t, g+"/concerts/1"); strings.Contains(body, "openstreetmap") {
		t.Errorf("map link shown without an address")
	}
}

// Flaky: 1 failure seen (2026-12-06, pre-commit), "http: CloseIdleConnections called"; unverified suspect: browsers share http.DefaultTransport, which every httptest.Server.Close closes.
func TestConcertListenLink(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret

	b.postRedirect(t, g+"/concerts", concertValues("Simon & Garfunkel", "2026-06-13", "", "L'Olympia", "", ""))
	_, body := b.follow(t, g+"/concerts/1")
	assertContains(t, body,
		`href="https://www.youtube.com/results?search_query=Simon&#43;%26&#43;Garfunkel" rel="noopener noreferrer"><svg class="icon" aria-hidden="true"><use href="#i-play"/></svg>Écouter <span class="platform"><span class="visually-hidden">sur </span>YouTube</span></a>`)

	// Several artists: one link each, named; « AC/DC » is not split.
	b.postRedirect(t, g+"/concerts", concertValues("Les Hiboux + AC/DC /  Zaz +", "2026-06-14", "", "L'Olympia", "", ""))
	_, body = b.follow(t, g+"/concerts/2")
	assertContains(t, body,
		`href="https://www.youtube.com/results?search_query=Les&#43;Hiboux" rel="noopener noreferrer"><svg class="icon" aria-hidden="true"><use href="#i-play"/></svg><span class="visually-hidden">Écouter </span>Les Hiboux <span class="platform"><span class="visually-hidden">sur </span>YouTube</span></a>`,
		`href="https://www.youtube.com/results?search_query=AC%2FDC" rel="noopener noreferrer"><svg class="icon" aria-hidden="true"><use href="#i-play"/></svg><span class="visually-hidden">Écouter </span>AC/DC <span class="platform"><span class="visually-hidden">sur </span>YouTube</span></a>`,
		`href="https://www.youtube.com/results?search_query=Zaz" rel="noopener noreferrer"><svg class="icon" aria-hidden="true"><use href="#i-play"/></svg><span class="visually-hidden">Écouter </span>Zaz <span class="platform"><span class="visually-hidden">sur </span>YouTube</span></a>`)
}

func TestConcertDescriptionPrice(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret

	form := concertValues("Zaz", "2026-06-13", "", "L'Olympia", "", "")
	form.Set("price", " 29–32 € ")
	form.Set("description", "Première <b>ligne</b>\r\n\r\n\r\nDeux & trois\r\n  Quatre \r\n")
	b.postRedirect(t, g+"/concerts", form)

	_, body := b.get(t, g)
	assertContains(t, body, `L&#39;Olympia <span class="price">· 29–32 €</span>`)
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, "<dt>Prix</dt>\n<dd>29–32 €</dd>",
		// One paragraph per line: sites separate theirs with a single line feed.
		"<details class=\"about\"><summary>En savoir plus</summary>\n<p>Première &lt;b&gt;ligne&lt;/b&gt;</p>\n<p>Deux &amp; trois</p>\n<p>Quatre</p>\n</details>")
	_, body = b.get(t, g+"/concerts/1/edit")
	assertContains(t, body, `id="price" name="price" type="text" value="29–32 €" maxlength="30"`,
		"<textarea id=\"description\" name=\"description\" rows=\"6\" maxlength=\"2000\">Première &lt;b&gt;ligne&lt;/b&gt;\n\nDeux &amp; trois\nQuatre</textarea>")

	b.postRedirect(t, g+"/concerts/1", concertValues("Zaz", "2026-06-13", "", "L'Olympia", "", ""))
	for path, absent := range map[string]string{g: `class="price"`, g + "/concerts/1": "<dt>Prix</dt>"} {
		if _, body = b.follow(t, path); strings.Contains(body, absent) || strings.Contains(body, `class="about"`) {
			t.Errorf("%s: price or description shown once cleared", path)
		}
	}
	// The clearing edit is in the history, and undoing it brings both back.
	_, body = b.get(t, g+"/concerts/1/history")
	assertContains(t, body, diffLine("Prix", "29–32 €", ""))
	b.postRedirect(t, g+"/concerts/1/revisions/1/revert", nil)
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, "<dt>Prix</dt>\n<dd>29–32 €</dd>", `<details class="about">`)
}

// TestConcertSoldOut: « Complet » is a checkbox of the form, shown as a tag and kept in the history.
func TestConcertSoldOut(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret

	_, body := b.get(t, g+"/concerts/new")
	assertContains(t, body, `<label class="check"><input id="sold_out" name="sold_out" type="checkbox" value="1">Complet <span class="hint">(plus de billets en vente)</span></label>`,
		// The prefill block says what it does, apart from the main form's « Lien de billetterie ».
		`<label for="url">Pré-remplir depuis la billetterie <span class="hint">(facultatif`, `colle le lien de la page d'achat)</span></label>`)
	form := concertValues("Zaz", "2026-06-13", "", "L'Olympia", "", "")
	form.Set("sold_out", "1")
	b.postRedirect(t, g+"/concerts", form)
	b.postRedirect(t, g+"/concerts", concertValues("Air", "2026-06-14", "", "Pleyel", "", ""))
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Importé", Date: "2026-06-15", Venue: "Salle A", Price: "20 €", SoldOut: true})

	tests := []struct {
		name, path string
		want       []string
	}{
		{"card", g, []string{`L&#39;Olympia <span class="tag">Complet</span></p>`}},
		{"affiche card", g + "/listings", []string{`Salle A <span class="price">· 20 €</span> <span class="tag">Complet</span></p>`}},
		{"page without price", g + "/concerts/1", []string{`<dt>Prix</dt>
<dd><span class="tag">Complet</span></dd>`}},
		{"page with a price", g + "/concerts/3", []string{"<dt>Prix</dt>\n<dd>20 € <span class=\"tag\">Complet</span></dd>"}},
		{"form", g + "/concerts/1/edit", []string{`id="sold_out" name="sold_out" type="checkbox" value="1" checked>`}},
	}
	for _, tc := range tests {
		_, body := b.follow(t, tc.path)
		assertContains(t, body, tc.want...)
	}
	if _, body := b.follow(t, g+"/concerts/2"); strings.Contains(body, `class="tag"`) {
		t.Error("a concert not sold out is tagged « Complet »")
	}

	// Unticking it is an edit like any other: in the history, and undone by going back.
	b.postRedirect(t, g+"/concerts/1", concertValues("Zaz", "2026-06-13", "", "L'Olympia", "", ""))
	_, body = b.get(t, g+"/concerts/1/history")
	assertContains(t, body, diffLine("Complet", "oui", "non"))
	b.postRedirect(t, g+"/concerts/1/revisions/1/revert", nil)
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, `<span class="tag">Complet</span>`)
}

// TestConcertGenre: « Genre » is an optional text field, on its own line under the meta line, kept in the history.
func TestConcertGenre(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret

	_, body := b.get(t, g+"/concerts/new")
	assertContains(t, body, `<label for="genre">Genre <span class="hint">(facultatif)</span></label>`+"\n"+
		`<input id="genre" name="genre" type="text" value="" maxlength="60" autocomplete="off" list="genres">`)
	form := concertValues("Zaz", "2026-06-13", "", "L'Olympia", "", "")
	form.Set("price", "29 €")
	form.Set("genre", "  Jazz,   Chanson ")
	b.postRedirect(t, g+"/concerts", form)
	b.postRedirect(t, g+"/concerts", concertValues("Air", "2026-06-14", "", "Pleyel", "", ""))
	ts.importInto(t, secret, "salle-a", store.Concert{Artist: "Importé", Date: "2026-06-15", Venue: "Salle A", Genre: "Électro, DJ set"})

	tests := []struct {
		name, path string
		want       []string
	}{
		{"card", g, []string{`<span class="price">· 29 €</span></p>` + "\n" + `<p class="meta genre">Jazz, Chanson</p>`}},
		{"affiche card, before « annoncé par »", g + "/listings",
			[]string{"Salle A</p>\n<p class=\"meta genre\">Électro, DJ set</p>\n<p class=\"meta announced\">annoncée par"}},
		{"page", g + "/concerts/1", []string{"<dd>29 €</dd>\n<dt>Genre</dt>\n<dd>Jazz, Chanson</dd>"}},
		{"form", g + "/concerts/1/edit", []string{`id="genre" name="genre" type="text" value="Jazz, Chanson" maxlength="60" autocomplete="off" list="genres">`}},
	}
	for _, tc := range tests {
		_, body := b.follow(t, tc.path)
		assertContains(t, body, tc.want...)
	}
	for _, path := range []string{g + "/concerts/2", g} {
		if _, body := b.follow(t, path); strings.Contains(body, `class="meta genre"></p>`) {
			t.Errorf("%s: empty genre line", path)
		}
	}

	form.Set("genre", strings.Repeat("é", 61))
	resp, body := b.post(t, g+"/concerts/1", form)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("61-rune genre: status = %d", resp.StatusCode)
	}
	assertContains(t, body, "Genre invalide (60 caractères au plus).")

	// Clearing it is an edit like any other: in the history, and undone by going back.
	form.Del("genre")
	b.postRedirect(t, g+"/concerts/1", form)
	_, body = b.get(t, g+"/concerts/1/history")
	assertContains(t, body, diffLine("Genre", "Jazz, Chanson", ""))
	b.postRedirect(t, g+"/concerts/1/revisions/1/revert", nil)
	_, body = b.follow(t, g+"/concerts/1")
	assertContains(t, body, "<dt>Genre</dt>\n<dd>Jazz, Chanson</dd>")
}

func TestConcertValidation(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	tests := []struct{ name, field, value string }{
		{"missing artist", "artist", " "},
		{"artist too long", "artist", strings.Repeat("a", 101)},
		{"missing date", "date", ""},
		{"impossible date", "date", "2026-02-30"},
		{"bad time", "time", "25:00"},
		{"missing venue", "venue", ""},
		{"javascript link", "ticket_url", "javascript:alert(1)"},
		{"ftp link", "ticket_url", "ftp://x.example/f"},
		{"relative link", "ticket_url", "/billets"},
		{"link without a host name", "ticket_url", "https://:443/billets"},
		{"look-alike host before a user part", "ticket_url", "https://www.fnac.com@evil.example/billets"},
		{"non-ASCII host", "ticket_url", "https://x.example\u202e/a"},
		{"invalid UTF-8 link", "ticket_url", "https://x.example/\x80\x80"},
		{"address too long", "address", strings.Repeat("a", 101)},
		{"invisible character in address", "address", "1 rue X\u200b"},
		{"bad on-sale date", "on_sale_date", "demain"},
		{"price too long", "price", strings.Repeat("1", 31)},
		{"description too long", "description", strings.Repeat("a", 2001)},
		{"invisible character in description", "description", "Ex\u00ademple"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			form := validConcert()
			form.Set(tt.field, tt.value)
			resp, body := b.post(t, "/g/"+secret+"/concerts", form)
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", resp.StatusCode)
			}
			assertContains(t, body, "<title>Erreur – ", `id="`+tt.field+`-error"`,
				`aria-describedby="`+tt.field+`-error" autofocus`)
		})
	}
	if _, body := b.get(t, "/g/"+secret); !strings.Contains(body, "Aucune sortie") {
		t.Errorf("an invalid form created a concert")
	}
}

// TestConcertFormKeepsInput: an invalid text field comes back as typed, not emptied
// (TestRefreshConcert: and « Relire la billetterie » leaves it alone).
func TestConcertFormKeepsInput(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	long := strings.Repeat("v", 101)
	form := validConcert()
	form.Set("artist", "Foo\u200bBar")
	form.Set("venue", long)
	form.Set("description", "Ex\u00ademple")
	_, body := b.post(t, "/g/"+secret+"/concerts", form)
	assertContains(t, body, `value="Foo`+"\u200b"+`Bar"`, `value="`+long+`"`, ">Ex\u00ademple</textarea>")

	// Invalid UTF-8 comes back replaced, so the page stays valid UTF-8.
	for _, field := range []string{"artist", "time", "ticket_url"} {
		form := validConcert()
		form.Set(field, "ab\xffcd")
		_, body = b.post(t, "/g/"+secret+"/concerts", form)
		if !utf8.ValidString(body) {
			t.Errorf("%s with invalid UTF-8: the page is not valid UTF-8", field)
		}
	}
}

// TestDuplicateConcert: a live concert with the same artist and date asks before adding another.
func TestDuplicateConcert(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // clock: 2026-06-01
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	marc := ts.browser(t)
	marc.join(t, secret, "Marc")
	lea.postRedirect(t, g+"/concerts", concertValues("Fontaines D.C.", "2026-06-13", "20:30", "Zénith Paris", "", ""))

	dup := concertValues("FONTAINES d.c.", "2026-06-13", "21:00", "Zénith", "https://t.example/f", "2026-06-05")
	dup.Set("address", "1 rue X")
	resp, body := marc.post(t, g+"/concerts", dup)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
	assertContains(t, body, "<title>Déjà dans la liste – ", `<p id="duplicate" class="warning">`,
		"Fontaines D.C., sam. 13 juin · 20 h 30, est déjà dans la liste (Zénith Paris, ajoutée par Léa).",
		`ajoutée par Léa).
<a href="`+g+`/concerts/1" aria-describedby="duplicate" autofocus>Voir cette sortie</a>`,
		`name="anyway" value="1" aria-describedby="duplicate">Ajouter quand même</button>`,
		// Every posted field is kept.
		`value="FONTAINES d.c."`, `value="21:00"`, `value="Zénith"`, `value="1 rue X"`, `value="https://t.example/f"`, `value="2026-06-05"`)
	if strings.Contains(body, "Corrige les champs") {
		t.Error("a duplicate is reported as invalid fields")
	}
	// « Enregistrer » stays the default button, so Enter in a field does not add the duplicate.
	if strings.Index(body, ">Enregistrer<") > strings.Index(body, ">Ajouter quand même<") {
		t.Error("« Ajouter quand même » comes before « Enregistrer »")
	}

	invalid := concertValues("Fontaines D.C.", "2026-06-13", "", "", "", "")
	invalid.Set("anyway", "1")
	resp, body = marc.post(t, g+"/concerts", invalid)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, `id="venue-error"`) || strings.Contains(body, `id="duplicate"`) {
		t.Errorf("« Ajouter quand même » with an invalid field: status %d, want 422 with the field error only", resp.StatusCode)
	}
	assertContains(t, body, `<p id="venue-error" class="error">Indique où c&#39;est (100 caractères au plus).</p>`)

	marc.postRedirect(t, g+"/concerts", concertValues("Fontaines D.C.", "2026-06-14", "", "Zénith Paris", "", ""))

	ts.exec(t, "DELETE FROM members WHERE name = 'Léa'")
	_, body = marc.post(t, g+"/concerts", dup)
	assertContains(t, body, "est déjà dans la liste (Zénith Paris).")

	dup.Set("anyway", "1")
	_, body = marc.postRedirect(t, g+"/concerts", dup)
	assertContains(t, body, "Sortie ajoutée : FONTAINES d.c.")
}

func TestConcertAccess(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", validConcert())
	intruder, other := ts.member(t, "Intrus")
	anon := ts.browser(t)

	tests := []struct {
		name   string
		b      *browser
		method string
		path   string
		status int
		to     string // Location of a 303, if checked: a successful write redirects too
	}{
		{"anonymous add form", anon, "GET", g + "/concerts/new", http.StatusSeeOther, g + "?next=/concerts/new"},
		{"anonymous create", anon, "POST", g + "/concerts", http.StatusSeeOther, g},
		{"anonymous edit", anon, "GET", g + "/concerts/1/edit", http.StatusSeeOther, g + "?next=/concerts/1/edit"},
		{"anonymous delete", anon, "POST", g + "/concerts/1/delete", http.StatusSeeOther, g},
		{"anonymous concert page", anon, "GET", g + "/concerts/1", http.StatusSeeOther, ts.concertURL(t, secret, 1)},
		{"other group's delete", intruder, "POST", "/g/" + other + "/concerts/1/delete", http.StatusNotFound, ""},
		{"other group's restore", intruder, "POST", "/g/" + other + "/concerts/1/restore", http.StatusNotFound, ""},
		{"unknown secret", b, "GET", "/g/" + NewSecret() + "/concerts/1", http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var resp *http.Response
			if tt.method == "GET" {
				resp, _ = tt.b.get(t, tt.path)
			} else {
				resp, _ = tt.b.post(t, tt.path, concertValues("B", "2026-07-02", "", "W", "", ""))
			}
			if resp.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.status)
			}
			if got := resp.Header.Get("Location"); tt.to != "" && got != tt.to {
				t.Errorf("Location = %q, want %q", got, tt.to)
			}
		})
	}
	for _, path := range []string{"/concerts", "/concerts/1", "/concerts/1/delete", "/concerts/1/restore"} {
		req := b.postRequest(t, g+path, concertValues("B", "2026-07-02", "", "W", "", ""))
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		if resp, _ := b.do(t, req); resp.StatusCode != http.StatusForbidden {
			t.Errorf("cross-site POST %s: status = %d, want 403", path, resp.StatusCode)
		}
	}
}

// TestPickerReturnsToConcert: a concert link opened without identity leads back to it after picking.
func TestPickerReturnsToConcert(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", validConcert())

	newcomer := ts.browser(t)
	_, body := newcomer.follow(t, g+"/concerts/1")
	assertContains(t, body, `href="`+g+`?next=/concerts/1"`, "Choisis ton nom")
	if strings.Contains(body, "Modifier") {
		t.Errorf("edit offered without identity")
	}
	_, body = newcomer.get(t, g+"?next=/concerts/1")
	assertContains(t, body, `name="next" value="/concerts/1"`)

	resp, _ := newcomer.post(t, g+"/join", url.Values{"name": {"Sam"}, "next": {"/concerts/1"}})
	if loc := resp.Header.Get("Location"); loc != g+"/concerts/1?account=new" {
		t.Fatalf("Location = %q, want the concert page", loc)
	}
	// Tapping an unclaimed name returns there too.
	for i, next := range []string{"/concerts/new", "/concerts/1/edit"} {
		m := ts.addMember(t, secret, fmt.Sprint("Libre", i))
		resp, _ := ts.browser(t).post(t, g+"/join", url.Values{"member_id": {fmt.Sprint(m.ID)}, "next": {next}})
		if loc := resp.Header.Get("Location"); loc != g+next+"?account=new" {
			t.Errorf("next %q: Location = %q, want %q", next, loc, g+next+"?account=new")
		}
	}
	for i, next := range []string{"//evil.example", "/concerts/1/../../x", "https://evil.example", "/concerts/1x", "/concerts/1/delete"} {
		resp, _ := ts.browser(t).post(t, g+"/join", url.Values{"name": {fmt.Sprint("Sam", i)}, "next": {next}})
		if loc := resp.Header.Get("Location"); loc != g+"?account=new" {
			t.Errorf("next %q: Location = %q, want %q", next, loc, g)
		}
	}
}

// TestOpenGraph: a link previewer never has the identity cookie, so the group link gives it
// the invitation and a concert link the public card; both carry preview tags, escaped.
func TestOpenGraph(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", concertValues(`Les "Rita" <Mitsouko>`, "2026-06-13", "20:30", "Zénith", "", ""))
	c := ts.concertURL(t, secret, 1)
	common := []string{
		`<meta property="og:image:width" content="1200">`,
		`<meta name="twitter:card" content="summary_large_image">`,
	}
	image := regexp.MustCompile(`<meta property="og:image" content="http://example\.test/static/og\.[0-9a-f]{16}\.png">`)
	previewer := ts.browser(t)

	for _, tt := range []struct {
		name string
		get  func() (*http.Response, string)
		want []string
	}{
		{"concert link", func() (*http.Response, string) { return previewer.get(t, c) }, []string{
			`<meta property="og:site_name" content="Sorties">`,
			`<link rel="canonical" href="http://example.test` + c + `">`,
			`<meta property="og:title" content="Les &#34;Rita&#34; &lt;Mitsouko&gt;">`,
			"<meta property=\"og:description\" content=\"sam. 13 juin · 20\u00a0h\u00a030 · Zénith\">",
			`<meta property="og:url" content="http://example.test` + c + `">`,
		}},
		{"group link", func() (*http.Response, string) { return previewer.get(t, g) }, []string{
			`<meta property="og:site_name" content="Sorties · g">`,
			`<meta property="og:title" content="g">`,
			"<meta property=\"og:description\" content=\"Qui va à quelle sortie\u202f? Ouvre le lien pour rejoindre le groupe.\">",
			`<meta property="og:url" content="http://example.test` + g + `">`,
		}},
		{"invitation after an error", func() (*http.Response, string) {
			return previewer.post(t, g+"/join", url.Values{"name": {""}})
		}, []string{`<meta property="og:site_name" content="Sorties · g">`, `<meta property="og:title" content="g">`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, body := tt.get()
			assertContains(t, body, append(tt.want, common...)...)
			if !image.MatchString(body) {
				t.Errorf("no absolute og:image")
			}
			head := body[:strings.Index(body, "</head>")]
			if strings.Contains(head, "Léa") {
				t.Errorf("a first name reaches the preview tags:\n%s", head)
			}
		})
	}
	if _, home := b.get(t, g); strings.Contains(home, "og:") {
		t.Errorf("the list page carries preview tags")
	}
}

// TestUpcomingLimit: only upcoming concerts count, as of the clock's Paris date.
func TestUpcomingLimit(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t) // clock: 2026-06-01
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", concertValues("Past", "2026-05-31", "", "V", "", "")) // id 1
	ts.fillUpcoming(t)
	for name, path := range map[string]string{"create": g + "/concerts", "edit into the future": g + "/concerts/1"} {
		resp, body := b.post(t, path, validConcert())
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("%s at the limit: status = %d, want 422", name, resp.StatusCode)
		}
		assertContains(t, body, "<h1>Groupe complet</h1>", "Le groupe a atteint 500 sorties à venir : supprimes-en d&#39;abord.",
			`<a class="button block" href="`+g+`">Revenir à notre liste</a>`)
	}
	if resp, _ := b.post(t, g+"/concerts", concertValues("Past", "2026-05-30", "", "V", "", "")); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("past create at the limit: status = %d, want 303", resp.StatusCode)
	}
	ts.clock.Advance(24 * time.Hour) // the 500 concerts of 2026-06-01 are now past
	if resp, _ := b.post(t, g+"/concerts", validConcert()); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create the next day: status = %d, want 303", resp.StatusCode)
	}
}

// TestTicketHeadFamily: the concert page and the public page open on the genre family's head, neutral for « Autres ».
func TestTicketHeadFamily(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	v := concertValues("Jazzman", "2026-07-01", "", "V", "", "")
	v.Set("genre", "Jazz, Techno")
	lea.postRedirect(t, g+"/concerts", v)
	lea.postRedirect(t, g+"/concerts", concertValues("Sans genre", "2026-07-02", "", "V", "", ""))
	outsider := ts.browser(t)
	for _, tc := range []struct {
		id   int64
		want string
	}{{1, `<header class="head fam-jazz">`}, {2, `<header class="head">`}} {
		_, body := lea.follow(t, fmt.Sprintf("%s/concerts/%d", g, tc.id))
		assertContains(t, body, tc.want)
		_, body = outsider.get(t, ts.concertURL(t, secret, tc.id))
		assertContains(t, body, tc.want)
	}
}

// The add form folds its optional fields still empty under « Plus de détails », before « Enregistrer »,
// but « Heure » and the ticket link; a value prefilled or typed, or a field with an error, stays out.
// A failed read and the edit form fold nothing. « Enregistrer » is the form's only filled button.
func TestFormFolds(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	site, _ := ticketSite(t)
	b, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	b.postRedirect(t, g+"/concerts", validConcert())
	folded, keep := `<details class="more-fields">`, `<input type="hidden" name="fold" value="1">`
	summary := func(names string) string {
		return "<summary><span>Plus de détails <span class=\"hint\">(facultatif\u202f: " + names + ")</span></span></summary>"
	}
	back := func(v url.Values) string {
		ts.clock.Advance(10 * time.Second) // past the add rate limit
		v.Set("fold", "1")
		_, body := b.post(t, g+"/concerts", v)
		return body
	}
	priced := concertValues("A", "2026-07-01", "", "V", "", "nope")
	priced.Set("price", "10 €")
	dup := concertValues("A", "2026-07-01", "", "V", "", "")
	_, blank := b.get(t, g+"/concerts/new")
	_, prefilled := b.get(t, g+"/concerts/new?url="+url.QueryEscape(site.URL+"/dice.html"))
	_, failed := b.get(t, g+"/concerts/new?url="+url.QueryEscape(site.URL+"/blocked"))
	_, edit := b.get(t, g+"/concerts/1/edit")

	for _, tc := range []struct {
		name, body string
		order      []string // nil: nothing folded
		filled     int      // exact class="button" or "button block" attributes
	}{
		{"blank", blank, []string{`id="artist"`, `id="date"`, `id="time"`, `id="venue"`, `id="ticket_url"`, folded,
			summary("adresse, prix, genre, complet, mise en vente, description"),
			`id="address"`, `id="price"`, `id="genre"`, `id="sold_out"`, `id="on_sale_date"`, `id="description"`, "</details>", keep, ">Enregistrer<"}, 1},
		{"prefilled", prefilled, []string{`id="artist"`, `id="date"`, `id="time"`, `id="venue"`, `id="address"`, `id="ticket_url"`, `id="price"`, `id="genre"`, folded,
			summary("complet, mise en vente, description"), `id="sold_out"`, `id="on_sale_date"`, `id="description"`, "</details>", keep, ">Enregistrer<"}, 1},
		// Back with an error: the field in error, with autofocus, and the typed price out of the fold, which stays closed.
		{"error in a folded field", back(priced), []string{`id="time"`, `id="price"`, `id="on_sale_date"`, `aria-invalid="true"`, "autofocus", folded,
			summary("adresse, genre, complet, description"), `id="address"`, `id="description"`, "</details>", keep}, 1},
		{"duplicate", back(dup), []string{`id="ticket_url"`, folded, keep, ">Enregistrer<", ">Ajouter quand même<"}, 1},
		{"failed read", failed, nil, 1},
		{"edit", edit, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.order == nil {
				assertLacks(t, tc.body, folded, `name="fold"`)
			} else {
				assertOrder(t, tc.body, tc.order...)
				assertLacks(t, tc.body, `open>`)
			}
			if n := strings.Count(tc.body, `class="button"`) + strings.Count(tc.body, `class="button block"`); n != tc.filled {
				t.Errorf("%d filled buttons, want %d", n, tc.filled)
			}
		})
	}
}

// TestPastConcertBack: a past concert's back link opens every past card, as the 30 newest alone may not hold it.
func TestPastConcertBack(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	lea, secret := ts.member(t, "Léa")
	g := "/g/" + secret
	lea.postRedirect(t, g+"/concerts", validConcert())
	_, body := lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `<a class="back" href="`+g+`#c1">← Notre liste</a>`)
	ts.clock.Advance(60 * 24 * time.Hour)
	_, body = lea.follow(t, g+"/concerts/1")
	assertContains(t, body, `<a class="back" href="`+g+`?past=all#c1">← Notre liste</a>`)
}
