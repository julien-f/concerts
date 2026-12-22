# 0016: URL conventions

## Context

Two of the group page's three views were query flags with French names (`?mine=1`, `?affiche=1`, `&salle=`, `&nouveau=1`), and the demo's catalogue was `/catalogue`. The interface may be translated: URLs must not follow it. Group links, home-screen apps, notifications already shown, tabs left open and calendar subscriptions carry URLs that live for months.

## Decision

- Paths and query names are in English, whatever the interface language: `/g/S/listings?venue=…&new=1`, not `?affiche=1&salle=…&nouveau=1`.
- A view is a path segment under its parent (`/g/S/mine`, `/g/S/listings`, `/g/S/news`, `/g/S/settings`, `/g/S/search`, `/g/S/help`); a filter or a banner is a query parameter (`?genre=`, `?past=all`, `?added=`).
- Access keys (`/g/{secret}`, `/c/{token}`, feed tokens) never change shape.
- A published URL or form field is never removed: a URL is redirected, a form field still accepted. The redirect keeps every other query parameter; the browser keeps the fragment.
  - Notifications already shown keep their link: `/n/{group}` stays for the operator's alerts, which open `/status` since slice 48.
- A redirect of a page under `/g/` is a 301 carrying `inGroup`'s `Cache-Control: private, no-cache`: the browser revalidates it, so a rollback leaves no old URL stuck on a new path (the new URLs themselves, in links or notifications sent since, then get the 404 page).
- The one-letter prefixes (`/g`, `/c`, `/n`) stay: shared links are rarely typed or read.
- URLs are as short as possible yet recognizable: an object behind the account is named by `<id>-<slug>` (decided 2026-12-12, for slice 44's group pages):
  - The id: 8 random characters of lowercase base 32 without ambiguous letters, unique per server (the database refuses a duplicate, another is drawn); lengthened later if needed, earlier ids staying valid. It names, never grants: access comes from the account.
  - The slug: the name lowercased, accents dropped, anything else a `-`, cut at a word near 30 characters. Ignored on lookup: a missing, wrong or stale one (a renamed group) redirects to the exact URL, so a link cut short or a rename breaks nothing.
  - Id first: an id holds no `-`, so it is read up to the first one, whatever its length; a link truncated at its end still resolves.
  - Group pages share `/g/` with the secret links, told apart by shape (a segment that resolves as an id, else as a secret); a secret link of a member redirects to the id URL.

## Consequences

- Each renamed URL or field leaves a small mapping in the code for good, with its test.
- Go identifiers, stored values (`push.KindAffiche`) and `verify-ui` screen names are not URLs: they may stay French.

## Dropped

- Translating only the names (`?view=listings`): views would stay flags.
- Spelled-out prefixes (`/group/`, `/card/`): longer links in WhatsApp for no reader.
- 303 with `no-store` for old URLs: the 301 with `private, no-cache` is revalidated as well, and says « moved for good ».
- Accepting old form fields for a limited time: open tabs and home-screen apps outlive any window.
