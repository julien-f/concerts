package web

import (
	"regexp"
	"strings"
	"testing"

	"concerts/internal/store"
)

// familyKeys is fs' keys, space-separated.
func familyKeys(fs []family) string {
	var ks []string
	for _, f := range fs {
		ks = append(ks, f.Key)
	}
	return strings.Join(ks, " ")
}

// TestGenreFamilies covers every genre token seen in production on 2026-12-05, as imports, then combinations.
func TestGenreFamilies(t *testing.T) {
	t.Parallel()
	for genre, want := range map[string]string{
		"Pop": "pop", "Rock": "rock", "Chanson": "pop", "Électro": "electro", "Théâtre": "scene",
		"Rap": "rap", "Club": "electro", "Soul": "jazz", "Musique": "autres", "Techno": "electro",
		"Chanson française": "pop", "Punk": "rock", "Jazz": "jazz", "Hip-hop": "rap", "Funk": "jazz",
		"Soirées Electro": "electro", "Reggae": "jazz", "Musiques du monde": "jazz", "Danse": "scene",
		"DJ sets": "electro", "Trance": "electro", "Tekno": "electro", "House": "electro", "Folk": "autres",
		"Cabaret": "scene", "Shatta": "jazz", "R&b": "rap", "Musique électronique": "electro",
		"Musique du monde": "jazz", "Metal": "rock", "Latin": "jazz", "Humour": "scene", "Hitech": "electro",
		"Hardcore": "rock", "Full-on": "electro", "Drum & Bass": "electro", "Cumbia": "jazz",
		"Ciné Concert": "scene", "Blues": "jazz", "Électro cuivré": "electro", "Tremplin amateurs": "autres",
		"Trap": "rap", "Synth pop": "pop", "Spectacle musical": "scene", "Soirée Hip-Hop": "rap", "Show": "autres",
		"Seule en scène": "scene", "Récit-concert": "scene", "Récit polyphonique méditerranéen": "autres",
		"Rock francophone": "rock", "Reggaeton": "jazz", "Psytrance": "electro", "Psytechno": "electro",
		"Psychédélique": "rock", "Power métal": "rock", "Pop rock": "rock pop", "Nu métal": "rock",
		"Métal symphonique": "rock", "Métal": "rock", "Musiques électroniques": "electro",
		"Musique electroacoustique": "electro", "Micro-live": "autres", "Maghreb": "jazz", "Hip hop": "rap",
		"Fast techno": "electro", "Fanfare": "jazz", "Eurodance": "electro", "Electro": "electro", "Dub": "jazz",
		"Downtempo": "electro", "Death métal": "rock", "Darkpsy": "electro", "Dark pop": "pop",
		"Dancehall": "jazz", "Concert conté": "scene", "Ciné-concert": "scene", "Cabaret musical drag": "scene",
		"Breakbeat": "electro", "Bass": "electro", "Arts visuels": "autres", "Animation": "autres",
		"Ambiant": "electro", "Alternative": "rock", "Afrobeat": "jazz", "Afro": "jazz",

		"Post-punk, Rap":      "rock rap",
		"Pop, Rock":           "rock pop",
		"Musique, Théâtre":    "scene",
		"ÉLECTRO":             "electro",
		"Rap/Hip-hop":         "rap",
		"Rock'n'roll":         "rock",
		"R&B":                 "rap",
		"Dubstep":             "electro",
		"Electropop":          "pop",
		"Afrobeats":           "jazz",
		"Dance":               "electro",
		"":                    "autres",
		" , ":                 "autres",
		"Chant":               "autres", // no prefix match: « chant » is not « chanson »
		"Chant, Opéra":        "classique",
		"Musique classique":   "classique",
		"Baroque":             "classique",
		"Chœurs":              "classique",
		"Chant sacré":         "classique",
		"Chorales":            "classique",
		"Musiques sacrées":    "classique",
		"Musique de chambre":  "classique",
		"Danse contemporaine": "scene",
		"Chœur":               "classique",
		"Choeur d'enfants":    "classique",
		"Chorale":             "classique",
		"Musique sacrée":      "classique",
		"Gospel":              "jazz",
		"Folk, Rock":          "rock", // production's « Folk, … » imports keep a family
	} {
		if got := familyKeys(genreFamilies(genre, false)); got != want {
			t.Errorf("genreFamilies(%q) = %q, want %q", genre, got, want)
		}
	}
}

