package web

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"unicode"

	"concerts/internal/store"
)

// family is a group of genres offered as a filter of the lists. Genres are free text in
// each venue's vocabulary, so a compiled family matches keywords: whole words, or word sequences,
// of the genre lowered and stripped of accents. A dynamic family is a member's genre token that
// no compiled family matches (« Randonnée »): a new kind of outing gets its filter with no release.
type family struct {
	Key, Label string
	Dynamic    bool
	keywords   []string
	exclude    []string // word sequences ignored before matching keywords: « cine concert » is no film
}

// kindTones is the number of fam-kN classes a dynamic family's colour is picked from (style.css).
const kindTones = 4

// Class is the family's stub and swatch class: compiled families have their own, a dynamic one
// one of the kind tones, picked by its key so it is the same on every view.
func (f family) Class() string {
	if !f.Dynamic {
		return "fam-" + f.Key
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(f.Key))
	return fmt.Sprintf("fam-k%d", h.Sum32()%kindTones)
}

// otherFamily takes concerts without a genre or whose genre matches no family, so every card
// stays reachable through some filter.
const otherFamily = "autres"

var families = foldKeywords([]family{
	{"rock", "Rock & métal", false, []string{"rock", "punk", "metal", "metalcore", "hardcore", "alternative",
		"psychedelique", "grunge"}, nil},
	{"pop", "Pop & chanson", false, []string{"pop", "synthpop", "electropop", "chanson", "chansons", "variete"}, nil},
	{"electro", "Électro", false, []string{"electro", "electronic", "electronique", "electroniques", "techno", "tekno",
		"house", "trance", "psytrance", "psytechno", "club", "dj", "drum", "bass", "breakbeat", "downtempo",
		"ambiant", "ambient", "hitech", "darkpsy", "full on", "eurodance", "dance", "dubstep", "electroacoustique"},
		[]string{"cine club"}},
	{"rap", "Rap & RnB", false, []string{"rap", "hip hop", "trap", "r&b", "rnb"}, nil},
	{"jazz", "Jazz & monde", false, []string{"jazz", "soul", "funk", "blues", "reggae", "dub", "dancehall", "shatta",
		"du monde", "latin", "latino", "cumbia", "afro", "afrobeat", "afrobeats", "maghreb", "rai", "reggaeton",
		"fanfare", "gospel"}, nil},
	// Not « symphonique »: « Métal symphonique » is rock.
	{"classique", "Classique", false, []string{"classique", "baroque", "opera", "lyrique", "orchestre",
		"musique de chambre", "oratorio", "requiem", "choeur", "choeurs", "chorale", "chorales", "sacre", "sacres", "sacree", "sacrees",
		"musique de film", "musique de films", "musiques de film", "musiques de films"}, nil},
	{"scene", "Théâtre & spectacles", false, []string{"theatre", "danse", "humour", "cabaret", "cine concert",
		"cine concerts", "recit concert", "conte", "spectacle", "spectacles", "scene"}, nil},
	// A ciné-concert is a show and a film score a concert: both keep their family, and « Écouter » (listenLabel).
	{"cinema", "Cinéma", false, []string{"cinema", "cine", "film", "films", "projection", "documentaire",
		"avant premiere", "court metrage", "cine club"}, []string{"cine concert", "cine concerts", "musique de film",
		"musique de films", "musiques de film", "musiques de films"}},
	{otherFamily, "Autres", false, nil, nil},
})

// genreSuggestions are offered when a member adds a missing genre: each falls in a family, so the
// concert leaves « Autres ».
var genreSuggestions = []string{"Rock", "Métal", "Pop", "Chanson", "Électro", "Rap", "Jazz", "Musiques du monde",
	"Classique", "Opéra", "Théâtre", "Danse", "Humour", "Cinéma"}

// genreChoices are the genres the forms offer: genreSuggestions, then the group's kinds (ks) by
// label, each once by key.
func genreChoices(ks kinds) []string {
	gs, seen := slices.Clone(genreSuggestions), map[string]bool{}
	for _, g := range genreSuggestions {
		seen[kindKey(g)] = true
	}
	for _, f := range ks.sorted() {
		if !seen[f.Key] {
			gs = append(gs, f.Label)
		}
	}
	return gs
}

// familyOf is the family of key, if any.
func familyOf(key string) (family, bool) {
	i := slices.IndexFunc(families, func(f family) bool { return f.Key == key })
	if i < 0 {
		return family{}, false
	}
	return families[i], true
}

// unaccent strips French accents and ligatures from lowered text: « Chœur » is « choeur ». Fewer than
// validate.Unaccent's: folding more would change published ?genre= keys.
var unaccent = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "î", "i", "ï", "i",
	"ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c", "œ", "oe", "æ", "ae")

// genreWords is s's foldedWords as " w1 w2 ": the same for genres and keywords, so « R&B »,
// « Rap/Hip-hop » and « Rock'n'roll » match.
func genreWords(s string) string {
	w := foldedWords(s, unaccent)
	if len(w) == 0 {
		return ""
	}
	return " " + strings.Join(w, " ") + " "
}

