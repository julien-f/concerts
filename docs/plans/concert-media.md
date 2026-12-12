# Concert media: plan

Two slices left, one branch each, merged in order with `--no-ff`: `concert-images`, then `card-images` (`listen-links` shipped as slice 18). Planned for later (owner, 2026-12-12); written on 2026-11-19, when these were slices 19 and 20, numbers since reused: take the next free slice, migration and ADR numbers, and recheck its figures (page weight, venues) before starting. Each merge drops its slice's section, the last merge deletes this file. What lasts goes into a new ADR, `docs/design.md` and `docs/operations.md`. Mockup reviewed with the user (2026-11-19): poster banner on the concert page, visual in the card stub.

## Need

« Écouter » searches YouTube by artist; venue pages often give the artist's own links or a clip, and every followed venue publishes a visual per concert (audit 2026-11-19: 6/6 venues have visuals, 2/6 embed a YouTube clip, 1/6 links SoundCloud/YouTube artist pages; Spotify, Bandcamp, Deezer on none of 18 pages). Images were out of scope: the CSP forbids third-party images (tracking, cookies), and the group page has 14 kB left under its 40 kB budget.

## Concert visuals through a cached proxy

1. **Store**: a migration adds `image_url TEXT` to `concerts`, `concert_revisions`, `event_details`; validated as `TicketURL` but https only.
2. **Sources**: the form field « Image » (url, « vide pour la retirer »), shown with a preview of the current visual; prefill: `og:image`, else JSON-LD `image` (string, array or `ImageObject.url`), resolved against the page, https only; sync: each listing parser's per-event image (MC2 `image.sizes.medium_large.url`, La Belle's card `<img>`, La Source, L'Ampérage, RdS card images; `link` gains a `src` sibling), else the event page's `og:image` through `details`; kept only on the venue's `Site` hosts.
3. **Package `internal/images`**: `Cache{dir, client, now, limits}`; `Get(ctx, url) (path, contentType, error)`.
   - Fetch: `prefill.NewClient()` (public IPs, 3 redirects, 8 s); `Accept: image/*`; status 200; body ≤ 2 MB (`LimitReader` + 1, refused beyond); type from magic bytes only: JPEG, PNG, GIF, WebP, AVIF (`ftypavif`); anything else, SVG included, refused.
   - Files: `<dir>/<sha256(url) hex>.<ext>`, written to a temp file then renamed; one fetch per URL in flight (mutex map), 2 in flight overall; failures remembered 1 h in memory.
   - Size cap: 200 MB total, counted at startup and on writes; beyond, the least recently served files go (mtime, touched on serve at most daily).
   - Daily purge, run lazily on the first `Get` 24 h after the last (`now`): files whose URL no live concert dated from today − 30 days on still holds (`store.ImageURLsSince(today)`).
   - Dir: `images/` beside the database (`CONCERTS_DB`'s directory; the units already bind `data/`); not in backups (`VACUUM INTO` copies the database only); `.gitignore` gains `/images/`.
4. **Route** `GET /c/{token}/image?v=<first 16 hex of the URL's sha256>`: `byToken` (same 404 for every miss), 404 without an image or when `v` differs (an edited URL gets a new address); serves the file with `Content-Type` from the sniffed type, `Cache-Control: public, max-age=31536000, immutable`, `Content-Security-Policy: sandbox; default-src 'none'`, `nosniff`; fetch failure: 404. Logged by route pattern as every request.
5. **Eager fetch on save**: create, update and revert fetch a new or changed URL before writing (under the group's prefill limiter: 1 in flight, 10 a minute); failure: 422, « Image introuvable : l'adresse ne répond pas ou n'est pas une image (JPEG, PNG, WebP, GIF, AVIF). ». Imports are fetched on first view only.
6. **Concert page and public card**: in `ticketHead`, before the head, `<p class="visual">` with the image twice (a blurred `cover` fill, the poster `contain`), `alt=""`, a 16:9 box (no layout shift); no visual: unchanged.
7. **Previews**: `ogCommon` takes the concert's image when it has one (`abs` of the route, `og:image:alt` « Visuel du concert »; no width/height), else the static one; a cached file over 600 kB keeps the static one.
8. **Config**: `web.Config.Images *images.Cache`; `serve` builds it; tests use a temp dir and a fixture transport serving a JPEG and a PNG (no network).
9. **Demo**: `concerts demo` writes two generated JPEGs (stdlib `image/jpeg`) into the cache under the hashes of `https://images.example/…` URLs, so `make demo` and `verify-ui` contact no third party.
10. **Docs**: a new ADR « Concert visuals through a cached proxy » (supersedes design.md's « Out of scope: Images »; hotlink, iframes, uploads, resizing rejected, with why); design.md threat model (the server fetches URLs members choose, as prefill; SVG refused; image hosts see only the server), data model, routes, concert and form screens, its slice; operations.md (images dir, not backed up, cap, purge).

Steps: (1) migration and store; (2) `internal/images` with unit tests (types, sizes, singleflight, failure memory with fake clock, cap eviction, purge); (3) route, page, previews, config; (4) form field, eager fetch, prefill and sync sources, fixtures; (5) demo, `verify-ui`, docs, ADR; delete this section.

## Visual in the card stub

1. `card` template: for an upcoming concert with an image, the stub gets `has-visual` and `<img src="…/image?v=…" alt="" loading="lazy" decoding="async">` behind the opaque date label; past cards unchanged (desaturated pattern).
2. CSS from the mockup (`.stub.has-visual`).
3. Measure before merging: `make verify-ui` page weight (budget 40 kB, images included as loaded at 390 px), and `make measure-scroll` on « Notre liste » and « À l'affiche » with visuals vs `main`, on the user's phone; numbers in the merge commit. If either fails, the slice waits.
4. Docs: design.md (main and « À l'affiche » screens, visual direction, its slice); delete this file.
