-- A member who went (status 'going') may rate a past concert; NULL = not rated.
-- Tied to 'going' so that changing or clearing the status takes the rating with it.
ALTER TABLE statuses ADD COLUMN rating TEXT
    CHECK (rating IS NULL OR (status = 'going' AND rating IN ('liked', 'disliked', 'extreme')));
