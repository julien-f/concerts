-- Notification kinds per account, overridable per group (slice 51). accounts.push_kinds: the account's
-- setting, its default for every account however made. members.own_push_kinds: the group's own, NULL
-- following the account, '' « Rien pour ce groupe ». Effective: coalesce(own, the account's, the default).
-- No table rebuild: migrations run with foreign keys on, so dropping members would cascade into statuses
-- and push rows.
ALTER TABLE accounts ADD COLUMN push_kinds TEXT NOT NULL DEFAULT 'added reminders tickets';
ALTER TABLE members ADD COLUMN own_push_kinds TEXT;

-- Each claimed member's kinds as a set, its words sorted: 0022 appended « tickets » to every list.
CREATE TEMP TABLE kind_sets AS
WITH RECURSIVE words (id, rest, word) AS (
    SELECT id, push_kinds || ' ', '' FROM members WHERE account_id IS NOT NULL
    UNION ALL
    SELECT id, substr(rest, instr(rest, ' ') + 1), substr(rest, 1, instr(rest, ' ') - 1) FROM words WHERE rest <> ''
)
SELECT m.id, m.account_id, m.push_kinds,
    (SELECT coalesce(group_concat(w.word, ' ' ORDER BY w.word), '') FROM words w WHERE w.id = m.id AND w.word <> '') AS kind_set
FROM members m WHERE m.account_id IS NOT NULL;

-- The account takes its members' most frequent set, the lowest member id breaking ties, never none while
-- a member has some.
CREATE TEMP TABLE account_kinds AS
SELECT account_id, push_kinds, kind_set FROM (
    SELECT k.account_id, k.push_kinds, k.kind_set, row_number() OVER (PARTITION BY k.account_id ORDER BY k.kind_set = '',
        (SELECT count(*) FROM kind_sets o WHERE o.account_id = k.account_id AND o.kind_set = k.kind_set) DESC, k.id) AS n
    FROM kind_sets k)
WHERE n = 1;

UPDATE accounts SET push_kinds = (SELECT a.push_kinds FROM account_kinds a WHERE a.account_id = accounts.id)
WHERE id IN (SELECT account_id FROM account_kinds);
-- Members with another set keep theirs as the group's own; the others, and unclaimed members, follow.
UPDATE members SET own_push_kinds = push_kinds
WHERE (SELECT k.kind_set FROM kind_sets k WHERE k.id = members.id)
    <> (SELECT a.kind_set FROM account_kinds a WHERE a.account_id = members.account_id);

DROP TABLE kind_sets;
DROP TABLE account_kinds;
ALTER TABLE members DROP COLUMN push_kinds;
