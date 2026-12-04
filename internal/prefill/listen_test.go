package prefill

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseListen(t *testing.T) {
	t.Parallel()
	page := `<html><body>
<a href="https://example.com/">site</a>
<a href=" https://soundcloud.com/kneecap ">SoundCloud</a>
<iframe src="https://www.youtube.com/embed/abc123?rel=0"></iframe>
<iframe src="https://www.youtube-nocookie.com/embed/def"></iframe>
<a href="https://www.youtube.com/watch?v=abc123">same clip</a>
<a href="/fr/artist">relative</a>
<a href="javascript:void(0)">js</a>
<iframe src="https://player.example/embed/x"></iframe>
<a href="https://open.spotify.com/artist/1">Spotify</a>
<iframe src="https://www.youtube-nocookie.com/embed/x/y"></iframe>
<iframe src="https://youtu.be/ghi"></iframe>
<div class="tarteaucitron-service youtube_player" videoID="jkl&quot;x"></div>
<div class="tarteaucitron-service youtube_player" videoID="mnopqr"></div>
<div class="other_player" videoID="stuvwx"></div>
</body></html>`
	want := []Link{
		{"https://soundcloud.com/kneecap", false},
		{"https://www.youtube.com/watch?v=abc123", true},
		{"https://www.youtube.com/watch?v=def", true},
		{"https://open.spotify.com/artist/1", false},
		// youtube-nocookie.com is no listening site but for a plain /embed/<id>; a bad videoID is skipped.
		{"https://youtu.be/ghi", true},
		{"https://www.youtube.com/watch?v=mnopqr", true},
	}
	if got := Parse(strings.NewReader(page), "", time.Now()).Listen; !reflect.DeepEqual(got, want) {
		t.Errorf("Listen = %v\nwant     %v", got, want)
	}
}
