-- Each artist's own listening link, behind « Écouter »: one line "<artist>\t<url>" per artist of
-- the line-up that has one, in line-up order; NULL when none. Revisions keep it, so undoing an
-- edit restores it; event_details too, as the sync reads it from an event's page. Pages already
-- read are marked unread (read_at NULL, as before migration 0014), so the sync reads them again
-- for their links, after the pages never read.
ALTER TABLE concerts ADD COLUMN listen TEXT;
ALTER TABLE concert_revisions ADD COLUMN listen TEXT;
ALTER TABLE event_details ADD COLUMN listen TEXT;
UPDATE event_details SET read_at = NULL;
