package prefill

import (
	"os"
	"slices"
	"testing"
	"time"
)

// A date missed calls off a real concert: a show page lists every date of a tour (RPO's), or a period.
func TestEventDates(t *testing.T) {
	t.Parallel()
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	show, err := os.ReadFile("testdata/rpo.html")
	if err != nil {
		t.Fatal(err)
	}
	belle, err := os.ReadFile("testdata/belle-electrique-site.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, host, body string
		want             []string
	}{
		{"every date of a tour", "www.rpo.net", string(show), []string{"2027-01-29", "2027-05-01", "2027-06-04", "2027-10-21"}},
		{"days and periods", "x.example", "<p>25, 26 et 27 mars</p><p>du 1er au 3 avril 2027</p><p>le 05/06/2027</p>",
			[]string{"2027-03-25", "2027-03-26", "2027-03-27", "2027-04-01", "2027-04-02", "2027-04-03", "2027-06-05"}},
		{"weekdays within a period", "x.example", "<p>du jeudi 25 au samedi 27 mars 2027</p>", []string{"2027-03-25", "2027-03-26", "2027-03-27"}},
		{"weekdays and times within days", "x.example", "<p>mardi 24 à 20h30 et mer. 25 mars</p>", []string{"2027-03-24", "2027-03-25"}},
		{"days joined by a sign", "x.example", "<p>25-27 mars</p><p>1/2 avril</p><p>3 – 4 août 2027</p>",
			[]string{"2027-03-25", "2027-03-26", "2027-03-27", "2027-04-01", "2027-04-02", "2027-08-03", "2027-08-04"}},
		{"a site rule finding no date", "www.la-belle-electrique.com", "<p>le 05/06/2027</p>", nil},
		{"no date", "x.example", "<p>en 2027, mars ou avril</p>", nil},
	} {
		if got := EventDates([]byte(tt.body), tt.host, now, "2027-10-22"); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := EventDates(belle, "www.la-belle-electrique.com", now, ""); !slices.Contains(got, "2026-11-28") {
		t.Errorf("La Belle Électrique's page: %q, want 2026-11-28 in it", got)
	}
}
