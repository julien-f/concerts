# 0016: URL conventions

## Context

Two of the group page's three views were query flags with French names (`?mine=1`, `?affiche=1`, `&salle=`, `&nouveau=1`), and the demo's catalogue was `/catalogue`. The interface may be translated: URLs must not follow it. Group links, home-screen apps, notifications already shown, tabs left open and calendar subscriptions carry URLs that live for months.

## Decision

- Paths and query names are in English, whatever the interface language: `/g/S/listings?venue=…&new=1`, not `?affiche=1&salle=…&nouveau=1`.
- A view is a path segment under its parent (`/g/S/mine`, `/g/S/listings`, `/g/S/news`); a filter or a banner is a query parameter (`?genre=`, `?past=all`, `?added=`).
- Access keys (`/g/{secret}`, `/c/{token}`, feed tokens) never change shape.
- A published URL or form field is never removed: a URL is redirected, a form field still accepted. The redirect keeps every other query parameter; the browser keeps the fragment.
- A redirect of a page under `/g/` is a 301 carrying `inGroup`'s `Cache-Control: private, no-cache`: the browser revalidates it, so a rollback leaves no old URL stuck on a new path (the new URLs themselves, in links or notifications sent since, then get the 404 page).
- The one-letter prefixes (`/g`, `/c`, `/n`) stay: shared links are rarely typed or read.

## Consequences

- Each renamed URL or field leaves a small mapping in the code for good, with its test.
- Go identifiers, stored values (`push.KindAffiche`) and `verify-ui` screen names are not URLs: they may stay French.

## Dropped

- Translating only the names (`?view=listings`): views would stay flags.
- Spelled-out prefixes (`/group/`, `/card/`): longer links in WhatsApp for no reader.
- 303 with `no-store` for old URLs: the 301 with `private, no-cache` is revalidated as well, and says « moved for good ».
- Accepting old form fields for a limited time: open tabs and home-screen apps outlive any window.
