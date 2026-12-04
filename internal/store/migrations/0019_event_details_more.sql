-- event_details also keeps an event page's description and on-sale date (NULL if none), the sync
-- now reading the ticketing page it links to. read_at NULL now means « read before this migration,
-- or its ticketing page not reached: read again ». Every row is read again once: a date-only row
-- may be a gone page or one that now gives a description, and a one-off 404 per gone page is
-- cheaper than telling them apart.
ALTER TABLE event_details ADD COLUMN description TEXT;
ALTER TABLE event_details ADD COLUMN on_sale_date TEXT;
UPDATE event_details SET read_at = NULL;
