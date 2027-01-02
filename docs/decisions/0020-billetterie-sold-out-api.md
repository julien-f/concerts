# 0020: Reading the billetteries' sold-out API

Status: accepted (2027-01-02).

## Context

- La Belle Électrique's and La Source's billetteries (same software) keep their page's schema.org offers at `InStock` once sold out (4 events, 2027-01-02). Their own script gets « Complet » from `GET /api/v2/sessions/{id}?features[]=status`, with an anonymous token written in the page.
- Both `robots.txt` have `Disallow: /api/` for `User-agent: *`. The API is undocumented.

## Decision

- A member's read of such a page (the add form's link, « Relire la billetterie »), imported or hand-added concert alike, makes that one more request, despite `robots.txt` (owner): a person asked for it, one request a read, under the same limiter.
- Sold out: `full`, and `full_in_no_quota` (« Complet hors places spéciales »: La Source itself announces the event as « COMPLET »). Not sold out: `on_sale` and `available`. Else unknown.
- The token is never stored, logged, put in an error or sent after a redirect.
- A failure is logged (« prefill incomplete ») and leaves « Complet » unknown; the rest of the page is used.

## Rejected

- Believing `InStock`: it unticked a right « Complet ».
- A headless browser: a browser for one flag.

## Consequences

- The daily sync does not call this API: imports get « Complet » from the venue's listing, and a hand-added concert only when a member reads its page.
- If the API changes, « Complet » is ticked by hand again, and only the log tells.
