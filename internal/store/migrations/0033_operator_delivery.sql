-- The operator's test alert and notify's last attempt to send alerts (slice 49, ADR 0018), both
-- cleared when another account becomes the operator. Times are UTC RFC 3339.
-- test_asked: when the operator asked a test alert from /status, NULL once a browser got it.
-- tried: notify's last attempt that reached a push service; tried_sent: browsers whose service took it;
-- tried_failed: browsers that refused it or failed (retried next run); tried_test: the test was in it.
ALTER TABLE operator ADD COLUMN test_asked TEXT;
ALTER TABLE operator ADD COLUMN tried TEXT;
ALTER TABLE operator ADD COLUMN tried_sent INTEGER NOT NULL DEFAULT 0;
ALTER TABLE operator ADD COLUMN tried_failed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE operator ADD COLUMN tried_test INTEGER NOT NULL DEFAULT 0;
