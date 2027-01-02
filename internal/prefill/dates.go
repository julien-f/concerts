package prefill

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// numericDate is « 18.11.26 », « 28/11/2026 ».
var numericDate = regexp.MustCompile(`\b(\d\d)[./](\d\d)[./](?:20)?(\d\d)\b`)

// EventDates lists every date a concert's page of host gives, YYYY-MM-DD, related events' and both ends of
// a period included: too many rather than one missed, since a date not in it may mean the concert moved. None
// when ParseDate, for the event of wanted, finds no date where it should: a site rule's page that changed tells nothing.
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
	for _, m := range numericDate.FindAllStringSubmatch(strings.Join(words, " "), -1) {
		if d, err := time.Parse("02.01.06", m[1]+"."+m[2]+"."+m[3]); err == nil {
			dates = append(dates, d.Format(time.DateOnly))
		}
	}
	today := now.Format(time.DateOnly)
	for i := 1; i < len(words); i++ {
		if _, ok := frenchMonths[strings.ToLower(strings.Trim(words[i], ".,"))]; !ok {
			continue
		}
		month := strings.Trim(words[i], ".,")
		if i+1 < len(words) {
			if y := strings.TrimRight(words[i+1], ".,;:)"); len(y) == 4 && y[:2] == "20" {
				month += " " + y
			}
		}
		// « 24, 25 et 26 mars », « du 25 au 27 mars »: each day, those between included.
		last := 0
		for j := i - 1; j >= 0; j-- {
			day, err := strconv.Atoi(strings.TrimSuffix(strings.Trim(words[j], "(,"), "er"))
			if err != nil {
				break
			}
			for d := day; d <= max(day, last-1); d++ {
				dates = append(dates, FrenchDateNear(strconv.Itoa(d)+" "+month, today))
			}
			last = day
			if j > 0 && slices.Contains([]string{"et", "au", "&", "-", "–", "à"}, strings.ToLower(words[j-1])) {
				j--
			} else if j > 0 && !strings.HasSuffix(words[j-1], ",") {
				break
			}
		}
	}
	slices.Sort(dates)
	dates = slices.Compact(dates)
	return slices.DeleteFunc(dates, func(d string) bool { return d == "" })
}
