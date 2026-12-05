package web

import (
	"slices"
	"strings"
	"unicode"
)

// family is a group of genres offered as a filter of « À l'affiche ». Genres are free text in
// each venue's vocabulary, so a family matches keywords: whole words, or word sequences, of the
// genre lowered and stripped of accents.
type family struct {
	Key, Label string
	keywords   []string
}

// otherFamily takes concerts without a genre or whose genre matches no family, so every card
// stays reachable through some filter.
const otherFamily = "autres"

var families = []family{
	{"rock", "Rock & métal", []string{"rock", "punk", "metal", "metalcore", "hardcore", "alternative",
		"psychedelique", "grunge"}},
	{"pop", "Pop & chanson", []string{"pop", "synthpop", "electropop", "chanson", "chansons", "folk", "variete"}},
	{"electro", "Électro", []string{"electro", "electronic", "electronique", "electroniques", "techno", "tekno",
		"house", "trance", "psytrance", "psytechno", "club", "dj", "drum", "bass", "breakbeat", "downtempo",
		"ambiant", "ambient", "hitech", "darkpsy", "full on", "eurodance", "dance", "dubstep"}},
	{"rap", "Rap & RnB", []string{"rap", "hip hop", "trap", "r&b", "rnb"}},
	{"jazz", "Jazz & monde", []string{"jazz", "soul", "funk", "blues", "reggae", "dub", "dancehall", "shatta",
		"du monde", "latin", "latino", "cumbia", "afro", "afrobeat", "afrobeats", "maghreb", "rai", "reggaeton",
		"fanfare"}},
	{"scene", "Théâtre & spectacles", []string{"theatre", "danse", "humour", "cabaret", "cine concert", "recit",
		"conte", "spectacle", "spectacles", "seule en scene", "seul en scene"}},
	{otherFamily, "Autres", nil},
}

// familyOf is the family of key, if any.
func familyOf(key string) (family, bool) {
	i := slices.IndexFunc(families, func(f family) bool { return f.Key == key })
	if i < 0 {
		return family{}, false
	}
	return families[i], true
}

// unaccent strips French accents from lowered text.
var unaccent = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "î", "i", "ï", "i",
	"ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c")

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

func matches(words, keywords []string) bool {
	for _, w := range words {
		for _, k := range keywords {
			if strings.Contains(w, genreWords(k)) {
				return true
			}
		}
	}
	return false
}
