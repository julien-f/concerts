package validate

import (
	"maps"
	"slices"
	"testing"

	"concerts/internal/prefill"
	"concerts/internal/store"
)

func TestLineup(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][]string{
		"Zaz":                       {"Zaz"},
		"AC/DC":                     {"AC/DC"},
		"Fontaines D.C. + Kneecap":  {"Fontaines D.C.", "Kneecap"},
		"A / B + C":                 {"A", "B", "C"},
		" + ":                       nil,
		"Simon & Garfunkel, Others": {"Simon & Garfunkel, Others"},
		"Les P'tites Nuits - Vendredi : Saraï / Naragonia / La Malène": {"Saraï", "Naragonia", "La Malène"},
		"More Women On Tour\u202f: Acid Gras + Monika":                 {"Acid Gras", "Monika"},
		"128 BPM : Let There Be House":                                 {"128 BPM : Let There Be House"},
		"Festival: A + B":                                              {"A", "B"},
		"PERFORMA : Jour 1":                                            {"PERFORMA : Jour 1"},
	} {
		if got := Lineup(in); !slices.Equal(got, want) {
			t.Errorf("Lineup(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestListenURL(t *testing.T) {
	t.Parallel()
	for u, want := range map[string]string{
		"https://open.spotify.com/artist/5S5ZoCXCnLQGvVxLeUMXgi": "Spotify",
		"https://www.youtube.com/@kneecap":                       "YouTube",
		"https://m.youtube.com/watch?v=abc":                      "YouTube",
		"https://youtu.be/abc":                                   "YouTube",
		"https://soundcloud.com/kneecap":                         "SoundCloud",
		"https://kneecap.bandcamp.com/":                          "Bandcamp",
		"https://www.deezer.com/fr/artist/1":                     "Deezer",
		"https://music.apple.com/fr/artist/kneecap/1":            "Apple Music",
		"http://youtube.com/x":                                   "YouTube",
		"https://vimeo.com/1":                                    "Vimeo",
		"https://player.vimeo.com/video/1":                       "Vimeo",
		"https://www.dailymotion.com/video/x8abc":                "Dailymotion",
		"https://dai.ly/x8abc":                                   "Dailymotion",
		"https://notvimeo.com/1":                                 "",
		"https://evilvimeo.com/1":                                "",
		"https://vimeo.com.evil.example/1":                       "",
		"https://user@vimeo.com/1":                               "",
		"https://spotify.com/artist/1":                           "", // only open.spotify.com plays
		"https://notyoutube.com/x":                               "",
		"https://youtube.com.evil.example/x":                     "",
		"https://user@youtube.com/x":                             "",
		"javascript:alert(1)//youtube.com":                       "",
		"https://www.youtube.com/watch?v=a b":                    "",
		"https://example.com/":                                   "",
	} {
		if got := ListenURL(u); got != (want != "") {
			t.Errorf("ListenURL(%q) = %v, want %v", u, got, want != "")
		}
		if got := Platform(u); want != "" && got != want {
			t.Errorf("Platform(%q) = %q, want %q", u, got, want)
		}
	}
}

func TestConcertListen(t *testing.T) {
	t.Parallel()
	c := store.Concert{Artist: "Fontaines D.C. + Kneecap", Date: "2027-03-14", Venue: "Zénith"}
	for _, tt := range []struct {
		name, artist, in, want string
		errs                   []string
	}{
		{"line-up order and spelling", "", "kneecap\thttps://soundcloud.com/kneecap\nFONTAINES D.C.\t https://youtu.be/x ",
			"Fontaines D.C.\thttps://youtu.be/x\nKneecap\thttps://soundcloud.com/kneecap", nil},
		{"artist left the line-up", "Kneecap", "Fontaines D.C.\thttps://youtu.be/x\nKneecap\thttps://youtu.be/k",
			"Kneecap\thttps://youtu.be/k", nil},
		{"empty link dropped", "", "Fontaines D.C.\t \nKneecap\thttps://youtu.be/k", "Kneecap\thttps://youtu.be/k", nil},
		{"named twice", "Zaz + zaz", "Zaz\thttps://youtu.be/z", "Zaz\thttps://youtu.be/z", nil},
		{"invalid kept with its error", "", "Kneecap\thttps://example.com/k", "Kneecap\thttps://example.com/k", []string{"listen-2"}},
		{"tracking dropped, http upgraded", "Kneecap", "Kneecap\thttp://soundcloud.com/kneecap?utm_source=ig&fbclid=x",
			"Kneecap\thttps://soundcloud.com/kneecap", nil},
		{"Vimeo upgraded", "Kneecap", "Kneecap\thttp://vimeo.com/1", "Kneecap\thttps://vimeo.com/1", nil},
		{"invalid http kept as typed", "Kneecap", "Kneecap\thttp://example.com/k", "Kneecap\thttp://example.com/k", []string{"listen-1"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := c
			in.Listen = tt.in
			if tt.artist != "" {
				in.Artist = tt.artist
			}
			got, errs := Concert(in)
			if got.Listen != tt.want {
				t.Errorf("Listen = %q, want %q", got.Listen, tt.want)
			}
			if fields := slices.Sorted(maps.Keys(errs)); !slices.Equal(fields, tt.errs) {
				t.Errorf("errors on %v, want %v", fields, tt.errs)
			}
		})
	}
}

func TestListenRoundTrip(t *testing.T) {
	t.Parallel()
	ls := []Listen{{"A", "https://youtu.be/a"}, {"B + C", "https://youtu.be/b"}}
	if got := ParseListen(JoinListen(ls)); !slices.Equal(got, ls) {
		t.Errorf("ParseListen(JoinListen) = %v, want %v", got, ls)
	}
	if got := ParseListen(""); got != nil {
		t.Errorf("ParseListen(\"\") = %v, want none", got)
	}
}

func TestAssignListen(t *testing.T) {
	t.Parallel()
	a := func(u string) prefill.Link { return prefill.Link{URL: u} }
	embed := func(u string) prefill.Link { return prefill.Link{URL: u, Embed: true} }
	for _, tt := range []struct {
		name, artist string
		links        []prefill.Link
		want         string
	}{
		{"by path segment, first in page order", "Fontaines D.C. + Kneecap",
			[]prefill.Link{a("https://www.youtube.com/@labelleelectrique"), a("https://soundcloud.com/kneecap-official"),
				a("https://www.youtube.com/@FontainesDC"), a("https://open.spotify.com/artist/fontainesdc")},
			"Fontaines D.C.\thttps://www.youtube.com/@FontainesDC\nKneecap\thttps://soundcloud.com/kneecap-official"},
		// As La Belle Électrique lists them (2026-12-04).
		{"segment within the name, or the name within it", "Acid Arab live + Kasbah + Kbira",
			[]prefill.Link{a("https://www.youtube.com/@acidarab"), a("https://www.youtube.com/@KASBAHofficiel"),
				a("https://www.youtube.com/@Kbira-artist")},
			"Acid Arab live\thttps://www.youtube.com/@acidarab\nKasbah\thttps://www.youtube.com/@KASBAHofficiel\nKbira\thttps://www.youtube.com/@Kbira-artist"},
		{"4-character name within a segment", "Zazz", []prefill.Link{a("https://soundcloud.com/zazzofficial")},
			"Zazz\thttps://soundcloud.com/zazzofficial"},
		{"4-character segment within the name: no", "Kbira live", []prefill.Link{a("https://soundcloud.com/kbir")}, ""},
		{"5-character segment within the name", "Kbira live", []prefill.Link{a("https://soundcloud.com/kbira")},
			"Kbira live\thttps://soundcloud.com/kbira"},
		{"a site word inside a longer segment counts", "The Watchmen", []prefill.Link{a("https://soundcloud.com/watchmen")},
			"The Watchmen\thttps://soundcloud.com/watchmen"},
		{"site words never name an artist", "Watch Music Videos", []prefill.Link{a("https://www.youtube.com/watch?v=x"),
			a("https://music.apple.com/fr/artist/other/1"), a("https://www.youtube.com/c/x/videos")}, ""},
		{"accents and escapes", "Björk", []prefill.Link{a("https://music.apple.com/fr/artist/bj%C3%B6rk/1")},
			"Björk\thttps://music.apple.com/fr/artist/bj%C3%B6rk/1"},
		{"Bandcamp subdomain", "La Femme", []prefill.Link{a("https://lafemme.bandcamp.com/album/x")},
			"La Femme\thttps://lafemme.bandcamp.com/album/x"},
		{"short name must equal", "Air", []prefill.Link{a("https://soundcloud.com/fairground"), a("https://soundcloud.com/AIR")},
			"Air\thttps://soundcloud.com/AIR"},
		{"single artist takes the first player", "Zaz",
			[]prefill.Link{a("https://www.youtube.com/@venue"), embed("https://www.youtube.com/watch?v=clip")},
			"Zaz\thttps://www.youtube.com/watch?v=clip"},
		{"single artist, plain links only", "Zaz", []prefill.Link{a("https://www.youtube.com/@venue")}, ""},
		{"line-up never takes a player", "A + B", []prefill.Link{embed("https://www.youtube.com/watch?v=clip")}, ""},
		{"invalid skipped", "Zaz", []prefill.Link{a("https://user@soundcloud.com/zaz"), a("https://soundcloud.com/zaz")},
			"Zaz\thttps://soundcloud.com/zaz"},
	} {
		if got := AssignListen(tt.artist, tt.links); got != tt.want {
			t.Errorf("%s: AssignListen = %q, want %q", tt.name, got, tt.want)
		}
	}
}