// foldedWords is s lowered, its accents mapped by accents, split on anything but letters and digits.
// Combining marks are dropped first: a decomposed « É » (NFD) is « e », not a word break.
func foldedWords(s string, accents *strings.Replacer) []string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, s)
	return strings.FieldsFunc(accents.Replace(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// genreFamilies returns the families of a genre, in table order: otherFamily alone when it has
// none. A member's genre (member: added by hand) none of whose tokens matches a compiled family
// gets a dynamic family per token instead, labelled with the token as spelled here: see
// groupKinds for the group's label. Imports never do: their odd tokens (« Musique ») are noise.
func genreFamilies(genre string, member bool) []family {
	var words, keys []string
	for tok := range strings.SplitSeq(genre, ",") {
		// Per token: « Pop, Rock » is not « pop rock ».
		if w := genreWords(tok); w != "" {
			words = append(words, w)
		}
		keys = append(keys, kindKey(tok))
	}
	var fs []family
	for _, f := range families {
		// A token keyed as a compiled family (« Jazzñ » is jazz) is that family, not a dynamic twin.
		if f.matches(words) || f.Key != otherFamily && slices.Contains(keys, f.Key) {
			fs = append(fs, f)
		}
	}
	if len(fs) == 0 && member {
		for tok := range strings.SplitSeq(genre, ",") {
			k := kindKey(tok)
			if k != "" && k != otherFamily && !slices.ContainsFunc(fs, func(f family) bool { return f.Key == k }) {
				fs = append(fs, family{Key: k, Label: strings.TrimSpace(tok), Dynamic: true})
			}
		}
	}
	if len(fs) == 0 {
		other, _ := familyOf(otherFamily)
		return []family{other}
	}
	return fs
}

// compiledGenre keeps the tokens of a genre read from a ticketing page that a compiled family
// matches: saved by a member, the page's odd tokens (« Musique ») would make kinds of outings.
func compiledGenre(genre string) string {
	var toks []string
	for tok := range strings.SplitSeq(genre, ",") {
		if genreFamilies(tok, false)[0].Key != otherFamily {
			toks = append(toks, strings.TrimSpace(tok))
		}
	}
	return strings.Join(toks, ", ")
}

// kindKey is a dynamic family's key: tok's genreWords joined with « - », what unaccent leaves
// outside [a-z0-9] dropped (« Piñata » is piata); "" when nothing is left.
func kindKey(tok string) string {
	var ws []string
	for w := range strings.FieldsSeq(genreWords(tok)) {
		if w = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, w); w != "" {
			ws = append(ws, w)
		}
	}
	return strings.Join(ws, "-")
}

// validKey reports whether key may name a family in a URL or a form: any kindKey of a genre within
// validate.MaxGenreRunes (60 « œ » give 120 characters), so withGenre needs no escaping.
func validKey(key string) bool {
	return len(key) >= 1 && len(key) <= 120 && strings.Trim(key, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// kinds are a group's dynamic families by key.
type kinds map[string]family

// groupKinds returns the dynamic families of the group's live concerts cs, each labelled as on
// the oldest concert (lowest id) with its key, so the label is the same on every view and order.
func groupKinds(cs []store.Concert) kinds {
	ks, ids := kinds{}, map[string]int64{}
	for _, c := range cs {
		for _, f := range genreFamilies(c.Genre, c.Source == "") {
			if id, ok := ids[f.Key]; f.Dynamic && (!ok || c.ID < id) {
				ks[f.Key], ids[f.Key] = f, c.ID
			}
		}
	}
	return ks
}

// family is the group's family named key: a compiled one or one of ks, false for none.
func (ks kinds) family(key string) (family, bool) {
	if f, ok := familyOf(key); ok {
		return f, true
	}
	f, ok := ks[key]
	return f, ok
}

// labels names the families of c's genre, « Autres » left out, a dynamic one as the group labels
// it (ks): the « Genre ajouté » banner.
func (ks kinds) labels(c store.Concert) []string {
	var ls []string
	for _, f := range genreFamilies(c.Genre, c.Source == "") {
		if g, ok := ks.family(f.Key); ok {
			f = g
		}
		if f.Key != otherFamily {
			ls = append(ls, f.Label)
		}
	}
	return ls
}

// sorted lists ks by label, lowered and unaccented, as the « Genre » picker shows them.
func (ks kinds) sorted() []family {
	var fs []family
	for _, f := range ks {
		fs = append(fs, f)
	}
	slices.SortFunc(fs, func(a, b family) int {
		return strings.Compare(unaccent.Replace(strings.ToLower(a.Label))+"\x00"+a.Key, unaccent.Replace(strings.ToLower(b.Label))+"\x00"+b.Key)
	})
	return fs
}

// foldKeywords turns fs' keywords and exclusions into genreWords once, so they compare with a genre's as is.
func foldKeywords(fs []family) []family {
	for i := range fs {
		for j, k := range fs[i].keywords {
			fs[i].keywords[j] = genreWords(k)
		}
		for j, x := range fs[i].exclude {
			fs[i].exclude[j] = genreWords(x)
		}
	}
	return fs
}

// matches reports whether one of words, a genre's tokens as genreWords, holds one of f's keywords
// once f's exclusions are taken out.
func (f family) matches(words []string) bool {
	for _, w := range words {
		for _, x := range f.exclude {
			w = strings.ReplaceAll(w, x, " ")
		}
		for _, k := range f.keywords {
			if strings.Contains(w, k) {
				return true
			}
		}
	}
	return false
}

// familyClass is the class of a card's stub and a concert page's head (family.Class), "" for
// « Autres ». Under the genre filter selected, the selected family when c's genre has it, so a stub
// never contradicts the filter; else the family of the genre's first token, in the genre's own
// order, that has a compiled one: « Musiques du monde, Chanson festive » is jazz, not pop; else
// its first dynamic family.
func familyClass(c store.Concert, selected string) string {
	fams := genreFamilies(c.Genre, c.Source == "")
	if i := slices.IndexFunc(fams, func(f family) bool { return f.Key == selected }); i >= 0 && selected != otherFamily {
		return fams[i].Class()
	}
	for tok := range strings.SplitSeq(c.Genre, ",") {
		if f := genreFamilies(tok, false)[0]; f.Key != otherFamily {
			return f.Class()
		}
	}
	if fams[0].Dynamic {
		return fams[0].Class()
	}
	return ""
}
