package web

import (
	"strings"
	"testing"
)

func TestFooter(t *testing.T) {
	t.Parallel()
	for _, contact := range []string{"", "mailto:dev@example.test", "https://wa.me/33600000000"} {
		t.Run(contact, func(t *testing.T) {
			t.Parallel()
			ts := newTestServerWith(t, Config{BaseURL: "http://example.test", ContactURL: contact})
			b, secret := ts.member(t, "Léa")
			b.postRedirect(t, "/g/"+secret+"/concerts", validConcert())
			_, home := b.get(t, "/g/"+secret)
			assertContains(t, home, `<a href="https://github.com/julien-f/concerts">Code source</a>`)
			assertContains(t, home, `<a href="/g/`+secret+`/feedback?from=list">Une idée, un bug`+nnbsp+`?</a>`)
			// The other way is on the form alone.
			for path, want := range map[string]bool{"/g/" + secret: false, "/g/" + secret + "/feedback": contact != ""} {
				if _, body := b.get(t, path); strings.Contains(body, "écris-nous directement") != want {
					t.Errorf("%s: contact link shown = %v, want %v", path, !want, want)
				}
			}
			_, concert := b.get(t, ts.concertURL(t, secret, 1))
			assertContains(t, concert, `/feedback?from=concert&amp;concert=1">Une idée`, "Une info fausse"+nnbsp+"? Tout le monde peut la corriger.")

			// Strangers see no footer: neither the invitation nor the public concert page.
			stranger := ts.browser(t)
			for _, path := range []string{"/g/" + secret, ts.concertURL(t, secret, 1)} {
				if _, body := stranger.get(t, path); strings.Contains(body, "<footer") {
					t.Errorf("%s without identity: footer shown", path)
				}
			}
		})
	}
}

func TestParseContactURL(t *testing.T) {
	t.Parallel()
	for s, ok := range map[string]bool{
		"":                          true,
		"mailto:dev@example.test":   true,
		"https://wa.me/33600000000": true,
		"mailto:":                   false,
		"https://":                  false,
		"http://wa.me/33600000000":  false,
		"javascript:alert(1)":       false,
		"dev@example.test":          false,
	} {
		if err := parseContactURL(s); (err == nil) != ok {
			t.Errorf("parseContactURL(%q) = %v, want ok %v", s, err, ok)
		}
	}
}
