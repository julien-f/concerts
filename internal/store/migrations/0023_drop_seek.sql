-- « Je cherche un billet » is gone: « Ça m'intéresse » says it, and none was set (2026-12-05).
-- The column's CHECK still accepts 'seek' (changing it needs a table rebuild); no write path sets it.
UPDATE statuses SET ticket = NULL, ticket_at = NULL WHERE ticket = 'seek';
