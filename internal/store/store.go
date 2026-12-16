// Package store holds the SQLite database: connection, migrations and hand-written queries.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

var (
	// ErrNotFound is returned when a looked-up row does not exist.
	ErrNotFound = errors.New("not found")
	// ErrDuplicate is returned when a first name is already taken in the group.
	ErrDuplicate = errors.New("duplicate")
	// ErrLimit is returned when a write would take a group past MaxMembers or MaxConcerts.
	ErrLimit = errors.New("limit reached")
)

// Store wraps the database, the clock used for timestamps and the random source of device tokens
// and codes (tests replace it to force a collision).
type Store struct {
	db   *sql.DB
	path string
	now  func() time.Time
	rand io.Reader
}

// Open opens (creating if needed) the database at path and applies pending migrations.
func Open(ctx context.Context, path string, now func() time.Time) (*Store, error) {
	// Pragmas live in the DSN so they apply to every pooled connection.
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	ms, err := migrations()
	if err == nil {
		err = migrate(ctx, db, ms)
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db, path: path, now: now, rand: rand.Reader}, nil
}

// FreeSpace returns the bytes free to an unprivileged user on the database's filesystem.
func (s *Store) FreeSpace() (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(filepath.Dir(s.path), &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil //nolint:gosec // G115: a block size is positive
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Backup writes a consistent snapshot of the live database to dst, which must not exist.
// A failed snapshot is removed: a full disk would otherwise leave an empty file to restore.
func (s *Store) Backup(ctx context.Context, dst string) error {
	_, statErr := os.Stat(dst) //nolint:gosec // G703: dst is the operator's backup path
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", dst)
	if err != nil && errors.Is(statErr, fs.ErrNotExist) {
		_ = os.Remove(dst) //nolint:gosec // G703: dst is the operator's backup path
	}
	return err
}

// Ping checks the database is reachable.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

type migration struct {
	version int
	name    string
}

func migrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, err
	}
	var ms []migration
	for _, e := range entries {
		prefix, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.Atoi(prefix)
		if !ok || err != nil || v <= 0 {
			return nil, fmt.Errorf("migration %q: name must be NNNN_*.sql", e.Name())
		}
		ms = append(ms, migration{v, e.Name()})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })
	for i, m := range ms {
		if m.version != i+1 {
			return nil, fmt.Errorf("migration %q: expected version %d", m.name, i+1)
		}
	}
	return ms, nil
}

// migrate applies the pending migrations among ms; tests pass a prefix to build older schemas.
func migrate(ctx context.Context, db *sql.DB, ms []migration) error {
	var current int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return err
	}
	if current > len(ms) {
		return fmt.Errorf("database schema version %d is newer than this binary (%d): refusing to start", current, len(ms))
	}
	for _, m := range ms[current:] {
		body, err := migrationsFS.ReadFile("migrations/" + m.name)
		if err != nil {
			return err
		}
		if err := applyMigration(ctx, db, m.version, string(body)); err != nil {
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
	}
	return nil
}

func applyMigration(ctx context.Context, db *sql.DB, version int, body string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, body); err != nil {
		return err
	}
	// PRAGMA takes no placeholder; version is an int from our own file names.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return err
	}
	return tx.Commit()
}

// Group is a set of friends sharing one secret link.
type Group struct {
	ID   int64
	Name string
}

func hashSecret(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

// CreateGroup stores a group reachable by secret.
func (s *Store) CreateGroup(ctx context.Context, name, secret string) (Group, error) {
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO groups (name, secret_hash, created_at) VALUES (?, ?, ?)",
		name, hashSecret(secret), s.timestamp())
	if err != nil {
		return Group{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Group{}, err
	}
	return Group{ID: id, Name: name}, nil
}

// timestamp is the clock's current time as stored in *_at columns.
func (s *Store) timestamp() string { return s.now().UTC().Format(time.RFC3339) }

// mustAffect turns "no row changed" into ErrNotFound.
func mustAffect(res sql.Result) error {
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// GroupSummary is a group as listed to the operator.
type GroupSummary struct {
	Group
	Members, Concerts int // Concerts: not deleted
	CreatedAt         string
}

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// queryAll runs query and scans each row into a T through the pointers fields returns.
func queryAll[T any](ctx context.Context, db querier, fields func(*T) []any, query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var xs []T
	for rows.Next() {
		var x T
		if err := rows.Scan(fields(&x)...); err != nil {
			return nil, err
		}
		xs = append(xs, x)
	}
	return xs, rows.Err()
}

// Groups lists every group with its member and concert counts, oldest first.
func (s *Store) Groups(ctx context.Context) ([]GroupSummary, error) {
	return queryAll(ctx, s.db, func(g *GroupSummary) []any {
		return []any{&g.ID, &g.Name, &g.CreatedAt, &g.Members, &g.Concerts}
	}, `
		SELECT g.id, g.name, g.created_at,
			(SELECT count(*) FROM members m WHERE m.group_id = g.id),
			(SELECT count(*) FROM concerts c WHERE c.group_id = g.id AND c.deleted_at IS NULL)
		FROM groups g ORDER BY g.id`)
}

// RenameGroup renames the group; ErrNotFound if no such group. Names need not be unique.
func (s *Store) RenameGroup(ctx context.Context, groupID int64, name string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE groups SET name = ? WHERE id = ?", name, groupID)
	if err != nil {
		return err
	}
	return mustAffect(res)
}

// NameMismatchError is DeleteGroup's refusal: the group exists under another name.
type NameMismatchError struct{ Name string }

func (e *NameMismatchError) Error() string { return fmt.Sprintf("the group is named %q", e.Name) }

// DeleteGroup deletes the group named name, with everything it holds (foreign keys cascade), and
// returns how many members and concerts (not deleted, as Groups counts them) went with it. ErrNotFound if no such
// group, *NameMismatchError if it has another name.
func (s *Store) DeleteGroup(ctx context.Context, groupID int64, name string) (members, concerts int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var actual string
	err = tx.QueryRowContext(ctx, `
		SELECT name, (SELECT count(*) FROM members WHERE group_id = g.id), (SELECT count(*) FROM concerts WHERE group_id = g.id AND deleted_at IS NULL)
		FROM groups g WHERE id = ?`, groupID).Scan(&actual, &members, &concerts)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrNotFound
	}
	if err != nil {
		return 0, 0, err
	}
	if actual != name {
		return 0, 0, &NameMismatchError{Name: actual}
	}
	// Counted before: RowsAffected misses the cascades.
	if _, err := tx.ExecContext(ctx, "DELETE FROM groups WHERE id = ?", groupID); err != nil {
		return 0, 0, err
	}
	return members, concerts, tx.Commit()
}

// RotateSecret replaces the group's secret, which breaks the old link, and clears its members' feed
// tokens: whoever held the old link could read or create any member's feed. ErrNotFound if no such group.
func (s *Store) RotateSecret(ctx context.Context, groupID int64, secret string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, "UPDATE groups SET secret_hash = ? WHERE id = ?", hashSecret(secret), groupID)
	if err != nil {
		return err
	}
	if err := mustAffect(res); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE members SET feed_token = NULL WHERE group_id = ?", groupID); err != nil {
		return err
	}
	return tx.Commit()
}

// GroupBySecret returns the group whose secret is secret, or ErrNotFound.
func (s *Store) GroupBySecret(ctx context.Context, secret string) (Group, error) {
	g := Group{}
	err := s.db.QueryRowContext(ctx,
		"SELECT id, name FROM groups WHERE secret_hash = ?", hashSecret(secret)).Scan(&g.ID, &g.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return Group{}, ErrNotFound
	}
	return g, err
}
