package prefill

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	neturl "net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

// userAgent is honest: no browser's.
const userAgent = "concerts (link preview)"

// maxPage caps what is read of a page, body included (site rules read visible text).
const maxPage = 1 << 20

func prefixes(ss ...string) []netip.Prefix {
	var ps []netip.Prefix
	for _, s := range ss {
		ps = append(ps, netip.MustParsePrefix(s))
	}
	return ps
}

var (
	// globalIPv6 is the only IPv6 range handed out as public unicast: an allowlist,
	// since ::/96 (IPv4-compatible), fec0::/10 and others can reach internal networks.
	globalIPv6 = netip.MustParsePrefix("2000::/3")
	// notPublic lists special-purpose ranges that netip's predicates do not cover.
	notPublic = prefixes(
		"0.0.0.0/8", "100.64.0.0/10" /* CGNAT */, "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", /* benchmarking */
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"2001::/32" /* Teredo */, "2001:10::/28", "2001:20::/28" /* ORCHID */, "2001:db8::/32", "2002::/16", /* 6to4 */
		"3fff::/20", /* documentation */
	)
)

// public reports whether ip is a public unicast address, IPv4-mapped IPv6 included.
func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !globalIPv6.Contains(ip)) {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// dialControl runs on the resolved address of every connection, redirects
// included, so DNS cannot point the fetcher at the server's own network.
func dialControl(_, address string, _ syscall.RawConn) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if (port != "80" && port != "443") || !public(ip) {
		return fmt.Errorf("refusing to dial %s", address)
	}
	return nil
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 3 { // via holds the first request, then one per redirect followed
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return fmt.Errorf("redirect to %s scheme", req.URL.Scheme)
	}
	switch u := req.URL.String(); {
	case Unreadable(u): // a short link to Shotgun: not requested either
		return ErrUnreadable
	case Resale(u): // a billetterie sending to its resale once sold out
		return ErrResale
	}
	return nil
}

// NewClient returns the HTTP client for ticketing pages: public addresses on
// ports 80 and 443 only, no proxy, few redirects, short timeouts.
func NewClient() *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: dialControl}
	return &http.Client{
		Timeout:       8 * time.Second, // total, so a slow drip cannot hold a fetch slot
		CheckRedirect: checkRedirect,
		Transport: &http.Transport{
			Proxy:                  nil, // a proxy would be dialed instead of the checked target
			DialContext:            d.DialContext,
			TLSHandshakeTimeout:    5 * time.Second,
			ResponseHeaderTimeout:  5 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
		},
	}
}

// unreadableHosts block every plain client (a JS challenge), so their pages are never requested,
// and passing the challenge is ruled out (slice 5); their links are still kept as ticket links.
var unreadableHosts = []string{"helloasso.com", "shotgun.live"}

// ErrUnreadable is Fetch's error for a link to an unreadable host.
var ErrUnreadable = errors.New("host never read: it blocks plain clients")

// Unreadable reports whether url is an http(s) link to an unreadable host or its subdomains.
func Unreadable(url string) bool { return onHosts(url, unreadableHosts) }

// resaleHosts are the resale sites a sold-out venue page links (Reelax, at La Belle Électrique):
// no event data there, so their links are kept as ticket links but never read, as Unreadable ones.
var resaleHosts = []string{"reelax-tickets.com"}

// ErrResale is Fetch's error for a link to a resale host, pasted or redirected to.
var ErrResale = errors.New("resale host never read: nothing about the concert there")

// Resale reports whether url is an http(s) link to a resale host or its subdomains.
func Resale(url string) bool { return onHosts(url, resaleHosts) }

// KeptUnread reports whether url is kept as a ticket link without being read: no hop to it.
func KeptUnread(url string) bool { return Unreadable(url) || Resale(url) }

func onHosts(url string, hosts []string) bool {
	u, err := neturl.Parse(url)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	return slices.ContainsFunc(hosts, func(d string) bool { return h == d || strings.HasSuffix(h, "."+d) })
}

// readTimeout bounds a whole read, the hop to a venue's ticketing page included.
const readTimeout = 10 * time.Second

