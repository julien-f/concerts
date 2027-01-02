package prefill

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// numericDate is « 18.11.26 », « 28/11/2026 ».
var numericDate = regexp.MustCompile(`\b(\d\d)[./](\d\d)[./](?:20)?(\d\d)\b`)

// monthDays is the days before one month name, then its year if given: « 24, 25 et 26 mars », « du jeudi 25 au
// samedi 27 mars 2027 », « 25/26 mars ». timeOfDay, taken out first, is a time between them: « mardi 24 à 20h et
// mercredi 25 mars ».
var (
	monthDays = regexp.MustCompile(`(?i)(?:^|\D)(\d\d?(?:er)?(?:` + daySeparator + `+\d\d?(?:er)?)*)` + daySeparator + `*(` +
		strings.Join(slices.Collect(maps.Keys(frenchMonths)), "|") + `)(?:[.,]*\s+(20\d\d)|\b|\PL|$)`)
	dayNumber = regexp.MustCompile(`\d+`)
	timeOfDay = regexp.MustCompile(`(?i)\d\d?(?:\s?h(?:\d\d)?\b|:\d\d)`)
)

const daySeparator = `(?:[\s.,&/()>→–—-]|et|ou|puis|au|à|le|lundi|mardi|mercredi|jeudi|vendredi|samedi|dimanche|lun|mar|mer|jeu|ven|sam|dim)`

// EventDates lists every date a concert's page of host gives, YYYY-MM-DD, related events' and every day of a
// period within a month included: too many rather than one missed, since a date not in it may mean the concert
// moved. None when ParseDate, for the event of wanted, finds no date where it should: a site rule's page that
// changed tells nothing.
func EventDates(body []byte, host string, now time.Time, wanted string) []string {
	date := ParseDate(bytes.NewReader(body), host, now, wanted).Date
	if date == "" && siteRule(host) != nil {
		return nil
	}
	p := scan(bytes.NewReader(body), true)
	dates := []string{date}
	for _, b := range p.ldJSON {
		var v any
		if json.Unmarshal(b, &v) != nil {
			continue
		}
		walk(v, func(n map[string]any) {
			for _, k := range []string{"startDate", "endDate"} {
				d, _ := wallClock(str(n[k]), now.Location())
				dates = append(dates, d)
			}
		})
	}
	var words []string
	for _, t := range p.texts { // joined: markup may split a date
		words = append(words, strings.Fields(t.s)...)
	}
	text := strings.Join(words, " ")
	for _, m := range numericDate.FindAllStringSubmatch(text, -1) {
		if d, err := time.Parse("02.01.06", m[1]+"."+m[2]+"."+m[3]); err == nil {
			dates = append(dates, d.Format(time.DateOnly))
		}
	}
	today := now.Format(time.DateOnly)
	for _, m := range monthDays.FindAllStringSubmatch(timeOfDay.ReplaceAllString(text, " "), -1) {
		var days []int
		for _, d := range dayNumber.FindAllString(m[1], -1) {
			n, _ := strconv.Atoi(d) // one or two digits
			days = append(days, n)
		}
		for d := slices.Min(days); d <= slices.Max(days); d++ {
			dates = append(dates, FrenchDateNear(strings.TrimSpace(strconv.Itoa(d)+" "+m[2]+" "+m[3]), today))
		}
	}
	slices.Sort(dates)
	dates = slices.Compact(dates)
	return slices.DeleteFunc(dates, func(d string) bool { return d == "" })
}
