-- Accounts (ADR 0017): a person, holding at most one member per group; never deleted.
CREATE TABLE accounts (
    id INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL
) STRICT;

-- A browser signed in to an account: SHA-256 of its `account` cookie token. seen_on: Paris date of
-- the cookie's last refresh, NULL until the first.
CREATE TABLE devices (
    id INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    token_hash BLOB NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    seen_on TEXT
) STRICT;

-- The account's live code for adding a device: SHA-256 of its 6 digits, at most one per account.
CREATE TABLE device_codes (
    account_id INTEGER PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    code_hash BLOB NOT NULL UNIQUE,
    expires_at TEXT NOT NULL
) STRICT;

-- The account that claimed the member, NULL while unclaimed. ALTER TABLE cannot add a table
-- constraint: the index keeps one member per account per group (NULLs are distinct).
ALTER TABLE members ADD COLUMN account_id INTEGER REFERENCES accounts (id) ON DELETE SET NULL;
CREATE UNIQUE INDEX members_account ON members (group_id, account_id);

-- The device that subscribed, so deleting a device stops its notifications; NULL for rows from
-- before accounts, until the browser posts its subscription again.
ALTER TABLE push_subscriptions ADD COLUMN device_id INTEGER REFERENCES devices (id) ON DELETE CASCADE;
