package web

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestCatalogueOffByDefault(t *testing.T) {
	t.Parallel()
	ts := newTestServer(t)
	for _, path := range []string{"/catalog", "/catalog/error"} {
		resp, body := ts.get(t, path)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", path, resp.StatusCode)
		}
		assertContains(t, body, "Page introuvable")
	}
}

// TestCatalogue: /catalog shows every :root name with its sample, and every class and attribute
// each component section of style.css styles.
func TestCatalogue(t *testing.T) {
	t.Parallel()
	ts := newTestServerWith(t, Config{BaseURL: "http://example.test", Catalogue: true})
	resp, body := ts.get(t, "/catalog")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200:\n%s", resp.StatusCode, body)
	}
	// The venue sample links within the page: the demo serves no /catalog/listings.
	for _, m := range regexp.MustCompile(`href="/catalog/listings[^"]*"`).FindAllString(body, -1) {
		t.Errorf("link to a page the demo doesn't serve: %s", m)
	}
	// The French paths are gone, unredirected: demo only, never published.
	for _, path := range []string{"/catalogue", "/catalogue/erreur"} {
		if resp, old := ts.get(t, path); resp.StatusCode != http.StatusNotFound || !strings.Contains(old, "Page introuvable") {
			t.Errorf("%s: status %d, want the 404 page", path, resp.StatusCode)
		}
	}
	b, err := os.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	samples, err := os.ReadFile("static/catalogue.css")
	if err != nil {
		t.Fatal(err)
	}

	root := css[strings.Index(css, ":root {"):]
	root = root[:strings.Index(root, "\n}")]
	for _, m := range regexp.MustCompile(`(--[\w-]+):`).FindAllStringSubmatch(root, -1) {
		assertContains(t, body, "<code>"+m[1]+"</code>")
		if !strings.Contains(string(samples), ".v-"+m[1][2:]+" {") {
			t.Errorf("catalogue.css lacks .v-%s", m[1][2:])
		}
	}

	sections := componentSections(css)
	if len(sections) != 14 {
		t.Fatalf("%d component sections, want 14", len(sections))
	}
	classes := map[string]bool{}
	for _, m := range regexp.MustCompile(`class="([^"]*)"`).FindAllStringSubmatch(body, -1) {
		for _, c := range strings.Fields(m[1]) {
			classes[c] = true
		}
	}
	for name, sel := range sections {
		for _, m := range regexp.MustCompile(`\.([a-zA-Z][\w-]*)`).FindAllStringSubmatch(sel, -1) {
			if !classes[m[1]] && !strings.HasPrefix(m[1], "htmx-") { // htmx sets its classes while a request runs
				t.Errorf("%s: no element of class %s on /catalog", name, m[1])
			}
		}
		for _, m := range regexp.MustCompile(`\[([\w-]+)(?:(\*?=)"([^"]*)")?\]`).FindAllStringSubmatch(sel, -1) {
			var re string
			switch m[2] {
			case "":
				re = `\s` + m[1] + `[\s=>]`
			case "=":
				re = `\s` + m[1] + `="` + regexp.QuoteMeta(m[3]) + `"`
			default:
				re = `\s` + m[1] + `="[^"]*` + regexp.QuoteMeta(m[3])
			}
			if !regexp.MustCompile(re).MatchString(body) {
				t.Errorf("%s: nothing matches %s on /catalog", name, m[0])
			}
		}
		if strings.Contains(sel, ":disabled") && !regexp.MustCompile(`\sdisabled[\s>]`).MatchString(body) {
			t.Errorf("%s: no disabled control on /catalog", name)
		}
	}
}

// componentSections maps each "/* Component: name */" of css to the selectors of the rules that follow it, up to
// the next one or "/* Components end */".
func componentSections(css string) map[string]string {
	css = css[:strings.Index(css, "/* Components end */")]
	parts := strings.Split(css, "/* Component: ")[1:]
	sections := map[string]string{}
	for _, p := range parts {
		name, rules, _ := strings.Cut(p, " */")
		rules = styleComment.ReplaceAllString(rules, "")
		var sel strings.Builder
		start := 0
		for i, c := range rules {
			switch c {
			case '{':
				if prelude := strings.TrimSpace(rules[start:i]); !strings.HasPrefix(prelude, "@") {
					sel.WriteString(prelude + "\n")
				}
				start = i + 1
			case '}', ';':
				start = i + 1
			}
		}
		sections[name] = sel.String()
	}
	return sections
}
