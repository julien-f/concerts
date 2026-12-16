-- Source alerts (ADR 0018): each source the sync reads (a venue key, or `sync` for the run itself).
-- kind: why it fails (down, parser, event_pages, stale), NULL when ok; since: when it entered its state;
-- failures: runs failed in a row; last_ok: its last good read; told: the state the operator was last told,
-- told_kind: and its kind, so a failure turning into one needing a fix is told again.
CREATE TABLE sources (
    key TEXT PRIMARY KEY,
    state TEXT NOT NULL CHECK (state IN ('ok', 'failing')),
    kind TEXT,
    since TEXT,
    failures INTEGER NOT NULL DEFAULT 0,
    last_ok TEXT,
    told TEXT NOT NULL DEFAULT 'ok' CHECK (told IN ('ok', 'failing')),
    told_kind TEXT
) STRICT;

-- The account the alerts go to, at most one: accounts are never deleted, members may be.
CREATE TABLE operator (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    account_id INTEGER NOT NULL REFERENCES accounts (id)
) STRICT;
