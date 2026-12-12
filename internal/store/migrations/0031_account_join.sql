-- SHA-256 of the invitation's one-time `join` value that created the account, NULL for other accounts: a
-- join replaying it soon after (its response lost on a slow network) signs in instead of finding the name
-- taken. ALTER TABLE cannot add a UNIQUE column: the index keeps one account per value (NULLs are distinct).
ALTER TABLE accounts ADD COLUMN join_hash BLOB;
CREATE UNIQUE INDEX accounts_join ON accounts (join_hash);
