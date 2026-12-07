-- The Paris date of the member's last « Après mes sorties » notification, NULL if none: apart from reminded_on, so
-- that one going out the day after an outing doesn't stop a reminder for a « J'y vais » given later that day.
ALTER TABLE members ADD COLUMN after_on TEXT;