// TestMemberGenreFamilies: a member's genre that matches no compiled family makes its own.
func TestMemberGenreFamilies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ genre, want, labels string }{
		{"Randonnée", "randonnee", "Randonnée"},
		{"Bal folk", "bal-folk", "Bal folk"},
		{" Rando ,  Pique-nique ", "rando pique-nique", "Rando|Pique-nique"},
		{"Rando, rando", "rando", "Rando"},
		{"Rock, Randonnée", "rock", "Rock & métal"}, // mixed: its compiled family only
		{"Scène", "scene", "Théâtre & spectacles"},
		{"Autres", "autres", "Autres"},
		{"???", "autres", "Autres"},
		{"Piñata", "piata", "Piñata"},
		{strings.Repeat("œ", 60), strings.Repeat("oe", 60), strings.Repeat("œ", 60)},
		{"", "autres", "Autres"},
		{"Rock", "rock", "Rock & métal"},
		// A token whose key is a compiled family's is that family, not a second entry of the same key.
		{"Jazzñ", "jazz", "Jazz & monde"},
		{"Rocků", "rock", "Rock & métal"},
		{"Jazzñ, Randonnée", "jazz", "Jazz & monde"},
	} {
		fs := genreFamilies(tc.genre, true)
		var labels []string
		for _, f := range fs {
			labels = append(labels, f.Label)
			if f.Dynamic && !validKey(f.Key) {
				t.Errorf("genreFamilies(%q): key %q not valid", tc.genre, f.Key)
			}
		}
		if got := familyKeys(fs); got != tc.want {
			t.Errorf("genreFamilies(%q) = %q, want %q", tc.genre, got, tc.want)
		}
		if got := strings.Join(labels, "|"); got != tc.labels {
			t.Errorf("genreFamilies(%q) labels %q, want %q", tc.genre, got, tc.labels)
		}
	}
	// Decomposed (NFD, as some keyboards send it): the combining accent splits no word.
	acute := string(rune(0x301))
	if got := familyKeys(genreFamilies("E"+acute+"lectro", true)); got != "electro" {
		t.Errorf("NFD « Électro »: %q, want electro", got)
	}
	if got := familyKeys(genreFamilies("Randonne"+acute+"e", true)); got != "randonnee" {
		t.Errorf("NFD « Randonnée »: %q, want randonnee", got)
	}
	// An import's odd token stays « Autres ».
	if got := familyKeys(genreFamilies("Musique", false)); got != "autres" {
		t.Errorf("import « Musique »: %q, want autres", got)
	}
}

// TestCinemaFamily: films get their family, but a ciné-concert stays a show and a film score a concert.
func TestCinemaFamily(t *testing.T) {
	t.Parallel()
	for genre, want := range map[string]string{
		"Cinéma": "cinema", "Ciné": "cinema", "Film": "cinema", "Documentaire": "cinema",
		"Avant-première": "cinema", "Projection": "cinema", "Court-métrage": "cinema", "Court métrage": "cinema",
		"Ciné-club": "cinema", "Films": "cinema",
		"Ciné-concert": "scene", "Ciné Concert": "scene", "Ciné-concerts": "scene", "Musique de film": "classique",
		"Musique de films": "classique", "Musiques de film": "classique", "Musiques de films": "classique",
		"Rock": "rock", "Théâtre": "scene", "Cinéma, Théâtre": "scene cinema",
	} {
		for _, member := range []bool{false, true} {
			if got := familyKeys(genreFamilies(genre, member)); got != want {
				t.Errorf("genreFamilies(%q, %v) = %q, want %q", genre, member, got, want)
			}
		}
	}
}

// TestValidKey: a family key in a URL or a form is [a-z0-9-]{1,120}.
func TestValidKey(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]bool{
		"":                               false,
		"rock":                           true,
		"bal-folk":                       true,
		"k2":                             true,
		strings.Repeat("a", 120):         true,
		strings.Repeat("a", 121):         false,
		"Rock":                           false,
		"bal folk":                       false,
		"randonnée":                      false,
		"rock&genre=jazz":                false,
		kindKey(strings.Repeat("œ", 60)): true,
	} {
		if got := validKey(key); got != want {
			t.Errorf("validKey(%q) = %v, want %v", key, got, want)
		}
	}
}

// TestFamilyKeys: every compiled family's key matches its own keywords, so a member typing it gets
// that family, not a dynamic one of the same key; « Autres » excepted.
func TestFamilyKeys(t *testing.T) {
	t.Parallel()
	for _, f := range families {
		if got := familyKeys(genreFamilies(f.Key, true)); got != f.Key {
			t.Errorf("genre %q falls in %q, want its own family", f.Key, got)
		}
	}
}

