-- The member's calendar feed token (/agenda/<token>/concerts.ics), NULL until they create the feed. In clear, unlike
-- the group secret, so « Quoi de neuf » can show the address again (ADR 0015).
ALTER TABLE members ADD COLUMN feed_token TEXT;
CREATE UNIQUE INDEX members_feed_token ON members (feed_token);
