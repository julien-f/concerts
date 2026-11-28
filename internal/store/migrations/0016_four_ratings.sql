-- Ratings become four levels, from 'loved' to 'hated', no neutral. The joke 'extreme'
-- (« ultra méga ou yé trop naze ») meant either end; the user chose 'hated' for it.
-- SQLite cannot alter a CHECK, so the table is rebuilt; no table references it.
CREATE TABLE statuses_new (
    concert_id INTEGER NOT NULL REFERENCES concerts (id) ON DELETE CASCADE,
    member_id INTEGER NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('interested', 'going')),
    -- A member who went (status 'going') may rate a past concert; NULL = not rated.
    rating TEXT CHECK (rating IS NULL OR (status = 'going' AND rating IN ('loved', 'liked', 'disliked', 'hated'))),
    PRIMARY KEY (concert_id, member_id)
) STRICT, WITHOUT ROWID;

INSERT INTO statuses_new (concert_id, member_id, status, rating)
SELECT concert_id, member_id, status, CASE rating WHEN 'extreme' THEN 'hated' ELSE rating END
FROM statuses;

DROP TABLE statuses;
ALTER TABLE statuses_new RENAME TO statuses;
