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
			if got := strings.Contains(home, "Une idée, un bug"); got != (contact != "") {
				t.Errorf("contact link shown = %v, want %v", got, contact != "")
			}
			if contact != "" {
				assertContains(t, home, `<a href="`+contact+`">Une idée, un bug`+"\u202f"+`?</a>`)
			}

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
