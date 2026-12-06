package web

import (
	"slices"
	"strings"
	"testing"
)

// TestGenreFamilies covers every genre token seen in production on 2026-12-05, then combinations.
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
		if got := genreFamilies(genre); !slices.Equal(got, strings.Fields(want)) {
			t.Errorf("genreFamilies(%q) = %q, want %q", genre, got, want)
		}
	}
}

// TestGenreSuggestions: every suggestion takes the concert out of « Autres ».
func TestGenreSuggestions(t *testing.T) {
	t.Parallel()
	for _, g := range genreSuggestions {
		if fs := genreFamilies(g); slices.Contains(fs, otherFamily) {
			t.Errorf("suggestion %q falls in %q", g, fs)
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
	} {
		if got := familyClass(tc.genre, tc.selected); got != tc.want {
			t.Errorf("familyClass(%q, %q) = %q, want %q", tc.genre, tc.selected, got, tc.want)
		}
	}
}
