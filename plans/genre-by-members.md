# Members add a missing genre

Branch: `genre-by-members`

## Problem

On 2026-12-05, 55 of 174 upcoming concerts in production sit under the « Autres » genre chip, almost all because they have no genre: L'ilyade (18 of 18) and MC2 (25 of 42) publish none beyond « musique » (checked on their event pages), and 17 of 19 concerts added by hand predate the field. A member can type a genre in « Modifier », but on an import any edit freezes the row: the sync stops updating its date, time, price and « Complet » (`internal/store/imports.go:108`, `:142`), so nobody should.

Criteria: every concert without a genre can get one in two taps from its page; an import keeps following its venue; the edit stays traced and undoable like any other; no new dependency.

Chosen (asked 2026-12-05): an edit that changes the genre alone is recorded as a « genre only » revision that does not freeze an import; a « Genre » field on the concert page, shown only while the genre is empty.

## Items

1. Migration `0025_revision_genre_only.sql`: `concert_revisions.genre_only INTEGER NOT NULL DEFAULT 0 CHECK (genre_only IN (0, 1))`; existing revisions stay 0 (they were full edits). Applied to `prod.db` before merging (CLAUDE.md). Proven by: `make test` (migrations applied at startup by every store test) and the `prod.db` run, `sqlite3 prod.db 'select genre_only, count(*) from concert_revisions group by 1'`.
2. `UpdateConcert` (`internal/store/concerts.go:193`) sets `genre_only = 1` when the genre is the only editable field that differs. « Edited » becomes one SQL fragment, a revision with `genre_only = 0`, used by `ApplyImports` (`imports.go:108`, `:142`) and `UnfollowVenue` (`venues.go:50`). Proven by: store test, an import given a genre alone then synced with a new date and price: date and price updated, genre kept, `Kept` not counted; the same with an artist change: frozen, as today.
3. `ApplyImports` on an import whose only revisions are genre only updates every editable field but the genre, so the venue never overwrites a member's genre (nor clears it when it has none). Proven by: the store test of item 2, with the venue's genre empty, then different.
4. Reverting a genre-only revision (« Annuler » after the save, or « Revenir à cette version » in the history) restores its genre only, keeping the other fields as they are now, so it neither rolls back the sync's updates nor freezes the import. Proven by: web test, genre added, sync moves the date, « Annuler »: genre empty, new date kept, a later sync still updates.
5. Concert page (`templates/concert.html`), for a member (`.Me`) and a concert with no genre, past included: a form « Genre » (label, `<input name="genre" list>`, `maxlength` `validate.MaxGenreRunes`, a `datalist` of common genres, one per family: Rock, Métal, Pop, Chanson, Électro, Techno, Rap, Jazz, Soul, Reggae, Musiques du monde, Classique, Théâtre) and « Ajouter ». `POST /g/{secret}/concerts/{id}/genre` (`inGroup`, `requireMe`, `parseForm`, `validate`) writes the current concert with the new genre through `UpdateConcert`, then 303 to the concert page with `?saved=<rev>` (its « Annuler » banner); no htmx. Not on the public page `/c/{token}`. Proven by: `newTestServer` table test (valid, empty, too long, deleted concert, no member chosen, a concert that already has a genre: 409 or ignored, decided while implementing and stated in the test); `make verify-ui` with a demo import without genre (`cmd/concerts/demo.go`).
6. Docs: `docs/design.md` concert page section (the form, genre-only revisions) and a new slice entry. Proven by: read in the conformance review.

## Dropped

- A separate « group genre » column, shown over the venue's and ignored by the sync: no history or undo for it, two genres per concert to explain.
- « Genre ? » on cards without one: a line on about 55 cards and a second link beside the card-wide one; the concert page is enough to start.
- Reading genres from venue event pages: MC2's says « Genre : Musique », L'ilyade's only « musique » (checked 2026-12-05).
- Guessing from titles (Requiem, Bach, Metal), a music database lookup (MusicBrainz, Deezer), an LLM: partial or wrong guesses, an external service or a key; kept for later if MC2 stays a gap.

## Open questions

- Unfollowing a venue deletes its unanswered, unedited imports: should a genre-only edit keep one? Proposal: no, a genre is a label, not interest; item 2 treats it as unedited.