// Fetch reads a ticketing page with client and parses it. When the page is a venue's that names
// its ticketing page (Result.TicketURL) on a hopHosts host, it reads that one instead: one hop, kept only if it gives a date; else hopErr says why, and res is the first page's,
// without TicketURL. An Unreadable link is never requested: pasted, err wraps ErrUnreadable (ErrResale for a Resale one);
// named by the page, it stays TicketURL without a hop, as a Resale one or one off hopHosts does. Errors are for logs and name the host
// only (hopErr also says why a billetterie's API did not tell if it is sold out, apiSoldOut): the URL may hold tokens, or even a group secret pasted by mistake.
func Fetch(ctx context.Context, client *http.Client, url string, now time.Time) (res Result, hopErr, err error) {
	switch {
	case Unreadable(url):
		return Result{}, nil, hostOnly(url, ErrUnreadable)
	case Resale(url):
		return Result{}, nil, hostOnly(url, ErrResale)
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	res, _, apiErr, err := fetch(ctx, client, url, now)
	if err != nil {
		return Result{}, nil, hostOnly(url, err)
	}
	if !onHosts(res.TicketURL, hopHosts) {
		return res, apiErr, nil
	}
	ticket, host, apiErr, err := fetch(ctx, client, res.TicketURL, now)
	if err == nil {
		ticket, err = Hop(res, ticket, host)
	}
	if err != nil {
		hopErr, res.TicketURL = hostOnly(res.TicketURL, err), ""
		return res, hopErr, nil
	}
	return ticket, apiErr, nil
}

// Hop merges a venue page's result with that of the ticketing page it names (page.TicketURL),
// read from finalHost after redirects: the ticketing page wins field by field, the venue page
// fills what it left empty, Listen has the venue page's links then the ticketing page's, and TicketURL stays the rebuilt https link, not where redirects led.
// FaceB stays the venue, and its page's artist: the billetterie names the house for both its halls,
// and may put « Release Party » or the hall in the title (BelleArtist).
// It refuses a ticketing page read off the host the site rule pinned, or without a date.
// Callers fetch both pages themselves.
func Hop(page, ticket Result, finalHost string) (Result, error) {
	switch {
	case !strings.EqualFold(finalHost, hostname(page.TicketURL)): // a redirect away from the pinned host
		return Result{}, fmt.Errorf("redirected to %s", finalHost)
	case ticket.Date == "":
		return Result{}, errors.New("no event date")
	}
	listen := slices.Clone(page.Listen)
	for _, l := range ticket.Listen { // the venue's page names the artists' links more often
		listen = addLink(listen, l.URL, l.Embed)
	}
	artist, venue, address := cmp.Or(ticket.Artist, page.Artist), cmp.Or(ticket.Venue, page.Venue), cmp.Or(ticket.Address, page.Address)
	if page.Venue == FaceB {
		artist, venue, address = cmp.Or(page.Artist, ticket.Artist), page.Venue, page.Address
	}
	return Result{
		Artist: artist, Date: ticket.Date, Time: cmp.Or(ticket.Time, page.Time),
		Venue: venue, Address: address,
		OnSaleDate: cmp.Or(ticket.OnSaleDate, page.OnSaleDate), Price: cmp.Or(ticket.Price, page.Price),
		Description: cmp.Or(ticket.Description, page.Description), Genre: cmp.Or(ticket.Genre, page.Genre),
		TicketURL: page.TicketURL, Listen: listen, SoldOut: cmp.Or(ticket.SoldOut, page.SoldOut),
	}, nil
}

// hostOnly names the host of url in err, never its path or query.
func hostOnly(url string, err error) error {
	if ue := (*neturl.Error)(nil); errors.As(err, &ue) {
		err = ue.Err
	}
	host := "?"
	if u, perr := neturl.Parse(url); perr == nil {
		host = u.Host
	}
	return fmt.Errorf("fetch from %s: %w", host, err)
}

func hostname(url string) string {
	u, err := neturl.Parse(url)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// fetch reads and parses one page, asking a billetterie's API if it is sold out (apiErr: why it
// did not tell); host is the final one, after redirects.
func fetch(ctx context.Context, client *http.Client, url string, now time.Time) (res Result, host string, apiErr, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Result{}, "", nil, err
	}
	// Honest and cookie-less; no Referer either, since the request starts here.
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, "", nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Result{}, "", nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "text/html" && mt != "application/xhtml+xml" {
		return Result{}, "", nil, fmt.Errorf("content type %q", mt)
	}
	host = resp.Request.URL.Hostname()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxPage)) // cut short: what came is parsed
	res = Parse(bytes.NewReader(body), host, now)
	if final := resp.Request.URL; res.Date != "" && onHosts(final.String(), hopHosts) {
		soldOut, err := apiSoldOut(ctx, client, final, body)
		if err != nil {
			apiErr = hostOnly(final.String(), fmt.Errorf("sold-out API: %w", err))
		}
		res.SoldOut = cmp.Or(soldOut, res.SoldOut)
	}
	return res, host, apiErr, nil
}
