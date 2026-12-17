-- notify's last run that tried members' browsers, for the operator's /status (slice 54); its one row
-- is overwritten by each such run. Times are UTC RFC 3339. The operator's alerts are not counted here
-- (operator.tried_*).
-- at: the run; sent: browsers whose push service took the message; gone: subscriptions the service
-- said are gone (deleted); failed: browsers that refused it or failed, or skipped after a timeout;
-- last_sent: the last run with sent > 0, NULL if none yet.
CREATE TABLE push_runs (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    at TEXT NOT NULL,
    sent INTEGER NOT NULL,
    gone INTEGER NOT NULL,
    failed INTEGER NOT NULL,
    last_sent TEXT
) STRICT;
