package web

import (
	"slices"
	"strings"
	"unicode"
)

// family is a group of genres offered as a filter of the lists. Genres are free text in
// each venue's vocabulary, so a family matches keywords: whole words, or word sequences, of the
// genre lowered and stripped of accents.
type family struct {
	Key, Label string
	keywords   []string
}

// otherFamily takes concerts without a genre or whose genre matches no family, so every card
// stays reachable through some filter.
const otherFamily = "autres"

var families = foldKeywords([]family{
	{"rock", "Rock & métal", []string{"rock", "punk", "metal", "metalcore", "hardcore", "alternative",
		"psychedelique", "grunge"}},
	{"pop", "Pop & chanson", []string{"pop", "synthpop", "electropop", "chanson", "chansons", "folk", "variete"}},
	{"electro", "Électro", []string{"electro", "electronic", "electronique", "electroniques", "techno", "tekno",
		"house", "trance", "psytrance", "psytechno", "club", "dj", "drum", "bass", "breakbeat", "downtempo",
		"ambiant", "ambient", "hitech", "darkpsy", "full on", "eurodance", "dance", "dubstep", "electroacoustique"}},
	{"rap", "Rap & RnB", []string{"rap", "hip hop", "trap", "r&b", "rnb"}},
	{"jazz", "Jazz & monde", []string{"jazz", "soul", "funk", "blues", "reggae", "dub", "dancehall", "shatta",
		"du monde", "latin", "latino", "cumbia", "afro", "afrobeat", "afrobeats", "maghreb", "rai", "reggaeton",
		"fanfare", "gospel"}},
	// Not « symphonique »: « Métal symphonique » is rock.
	{"classique", "Classique", []string{"classique", "baroque", "opera", "lyrique", "orchestre",
		"musique de chambre", "oratorio", "requiem", "choeur", "choeurs", "chorale", "chorales", "sacre", "sacres", "sacree", "sacrees"}},
	{"scene", "Théâtre & spectacles", []string{"theatre", "danse", "humour", "cabaret", "cine concert",
		"recit concert", "conte", "spectacle", "spectacles", "seule en scene", "seul en scene"}},
	{otherFamily, "Autres", nil},
})

// genreSuggestions are offered when a member adds a missing genre: each falls in a family, so the
// concert leaves « Autres ».
var genreSuggestions = []string{"Rock", "Métal", "Pop", "Chanson", "Électro", "Rap", "Jazz", "Musiques du monde",
	"Classique", "Opéra", "Théâtre", "Danse", "Humour"}

// familyOf is the family of key, if any.
func familyOf(key string) (family, bool) {
	i := slices.IndexFunc(families, func(f family) bool { return f.Key == key })
	if i < 0 {
		return family{}, false
	}
	return families[i], true
}

// unaccent strips French accents and ligatures from lowered text: « Chœur » is « choeur ».
var unaccent = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "î", "i", "ï", "i",
	"ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c", "œ", "oe", "æ", "ae")

// genreWords is s lowered, unaccented and split on anything but letters and digits, as " w1 w2 ":
// the same for genres and keywords, so « R&B », « Rap/Hip-hop » and « Rock'n'roll » match.
func genreWords(s string) string {
	w := strings.FieldsFunc(unaccent.Replace(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(w) == 0 {
		return ""
	}
	return " " + strings.Join(w, " ") + " "
}

// genreFamilies returns the keys of the families genre belongs to, in table order: otherFamily
// alone when it has none.
func genreFamilies(genre string) []string {
	var words []string
	for tok := range strings.SplitSeq(genre, ",") {
		// Per token: « Pop, Rock » is not « pop rock ».
		if w := genreWords(tok); w != "" {
			words = append(words, w)
		}
	}
	var keys []string
	for _, f := range families {
		if matches(words, f.keywords) {
			keys = append(keys, f.Key)
		}
	}
	if len(keys) == 0 {
		return []string{otherFamily}
	}
	return keys
}

// foldKeywords turns fs' keywords into genreWords once, so they compare with a genre's as is.
func foldKeywords(fs []family) []family {
	for i := range fs {
		for j, k := range fs[i].keywords {
			fs[i].keywords[j] = genreWords(k)
		}
	}
	return fs
}

// matches reports whether one of words, a genre's tokens as genreWords, holds one of keywords.
func matches(words, keywords []string) bool {
	for _, w := range words {
		for _, k := range keywords {
			if strings.Contains(w, k) {
				return true
			}
		}
	}
	return false
}

// familyClass is the class of a card's stub and a concert page's head: "fam-<key>" for genre's
// family, "" for « Autres ». Under the genre filter selected, the selected family when genre has
// it, so a stub never contradicts the filter; else the family of the genre's first token, in the
// genre's own order, that has one: « Musiques du monde, Chanson festive » is jazz, not pop.
func familyClass(genre, selected string) string {
	fams := genreFamilies(genre)
	if selected != otherFamily && slices.Contains(fams, selected) {
		return "fam-" + selected
	}
	for tok := range strings.SplitSeq(genre, ",") {
		if f := genreFamilies(tok)[0]; f != otherFamily {
			return "fam-" + f
		}
	}
	return ""
}
