-- The Paris date of the member's last visit (web.resolve), for list-members: the day only, never the time.
ALTER TABLE members ADD COLUMN seen_on TEXT;
