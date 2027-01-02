-- event_details also keeps the hall an event page names when its listing gives the town only
-- (RPO; NULL elsewhere). Pages whose rule now reads more are read again: L'Ampérage's and Austra
-- Rocks' (description, and the latter's time and price), and La Belle Électrique's events imported
-- under a hall's name or « Jour 1 », as listening links are kept for the artist they matched.
ALTER TABLE event_details ADD COLUMN venue TEXT;
UPDATE event_details SET read_at = NULL
WHERE source IN ('amperage', 'austra-rocks')
    OR source = 'belle-electrique' AND EXISTS (SELECT 1 FROM concerts c
        WHERE c.source = event_details.source AND c.source_id = event_details.source_id
            AND (c.artist LIKE 'La Face B' OR c.artist GLOB 'Jour [0-9]*'));
