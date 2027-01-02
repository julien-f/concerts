-- Bugs and ideas members send from « Une idée, un bug ? » to the operator (slice 60); only their author reads
-- them and the answer. AUTOINCREMENT: a deleted message's id, in an open form, never names another's.
-- kind: bug, idea; body, answer: no group secret (scrubSecrets); state: new (« Reçu »), done (« Fait »),
-- declined (« Pas retenu »); answered_at: last answer, with a text or not, NULL while unanswered.
-- Context, NULL when unknown: route, the name of the page one came from (feedbackPages, internal/web);
-- concert_id; error, the browser's last server error (« <RFC 3339> <route pattern> »); user_agent; display,
-- the installed app or the browser and the window's size; version, the running commit.
-- told_at: the operator's browsers were notified; seen_at: the author was shown the answer.
CREATE TABLE feedback (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    group_id INTEGER NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('bug', 'idea')),
    body TEXT NOT NULL,
    route TEXT,
    concert_id INTEGER REFERENCES concerts (id) ON DELETE SET NULL,
    error TEXT,
    user_agent TEXT,
    display TEXT,
    version TEXT,
    created_at TEXT NOT NULL,
    told_at TEXT,
    state TEXT NOT NULL DEFAULT 'new' CHECK (state IN ('new', 'done', 'declined')),
    answer TEXT,
    answered_at TEXT,
    seen_at TEXT
) STRICT;
