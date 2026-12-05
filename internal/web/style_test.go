package web

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestStyleClasses: style.css colours every family familyClass can return and every tone a roster gives,
// in light and dark mode (verify-ui checks their contrast).
func TestStyleClasses(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	var want []string
	for _, f := range families {
		if f.Key == otherFamily {
			continue
		}
		want = append(want, ".fam-"+f.Key+" {")
		for _, v := range []string{"bg", "tint"} {
			if n := strings.Count(css, fmt.Sprintf("--fam-%s-%s:", f.Key, v)); n != 2 {
				t.Errorf("--fam-%s-%s defined %d times, want 2 (light and dark)", f.Key, v, n)
			}
		}
	}
	for i := range tones {
		want = append(want, fmt.Sprintf(".tone-%d {", i))
		if n := strings.Count(css, fmt.Sprintf("--tone-%d:", i)); n != 2 {
			t.Errorf("--tone-%d defined %d times, want 2 (light and dark)", i, n)
		}
	}
	assertContains(t, css, want...)
}

// styleFiles are the stylesheets held to the named values of style.css's :root.
var styleFiles = []string{"style.css", "catalogue.css"}

// TestStyleLiterals: outside :root, lengths and colours come from named values, unless a line says
// /* literal: why */; every var() is defined and every custom property used.
func TestStyleLiterals(t *testing.T) {
	t.Parallel()
	var files []styleFile
	for _, name := range styleFiles {
		b, err := os.ReadFile("static/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, styleFile{name, string(b)})
	}
	for _, p := range checkStyles(files...) {
		t.Error(p)
	}
}

func TestCheckStyles(t *testing.T) {
	t.Parallel()
	const root = ":root { --a: 1rem; --c: #fff; }\n"
	for _, tt := range []struct{ name, css, want string }{
		{"named", root + "p { margin: var(--a); color: var(--c); }", ""},
		{"rem", root + "p { margin: var(--a) 0.6rem; color: var(--c); }", `t.css:2: literal "0.6rem" in margin`},
		{"em", root + "p { margin: var(--a) 1.1em; color: var(--c); }", `t.css:2: literal "1.1em" in margin`},
		{"cqi", root + "p { width: 50cqi; margin: var(--a); color: var(--c); }", `t.css:2: literal "50cqi" in width`},
		{"vmin", root + "p { width: 5vmin; margin: var(--a); color: var(--c); }", `t.css:2: literal "5vmin" in width`},
		{"ex", root + "p { width: 2ex; margin: var(--a); color: var(--c); }", `t.css:2: literal "2ex" in width`},
		{"pt", root + "p { width: 9pt; margin: var(--a); color: var(--c); }", `t.css:2: literal "9pt" in width`},
		{"11px", root + "p { width: 11px; margin: var(--a); color: var(--c); }", `t.css:2: literal "11px" in width`},
		{"4px", root + "p { border: 4px solid var(--c); margin: var(--a); }", `t.css:2: literal "4px" in border`},
		{"strokes", root + "p { border: 1px solid var(--c); margin: -2px var(--a); outline-offset: 1.5px; }", ""},
		{"zero", root + "p { margin: 0.0rem var(--a); color: var(--c); }", ""},
		{"other units", root + "p { margin: var(--a); color: var(--c); transition: 0.2s; rotate: 45deg; grid-template-columns: 1fr 2fr; opacity: 0.5; width: 50%; }", ""},
		{"hex", root + "p { margin: var(--a); background: var(--c); color: #abc; }", `t.css:2: literal "#abc" in color`},
		{"rgb", root + "p { margin: var(--a); background: var(--c); color: rgb(0 0 0); }", `t.css:2: literal "rgb(" in color`},
		{"oklch", root + "p { margin: var(--a); background: var(--c); color: oklch(50% 0.1 30); }", `t.css:2: literal "oklch(" in color`},
		{"white", root + "p { margin: var(--a); background: var(--c); color: White; }", `t.css:2: literal "White" in color`},
		{"system colours", root + "p { margin: var(--a); color: var(--c); border-color: Highlight; background: transparent; fill: currentColor; }", ""},
		{"selectors, names, urls, strings", root + "#id p { white-space: nowrap; margin: var(--a); color: var(--c); mask: url(#x2px); content: \"2px\"; }", ""},
		{"nested in @media", root + "@media (width >= 48rem) {\n  p { margin: 2rem; color: var(--c); padding: var(--a); }\n}", `t.css:3: literal "2rem" in margin`},
		{"dark :root in @media", root + "@media (prefers-color-scheme: dark) {\n  :root { --c: #000; --a: 2rem; }\n}\np { margin: var(--a); color: var(--c); }", ""},
		{"line after a comment", root + "/* one\n   two\n   three */\np { margin: 3rem; color: var(--c); padding: var(--a); }", `t.css:5: literal "3rem" in margin`},
		{"literal: exempts its line", root + "p { margin: 3rem; color: var(--c); padding: var(--a); } /* literal: why */", ""},
		{"literal: on another line", root + "/* literal: why */\np { margin: 3rem; color: var(--c); padding: var(--a); }", `t.css:3: literal "3rem" in margin`},
		{"unused local", root + "p { --tone: var(--c); margin: var(--a); }", "t.css:2: --tone defined but unused"},
		{"block left open", root + "@media (width >= 48rem) {\n  p { margin: var(--a); color: var(--c); }\n", "t.css: 1 block(s) left open"},
		{"undefined fallback", root + "p { margin: var(--a); color: var(--x, var(--c)); }", "t.css:2: var(--x) undefined"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := strings.Join(checkStyles(styleFile{"t.css", tt.css}), "\n")
			if got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

type styleFile struct{ name, css string }

var (
	styleComment   = regexp.MustCompile(`(?s)/\*.*?\*/`)
	styleString    = regexp.MustCompile(`"[^"\n]*"|'[^'\n]*'|url\([^)]*\)`)
	styleColour    = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch|oklab|lab|lch|color)\(|\b(?:white|black)\b`)
	styleNumber    = regexp.MustCompile(`(?i)(?:^|[^\w.#-])(-?(?:\d+\.?\d*|\.\d+)([a-z%]*))`)
	styleVar       = regexp.MustCompile(`var\(\s*(--[\w-]+)`)
	styleNotLength = map[string]bool{"": true, "%": true, "s": true, "ms": true, "deg": true, "rad": true, "grad": true,
		"turn": true, "fr": true, "dpi": true, "dpcm": true, "dppx": true, "x": true}
)

// checkStyles returns the guard's problems in files, as "file:line: what". Custom properties are pooled across
// files: a name defined in one may be used in another.
func checkStyles(files ...styleFile) []string {
	var problems []string
	type site struct {
		file string
		line int
	}
	defined, used := map[string]site{}, map[string]site{}
	for _, f := range files {
		// Comments become blanks with their newlines, so offsets and lines stay right.
		exempt := map[int]bool{}
		css := styleComment.ReplaceAllStringFunc(f.css, blank)
		for _, m := range styleComment.FindAllStringIndex(f.css, -1) {
			if strings.Contains(f.css[m[0]:m[1]], "literal:") {
				exempt[1+strings.Count(f.css[:m[1]], "\n")] = true
			}
		}
		css = styleString.ReplaceAllStringFunc(css, blank)
		lineAt := func(off int) int { return 1 + strings.Count(css[:off], "\n") }

		// Each block is "root", "rule" or "at" (holds rules); declarations are read in the first two.
		var stack []string
		start := 0
		for i := 0; i < len(css); i++ {
			c := css[i]
			if c != '{' && c != '}' && c != ';' {
				continue
			}
			text := css[start:i]
			top := ""
			if len(stack) > 0 {
				top = stack[len(stack)-1]
			}
			switch {
			case c == '{':
				kind := "rule"
				if p := strings.TrimSpace(text); strings.HasPrefix(p, "@") {
					kind = "at"
				} else if p == ":root" || top == "root" {
					kind = "root"
				}
				stack = append(stack, kind)
			case top == "rule" || top == "root":
				colon := strings.IndexByte(text, ':')
				if colon < 0 {
					break
				}
				prop := strings.TrimSpace(text[:colon])
				value, off := text[colon+1:], start+colon+1
				if strings.HasPrefix(prop, "--") {
					if _, ok := defined[prop]; !ok {
						defined[prop] = site{f.name, lineAt(start + strings.Index(text, prop))}
					}
				}
				for _, m := range styleVar.FindAllStringSubmatchIndex(value, -1) {
					if name := value[m[2]:m[3]]; used[name] == (site{}) {
						used[name] = site{f.name, lineAt(off + m[2])}
					}
				}
				if top == "rule" {
					problems = append(problems, checkValue(f.name, prop, value, off, lineAt, exempt)...)
				}
			}
			if c == '}' && len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			start = i + 1
		}
		if len(stack) > 0 { // a block left open swallows every rule after it
			problems = append(problems, fmt.Sprintf("%s: %d block(s) left open", f.name, len(stack)))
		}
	}
	for name, s := range used {
		if _, ok := defined[name]; !ok {
			problems = append(problems, fmt.Sprintf("%s:%d: var(%s) undefined", s.file, s.line, name))
		}
	}
	for name, s := range defined {
		if _, ok := used[name]; !ok {
			problems = append(problems, fmt.Sprintf("%s:%d: %s defined but unused", s.file, s.line, name))
		}
	}
	slices.Sort(problems)
	return problems
}

// checkValue reports the colours and lengths in a declaration's value but 0 and strokes of at most 3 px.
func checkValue(file, prop, value string, off int, lineAt func(int) int, exempt map[int]bool) []string {
	var problems []string
	report := func(at int, lit string) {
		if line := lineAt(off + at); !exempt[line] {
			problems = append(problems, fmt.Sprintf("%s:%d: literal %q in %s", file, line, lit, prop))
		}
	}
	for _, m := range styleColour.FindAllStringIndex(value, -1) {
		report(m[0], value[m[0]:m[1]])
	}
	value = styleColour.ReplaceAllStringFunc(value, blank)
	for _, m := range styleNumber.FindAllStringSubmatchIndex(value, -1) {
		lit, unit := value[m[2]:m[3]], strings.ToLower(value[m[4]:m[5]])
		n, err := strconv.ParseFloat(strings.TrimSuffix(lit, value[m[4]:m[5]]), 64)
		if err != nil || styleNotLength[unit] || n == 0 || unit == "px" && n >= -3 && n <= 3 {
			continue
		}
		report(m[2], lit)
	}
	return problems
}

// blank replaces s with spaces, keeping its newlines.
func blank(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		return ' '
	}, s)
}
