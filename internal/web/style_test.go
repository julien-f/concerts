package web

import (
	"fmt"
	"os"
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
