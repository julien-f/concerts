-- What the venue of an import says of it (ADR 0021): cancelled, postponed, or gone (no longer announced at
-- that date), NULL for nothing. notice_at: since when; notice_date: the row's date then, so a postponed
-- concert still dated so has no new date yet.
ALTER TABLE concerts ADD COLUMN notice TEXT CHECK (notice IN ('cancelled', 'postponed', 'gone'));
ALTER TABLE concerts ADD COLUMN notice_at TEXT;
ALTER TABLE concerts ADD COLUMN notice_date TEXT;
-- The venue's last withdrawal of a cancellation, and the notice_at it ended: only who was told of it is told.
ALTER TABLE concerts ADD COLUMN withdrawn_at TEXT;
ALTER TABLE concerts ADD COLUMN withdrawn_from TEXT;

-- Each upcoming event as its source last listed it: the date and its page on the venue's site, read when
-- the listing no longer has it. checked_at: when it last was, NULL if never.
CREATE TABLE event_pages (
    source TEXT NOT NULL,
    source_id TEXT NOT NULL,
    date TEXT NOT NULL,
    page TEXT NOT NULL,
    checked_at TEXT,
    PRIMARY KEY (source, source_id)
) STRICT, WITHOUT ROWID;

-- The upcoming events of the source's last listing judged whole: one far shorter is an alert (shrunk) for
-- a week from shrunk_on, the Paris date of the first such listing, NULL if the last had not shrunk.
ALTER TABLE sources ADD COLUMN upcoming INTEGER;
ALTER TABLE sources ADD COLUMN shrunk_on TEXT;
