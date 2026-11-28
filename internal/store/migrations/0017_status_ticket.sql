-- A member looking for a ticket ('seek', any answer) or holding 1 to 4 spare places
-- ('spareN', « J'y vais » only); one column since both at once means nothing.
-- Tied to the row, so clearing the answer, deleting the member or purging the concert takes it along.
ALTER TABLE statuses ADD COLUMN ticket TEXT
    CHECK (ticket IS NULL OR ticket = 'seek' OR (status = 'going' AND ticket IN ('spare1', 'spare2', 'spare3', 'spare4')));
