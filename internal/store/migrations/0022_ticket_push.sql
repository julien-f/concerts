-- When the ticket last became news for others (SetTicket); NULL for tickets set before this
-- migration, which never notify.
ALTER TABLE statuses ADD COLUMN ticket_at TEXT;

-- « Places en trop et billets cherchés », on by default: on for every member but one who unticked
-- every kind. members.push_kinds' column default is no longer used: CreateMember sets the kinds.
UPDATE members SET push_kinds = push_kinds || ' tickets' WHERE push_kinds <> '';
