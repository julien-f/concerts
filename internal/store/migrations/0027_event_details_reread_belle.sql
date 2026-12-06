-- La Belle Électrique's event pages read without a ticket link are read again: a sold-out page
-- now gives its Reelax link and its artist blocks as the description. Rows with a link are kept:
-- reading them again costs a hop each and would push these back in the sync's queue.
UPDATE event_details SET read_at = NULL
WHERE source = 'belle-electrique' AND coalesce(ticket_url, '') = '';
