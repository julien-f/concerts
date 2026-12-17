-- « À faire » / « Pour info » notifications (slice 53, ADR 0019).

-- A concert's last move (date, time or venue really changed): by a member (moved_by, NULL once deleted)
-- or by the sync (moved_by_sync = 1; a NULL member is not an import).
ALTER TABLE concerts ADD COLUMN moved_at TEXT;
ALTER TABLE concerts ADD COLUMN moved_by INTEGER REFERENCES members (id) ON DELETE SET NULL;
ALTER TABLE concerts ADD COLUMN moved_by_sync INTEGER NOT NULL DEFAULT 0;
-- Who deleted it, beside deleted_at; a restore: when, by whom, and the deleted_at it cleared.
ALTER TABLE concerts ADD COLUMN deleted_by INTEGER REFERENCES members (id) ON DELETE SET NULL;
ALTER TABLE concerts ADD COLUMN restored_at TEXT;
ALTER TABLE concerts ADD COLUMN restored_by INTEGER REFERENCES members (id) ON DELETE SET NULL;
ALTER TABLE concerts ADD COLUMN restored_from TEXT;

-- The Paris date of the subscription's last daily run (10:00), sent, rejected or empty: per device, so
-- one failing phone alone retries. From the member's last reminder, so the deploy day sends nothing twice.
ALTER TABLE push_subscriptions ADD COLUMN daily_on TEXT;
UPDATE push_subscriptions SET daily_on = (SELECT nullif(max(coalesce(m.reminded_on, ''), coalesce(m.after_on, '')), '')
    FROM members m WHERE m.id = push_subscriptions.member_id);
ALTER TABLE members DROP COLUMN reminded_on;
ALTER TABLE members DROP COLUMN after_on;

-- Kinds become todo (« À faire », always but in ''), added, activity, affiche and digest (« Résumé »;
-- none here: every list becomes « Tout de suite »). reminders, tickets, after and night are « À faire » now.
-- accounts.push_kinds' column default ('added reminders tickets', 0034) is unused: both inserts set
-- store.DefaultPushKinds, and changing it would need a rebuild that cascades.
UPDATE accounts SET push_kinds = 'todo'
    || CASE WHEN instr(' ' || push_kinds || ' ', ' added ') THEN ' added' ELSE '' END
    || CASE WHEN instr(' ' || push_kinds || ' ', ' answers ') OR instr(' ' || push_kinds || ' ', ' joins ') THEN ' activity' ELSE '' END
    || CASE WHEN instr(' ' || push_kinds || ' ', ' affiche ') THEN ' affiche' ELSE '' END
WHERE push_kinds <> '';
UPDATE members SET own_push_kinds = 'todo'
    || CASE WHEN instr(' ' || own_push_kinds || ' ', ' added ') THEN ' added' ELSE '' END
    || CASE WHEN instr(' ' || own_push_kinds || ' ', ' answers ') OR instr(' ' || own_push_kinds || ' ', ' joins ') THEN ' activity' ELSE '' END
    || CASE WHEN instr(' ' || own_push_kinds || ' ', ' affiche ') THEN ' affiche' ELSE '' END
WHERE own_push_kinds <> '';
