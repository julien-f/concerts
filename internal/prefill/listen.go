package prefill

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// platforms are the listening sites « Écouter » may lead to, by host or any of its subdomains.
var platforms = []struct{ host, name string }{
	{"youtube.com", "YouTube"}, {"youtu.be", "YouTube"}, {"soundcloud.com", "SoundCloud"},
	{"bandcamp.com", "Bandcamp"}, {"open.spotify.com", "Spotify"}, {"deezer.com", "Deezer"},
	{"music.apple.com", "Apple Music"},
}

// Platform names the listening site of an absolute http(s) URL, "" for any other site.
func Platform(u *url.URL) string {
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	for _, p := range platforms {
		if h == p.host || strings.HasSuffix(h, "."+p.host) {
			return p.name
		}
	}
	return ""
}

// Link is a listening link found on a page; Embed if it was a player (iframe), not a link.
type Link struct {
	URL   string
	Embed bool
}

// maxLinks bounds the listening links kept of a page: a line-up needs a few.
const maxLinks = 50

// youtubeID matches a YouTube video id.
var youtubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

// consentPlayer appends the video of a YouTube player that tarteaucitron, a consent manager
// French sites use (La Belle Électrique), loads only once accepted: an element of class
// youtube_player with a videoID attribute.
func consentPlayer(links []Link, t html.Token) []Link {
	var class, id string
	for _, a := range t.Attr {
		switch a.Key { // the tokenizer lowercases attribute names
		case "class":
			class = a.Val
		case "videoid":
			id = a.Val
		}
	}
	if youtubeID.MatchString(id) && slices.Contains(strings.Fields(class), "youtube_player") {
		return addLink(links, "https://www.youtube.com/watch?v="+id, true)
	}
	return links
}

// addLink appends v to links as a listening link, unless it is none or already there: a
// YouTube player (youtube-nocookie.com included) becomes its video's page, and one of no single
// video (a playlist, a live stream) is skipped. A scheme-relative v (« //youtube.com/… ») is https.
func addLink(links []Link, v string, embed bool) []Link {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "//") {
		v = "https:" + v
	}
	u, err := url.Parse(v)
	if err != nil || len(links) >= maxLinks || u.Scheme != "http" && u.Scheme != "https" {
		return links
	}
	h := strings.ToLower(u.Hostname())
	youtube := Platform(u) == "YouTube" || h == "youtube-nocookie.com" || strings.HasSuffix(h, ".youtube-nocookie.com")
	if id, ok := strings.CutPrefix(u.Path, "/embed/"); ok && youtube {
		if !youtubeID.MatchString(id) || id == "videoseries" || id == "live_stream" {
			return links
		}
		u = &url.URL{Scheme: "https", Host: "www.youtube.com", Path: "/watch", RawQuery: url.Values{"v": {id}}.Encode()}
	} else if Platform(u) == "" {
		return links
	}
	l := Link{u.String(), embed}
	for _, o := range links {
		if o.URL == l.URL {
			return links
		}
	}
	return append(links, l)
}
