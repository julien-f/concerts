-- Web Push (ADR 0012): one row per browser subscription and group, since one browser has one
-- endpoint shared by every group it opened. notified_until: events up to then were sent (or dropped).
CREATE TABLE push_subscriptions (
    id INTEGER PRIMARY KEY,
    group_id INTEGER NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    member_id INTEGER NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    endpoint TEXT NOT NULL,
    p256dh BLOB NOT NULL,
    auth BLOB NOT NULL,
    created_at TEXT NOT NULL,
    notified_until TEXT NOT NULL,
    UNIQUE (group_id, endpoint)
) STRICT;
CREATE INDEX push_subscriptions_member ON push_subscriptions (member_id);

-- The event kinds a member wants, space-separated (web.pushKinds); the Paris date of their last
-- « La veille » reminder.
ALTER TABLE members ADD COLUMN push_kinds TEXT NOT NULL DEFAULT 'added reminders';
ALTER TABLE members ADD COLUMN reminded_on TEXT;

-- When the answer last changed; NULL for answers given before this migration, which never notify.
ALTER TABLE statuses ADD COLUMN answered_at TEXT;

-- The VAPID key pair (RFC 8292): the raw P-256 private key, the public one derives from it.
CREATE TABLE push_keys (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    private_key BLOB NOT NULL
) STRICT;
