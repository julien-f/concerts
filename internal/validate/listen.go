package validate

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"concerts/internal/prefill"
)

// ListenError is the error of a link to no site prefill.Platform knows.
const ListenError = "Lien non reconnu : Spotify, YouTube, SoundCloud, Bandcamp, Deezer, Apple Music, Vimeo ou Dailymotion."

// Lineup splits a bill into its artists on a spaced « + » or « / », the separators prefill joins
// performers with (« AC/DC » stays whole). An event's name before a spaced colon is no artist when
// a line-up of two or more follows (« Les P'tites Nuits - Vendredi : Saraï / Naragonia »); one name
// keeps the whole title (« 128 BPM : Let There Be House »).
func Lineup(artist string) []string {
	if m := eventName.FindStringSubmatch(artist); m != nil {
		if as := splitLineup(m[1]); len(as) > 1 {
			return as
		}
	}
	return splitLineup(artist)
}

// eventName matches a title « Event : line-up », the colon spaced the French way (no-break or not) or not.
var eventName = regexp.MustCompile(`^.*?\S[\s\x{a0}\x{202f}]*:\s+(.+)$`)

func splitLineup(artist string) []string {
	var as []string
	for a := range strings.SplitSeq(strings.ReplaceAll(" "+artist+" ", " / ", " + "), " + ") {
		if a = strings.TrimSpace(a); a != "" {
			as = append(as, a)
		}
	}
	return as
}

// Listen is an artist's own listening link.
type Listen struct{ Artist, URL string }

// ParseListen reads store.Concert.Listen: one "<artist>\t<url>" line per link.
func ParseListen(s string) []Listen {
	var ls []Listen
	for line := range strings.SplitSeq(s, "\n") {
		if a, u, ok := strings.Cut(line, "\t"); ok {
			ls = append(ls, Listen{a, u})
		}
	}
	return ls
}

// JoinListen writes store.Concert.Listen; ParseListen reads it back.
func JoinListen(ls []Listen) string {
	lines := make([]string, len(ls))
	for i, l := range ls {
		lines[i] = l.Artist + "\t" + l.URL
	}
	return strings.Join(lines, "\n")
}

// ListenURL is TicketURL's rule for a link to a listening site (prefill.Platform).
func ListenURL(s string) bool {
	return TicketURL(s) && Platform(s) != ""
}

// Platform names the listening site of s, « Spotify », « YouTube »…, "" for any other link.
func Platform(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return prefill.Platform(u)
}

// cleanListen keeps one link per artist of the line-up, in its order and spelling, matched
// ignoring case: a link of an artist no longer in it is dropped. An invalid link is kept as
// typed, with its error in errs under listen-N, N the artist's place from 1.
func cleanListen(artist, listen string, errs map[string]string) string {
	byName := map[string]string{}
	for _, l := range ParseListen(listen) {
		if k := strings.ToLower(strings.TrimSpace(l.Artist)); byName[k] == "" {
			byName[k] = strings.TrimSpace(l.URL)
		}
	}
	var ls []Listen
	for i, a := range Lineup(artist) {
		k := strings.ToLower(a)
		u := byName[k]
		if u == "" {
			continue
		}
		delete(byName, k) // an artist named twice has one link
		if u = StripTracking(u); !ListenURL(u) {
			errs[fmt.Sprintf("listen-%d", i+1)] = ListenError
		} else if rest, ok := strings.CutPrefix(u, "http://"); ok {
			u = "https://" + rest // every listening site serves https
		}
		ls = append(ls, Listen{a, u})
	}
	return JoinListen(ls)
}

// AssignListen gives each artist of the line-up the first of links naming them: a path segment
// (« youtube.com/@kneecap », « music.apple.com/fr/artist/kneecap/1 ») or Bandcamp subdomain that,
// folded, equals the folded name, contains it if 4 characters or more (« @kasbahofficiel » for
// Kasbah), or is contained in it if 5 or more and no site word (« @acidarab » for Acid Arab live).
// A single artist left without one then takes the first player on the page, likely a clip: a
// plain link may be the site's own channel. Links ListenURL refuses are skipped.
func AssignListen(artist string, links []prefill.Link) string {
	lineup := Lineup(artist)
	var ls []Listen
	for _, a := range lineup {
		name := fold(a)
		for _, l := range links {
			if ListenURL(l.URL) && names(l.URL, name) {
				ls = append(ls, Listen{a, l.URL})
				break
			}
		}
	}
	if len(lineup) == 1 && ls == nil {
		for _, l := range links {
			if l.Embed && ListenURL(l.URL) {
				ls = append(ls, Listen{lineup[0], l.URL})
				break
			}
		}
	}
	return JoinListen(ls)
}

// names reports whether a segment of link's path, or its Bandcamp subdomain, names the folded name.
func names(link, name string) bool {
	u, err := url.Parse(link)
	if err != nil || name == "" {
		return false
	}
	parts := strings.Split(u.Path, "/")
	if h := strings.ToLower(u.Hostname()); strings.HasSuffix(h, ".bandcamp.com") {
		parts = append(parts, strings.TrimSuffix(h, ".bandcamp.com"))
	}
	for _, p := range parts {
		p = fold(p)
		if p == name || len([]rune(name)) >= 4 && strings.Contains(p, name) ||
			len([]rune(p)) >= 5 && !slices.Contains(pathWords, p) && strings.Contains(name, p) {
			return true
		}
	}
	return false
}

// pathWords are the path segments of listening sites that are no name, yet could be part of one.
var pathWords = []string{"album", "artist", "channel", "embed", "music", "playlist", "results", "shorts", "track", "videos", "watch"}

// Unaccent maps the accented Latin letters of names (artists, members) to their base letter.
var Unaccent = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "æ", "ae", "ç", "c",
	"è", "e", "é", "e", "ê", "e", "ë", "e", "ì", "i", "í", "i", "î", "i", "ï", "i",
	"ñ", "n", "ò", "o", "ó", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o", "œ", "oe",
	"ù", "u", "ú", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y", "ß", "ss",
	"ą", "a", "ă", "a", "ā", "a", "ć", "c", "č", "c", "ď", "d", "đ", "d", "ð", "d", "ę", "e", "ě", "e", "ē", "e", "ė", "e",
	"ğ", "g", "ģ", "g", "ī", "i", "į", "i", "ı", "i", "ķ", "k", "ł", "l", "ľ", "l", "ļ", "l", "ń", "n", "ň", "n", "ņ", "n",
	"ő", "o", "ō", "o", "ř", "r", "ś", "s", "š", "s", "ş", "s", "ș", "s", "ť", "t", "ţ", "t", "ț", "t", "þ", "th",
	"ű", "u", "ů", "u", "ū", "u", "ų", "u", "ź", "z", "ż", "z", "ž", "z",
)

// fold lowercases s, drops accents and keeps letters and digits only: « Fontaines D.C. » and
// « fontaines-dc » fold alike. A path segment is unescaped first (« Bj%C3%B6rk »).
func fold(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		s = u
	}
	return letters(s)
}

// letters lowercases s, drops accents and keeps letters and digits only.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, Unaccent.Replace(strings.ToLower(s)))
}
