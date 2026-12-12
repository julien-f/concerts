package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

// TestMigrateAccounts: migration 0030 adds accounts without rewriting a row; existing members are
// unclaimed and existing push rows have no device.
func TestMigrateAccounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ms, func(m migration) bool { return m.name == "0030_accounts.sql" })
	if i < 0 {
		t.Fatal("no migration 0030_accounts.sql")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(ctx, db, ms[:i]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO groups (id, name, secret_hash, created_at) VALUES (1, 'Potes', x'00', '2026-01-01T00:00:00Z');
		INSERT INTO members (id, group_id, name, name_key, created_at) VALUES
			(1, 1, 'Léa', 'léa', '2026-01-01T00:00:00Z'), (2, 1, 'Tom', 'tom', '2026-01-01T00:00:00Z');
		INSERT INTO push_subscriptions (group_id, member_id, endpoint, p256dh, auth, created_at, notified_until)
			VALUES (1, 1, 'https://push.example/1', x'01', x'02', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, ms[:i+1]); err != nil {
		t.Fatal(err)
	}
	var members, claimed, subs, devices int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM members), (SELECT count(account_id) FROM members),
		(SELECT count(*) FROM push_subscriptions), (SELECT count(device_id) FROM push_subscriptions)`).
		Scan(&members, &claimed, &subs, &devices); err != nil {
		t.Fatal(err)
	}
	if members != 2 || claimed != 0 || subs != 1 || devices != 0 {
		t.Errorf("%d members (%d claimed), %d subscriptions (%d with a device); want 2 (0), 1 (0)", members, claimed, subs, devices)
	}
}
