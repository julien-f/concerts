-- « Quoi de neuf » seen per member, not per phone: the time of the newest event the member was shown there
-- (UTC RFC 3339, whole seconds), never the visit's; NULL: never looked, so everything is new.
-- Members from before start « all seen », as their phones' storage mostly knew: SQLite's clock, not the
-- injected one, harmless since test and demo databases migrate before any member exists.
ALTER TABLE members ADD COLUMN news_seen_at TEXT;
UPDATE members SET news_seen_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now');
