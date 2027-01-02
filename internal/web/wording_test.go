package web

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// The app speaks of outings (« sortie »), not concerts, and is named « Sorties »: what a member
// reads must not say « concert » but in genre values and the og image's alt, nor keep the
// masculine forms that went with it.
var (
	concertWord      = regexp.MustCompile(`(?i)\bconcerts?\b`)
	masculineWording = regexp.MustCompile(`\bPassés\b|\b(ajouté|annoncé|modifié) par\b`)
	wordingAllowed   = strings.NewReplacer("Ciné concert", "", "Ciné-concert", "", "Récit-concert", "", "Un ticket de concert", "",
		"Plus annoncé par la salle", "") // the tag: the venue's words, like « Annulé »
	// Attributes a member reads or hears; value but on hidden inputs.
	readAttrs = map[string]bool{"alt": true, "title": true, "aria-label": true, "placeholder": true, "content": true, "value": true}
)

// checkWording fails t when the HTML page body, served for path, says « concert » to a member
// (text, and the attributes read or heard), or keeps a masculine leftover of the old wording.
func checkWording(t *testing.T, path, body string) {
	t.Helper()
	var read []string
	z := html.NewTokenizer(strings.NewReader(body))
	skip := 0 // inside <script> or <style>
	for {
		switch z.Next() {
		case html.ErrorToken:
			for _, s := range read {
				if s = wordingAllowed.Replace(s); concertWord.MatchString(s) || masculineWording.MatchString(s) {
					t.Errorf("%s says %q", path, strings.TrimSpace(s))
				}
			}
			return
		case html.TextToken:
			if skip == 0 {
				read = append(read, string(z.Text()))
			}
		case html.EndTagToken:
			if n, _ := z.TagName(); string(n) == "script" || string(n) == "style" {
				skip--
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data == "script" || tok.Data == "style" {
				skip++
			}
			hidden := false
			for _, a := range tok.Attr {
				hidden = hidden || a.Key == "type" && a.Val == "hidden"
			}
			for _, a := range tok.Attr {
				// URLs (og:url, og:image) and hidden fields (back=concert) are not read.
				if readAttrs[a.Key] && (a.Key != "value" || !hidden) && !strings.HasPrefix(a.Val, "http") && !strings.HasPrefix(a.Val, "/") {
					read = append(read, a.Val)
				}
			}
		}
	}
}

// TestPushMessagesNameNoApp: an installed iPhone app keeps its old name until added again, so
// push.js's settings paths never name the app (« Réglages → Notifications → … »).
func TestPushMessagesNameNoApp(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("static/push.js")
	if err != nil {
		t.Fatal(err)
	}
	if m := regexp.MustCompile(`→\s*(Sorties|Concerts)\b`).Find(b); m != nil {
		t.Errorf("push.js names the app: %q", m)
	}
}