// TestGroupKinds: a dynamic family is labelled as on the group's oldest concert with its key.
func TestGroupKinds(t *testing.T) {
	t.Parallel()
	ks := groupKinds([]store.Concert{
		{ID: 3, Genre: "Randonnée"}, {ID: 1, Genre: "randonnée"}, {ID: 2, Genre: "Bal folk", Source: "salle-a"},
		{ID: 4, Genre: "Rock, Pique-nique"}, {ID: 5, Genre: "Zumba"},
	})
	var got []string
	for _, f := range ks.sorted() {
		got = append(got, f.Key+"="+f.Label)
	}
	if want := "randonnee=randonnée|zumba=Zumba"; strings.Join(got, "|") != want {
		t.Errorf("kinds %q, want %q", strings.Join(got, "|"), want)
	}
}

// TestKindLabels: the banner names a dynamic family as the group labels it, and as spelled on the
// concert when the group's kinds lack it (deleted since they were read).
func TestKindLabels(t *testing.T) {
	t.Parallel()
	ks := groupKinds([]store.Concert{{ID: 1, Genre: "randonnée"}})
	for _, tc := range []struct {
		ks          kinds
		genre, want string
	}{
		{ks, "Randonnée", "randonnée"},
		{kinds{}, "Randonnée", "Randonnée"},
		{kinds{}, "Pop rock", "Rock & métal|Pop & chanson"},
		{kinds{}, "???", ""},
	} {
		if got := strings.Join(tc.ks.labels(store.Concert{Genre: tc.genre}), "|"); got != tc.want {
			t.Errorf("labels(%q) = %q, want %q", tc.genre, got, tc.want)
		}
	}
}

// TestGenreSuggestions: every suggestion takes the concert into a compiled family.
func TestGenreSuggestions(t *testing.T) {
	t.Parallel()
	for _, g := range genreSuggestions {
		for _, f := range genreFamilies(g, true) {
			if f.Dynamic || f.Key == otherFamily {
				t.Errorf("suggestion %q falls in %q", g, f.Key)
			}
		}
	}
}

// TestFamilyClass: a stub's family follows the genre's own order, and the filter when it applies.
func TestFamilyClass(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ genre, selected, want string }{
		{"Rock", "", "fam-rock"},
		{"Pop, Électro", "", "fam-pop"},
		{"Pop, Électro", "electro", "fam-electro"},
		{"Pop, Électro", "rock", "fam-pop"}, // a filter the genre lacks changes nothing
		// The demo's Barbès: « Chanson » is pop and comes first in the table, not in the genre.
		{"Musiques du monde, Chanson festive, Fanfare, Raï, DJ set", "", "fam-jazz"},
		{"ÉLECTRO", "", "fam-electro"},
		{"théâtre", "", "fam-scene"},
		{"Musique, Chœurs", "", "fam-classique"},
		{"Tremplin amateurs", "", ""},
		{"", "", ""},
		{"", "autres", ""},
		{"Randonnée, Rock", "", "fam-rock"},
	} {
		if got := familyClass(store.Concert{Genre: tc.genre, Source: "salle-a"}, tc.selected); got != tc.want {
			t.Errorf("familyClass(%q, %q) = %q, want %q", tc.genre, tc.selected, got, tc.want)
		}
	}
	// A member's new kind takes a kind tone, always the same for its key; under its filter, that one.
	kind := regexp.MustCompile(`^fam-k[0-3]$`)
	for _, genre := range []string{"Randonnée", "Bal folk", "Pique-nique", "Zumba", "Piñata", "Rando, Pique-nique"} {
		c := store.Concert{Genre: genre}
		got := familyClass(c, "")
		if !kind.MatchString(got) {
			t.Errorf("familyClass(%q) = %q, want a kind tone", genre, got)
		}
		if again := familyClass(store.Concert{ID: 9, Genre: strings.ToUpper(genre)}, ""); again != got {
			t.Errorf("familyClass(%q) = %q, then %q", genre, got, again)
		}
	}
	rando := genreFamilies("Rando, Pique-nique", true)
	if got, want := familyClass(store.Concert{Genre: "Rando, Pique-nique"}, "pique-nique"), rando[1].Class(); got != want {
		t.Errorf("under pique-nique: %q, want %q", got, want)
	}
}
