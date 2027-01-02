-- The tips atop « Notre liste » and « Mes sorties » (slice 61), one at a time: those an account was shown.
-- tip: a key of tips (internal/web/tips.go). days: how many Paris dates it was shown on, last_on the last one.
-- group_id: where it was first shown, NULL once that group is deleted: a tip about one group is used only from there.
-- ended_on: the date it ended, NULL while it may show again; outcome: followed (its button tapped), closed,
-- used (its feature found used) or expired (shown MaxTipDays days).
CREATE TABLE tips (
    account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    tip TEXT NOT NULL,
    group_id INTEGER REFERENCES groups (id) ON DELETE SET NULL,
    days INTEGER NOT NULL,
    last_on TEXT NOT NULL,
    ended_on TEXT,
    outcome TEXT CHECK (outcome IN ('followed', 'closed', 'used', 'expired')),
    PRIMARY KEY (account_id, tip),
    CHECK ((ended_on IS NULL) = (outcome IS NULL))
) STRICT, WITHOUT ROWID;
