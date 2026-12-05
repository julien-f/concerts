-- 1 for an import's edit that changed the genre alone before any other edit: it leaves the row to its
-- venue's updates (store.ApplyImports). Earlier revisions were full edits. An older binary counts it as
-- an edit: rolling back freezes those rows, harmless.
ALTER TABLE concert_revisions ADD COLUMN genre_only INTEGER NOT NULL DEFAULT 0 CHECK (genre_only IN (0, 1));
