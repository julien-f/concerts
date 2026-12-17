package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"testing"
)

const later = "2026-07-01" // after testToday

func ev(id, artist, date string) Event {
	return Event{SourceID: id, Concert: Concert{Artist: artist, Date: date, Venue: "V"}}
}

func mustApply(t *testing.T, s *Store, groupID int64, source, today string, events ...Event) ImportCounts {
	t.Helper()
	if err := s.Follow(context.Background(), groupID, source); err != nil {
		t.Fatal(err)
	}
	n, err := s.ApplyImports(context.Background(), groupID, source, events, today)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// importedID returns the id of the group's row for source's event id, 0 if none.
func importedID(t *testing.T, s *Store, groupID int64, source, id string) (rowID int64) {
	t.Helper()
	err := s.db.QueryRowContext(context.Background(), "SELECT id FROM concerts WHERE group_id = ? AND source = ? AND source_id = ?",
		groupID, source, id).Scan(&rowID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return rowID
}

func TestApplyImports(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name   string
		setup  func(t *testing.T, s *Store, g, m int64) // m: a member of group g
		events []Event
		want   ImportCounts
		check  func(t *testing.T, s *Store, g int64)
	}{
		{"new events inserted; past and bad ids skipped; id cleaned", nil,
			[]Event{ev("a", "A", later), ev(" b \t c ", "B", testToday), ev("p", "P", "2026-05-31"), ev(" ", "X", later),
				ev(strings.Repeat("x", 257), "X", later), ev("x\x00", "X", later)},
			ImportCounts{Inserted: 2, Past: 1, BadID: 3},
			func(t *testing.T, s *Store, g int64) {
				c, err := s.Concert(ctx, g, importedID(t, s, g, "src", "b c"))
				if err != nil || c.Source != "src" || c.AddedBy != "" || len(c.Token) != 24 {
					t.Errorf("imported row = %+v, %v", c, err)
				}
			}},
		{"256-byte id accepted", nil, []Event{ev(strings.Repeat("é", 128), "A", later)}, ImportCounts{Inserted: 1}, nil},
		{"owned row updated in place, without a revision",
			func(t *testing.T, s *Store, g, _ int64) { mustApply(t, s, g, "src", testToday, ev("a", "A", later)) },
			[]Event{{SourceID: "a", Concert: Concert{Artist: "A2", Date: "2026-07-02", Time: "20:00", Venue: "V", SoldOut: true}}},
			ImportCounts{Updated: 1, Moved: 1},
			func(t *testing.T, s *Store, g int64) {
				id := importedID(t, s, g, "src", "a")
				if c, _ := s.Concert(ctx, g, id); c.Artist != "A2" || c.Date != "2026-07-02" || c.Time != "20:00" || !c.SoldOut || c.LastRevID != 0 {
					t.Errorf("updated row = %+v", c)
				}
			}},
		{"unchanged row not counted",
			func(t *testing.T, s *Store, g, _ int64) { mustApply(t, s, g, "src", testToday, ev("a", "A", later)) },
			[]Event{ev("a", "A", later)}, ImportCounts{}, nil},
		{"tombstone never revived",
			func(t *testing.T, s *Store, g, _ int64) {
				mustApply(t, s, g, "src", testToday, ev("a", "A", later))
				if err := s.DeleteConcert(ctx, g, 0, importedID(t, s, g, "src", "a")); err != nil {
					t.Fatal(err)
				}
			},
			[]Event{ev("a", "A2", later)}, ImportCounts{Kept: 1},
			func(t *testing.T, s *Store, g int64) {
				if c, _ := s.Concert(ctx, g, importedID(t, s, g, "src", "a")); !c.Deleted || c.Artist != "A" {
					t.Errorf("tombstone = %+v", c)
				}
			}},
		{"a member's edit stops updates",
			func(t *testing.T, s *Store, g, m int64) {
				mustApply(t, s, g, "src", testToday, ev("a", "A", later))
				if _, err := s.UpdateConcert(ctx, g, m, importedID(t, s, g, "src", "a"), Concert{Artist: "Mine", Date: later, Venue: "V"}, testToday); err != nil {
					t.Fatal(err)
				}
			},
			[]Event{ev("a", "A2", later)}, ImportCounts{Kept: 1},
			func(t *testing.T, s *Store, g int64) {
				if c, _ := s.Concert(ctx, g, importedID(t, s, g, "src", "a")); c.Artist != "Mine" {
					t.Errorf("edited row = %+v", c)
				}
			}},
		{"an edit then reverted still stops updates",
			func(t *testing.T, s *Store, g, m int64) {
				mustApply(t, s, g, "src", testToday, ev("a", "A", later))
				id := importedID(t, s, g, "src", "a")
				for _, artist := range []string{"Mine", "A"} {
					if _, err := s.UpdateConcert(ctx, g, m, id, Concert{Artist: artist, Date: later, Venue: "V"}, testToday); err != nil {
						t.Fatal(err)
					}
				}
			},
			[]Event{ev("a", "A2", later)}, ImportCounts{Kept: 1}, nil},
		{"a genre-only edit leaves the row to its venue",
			func(t *testing.T, s *Store, g, m int64) {
				mustApply(t, s, g, "src", testToday, ev("a", "A", later))
				mustUpdate(t, s, g, m, importedID(t, s, g, "src", "a"), Concert{Artist: "A", Date: later, Venue: "V", Genre: "Jazz"})
			},
			[]Event{{SourceID: "a", Concert: Concert{Artist: "A", Date: "2026-07-02", Venue: "V", Price: "10 €"}}},
			ImportCounts{Updated: 1, Moved: 1},
			func(t *testing.T, s *Store, g int64) {
				if c, _ := s.Concert(ctx, g, importedID(t, s, g, "src", "a")); c.Date != "2026-07-02" || c.Price != "10 €" || c.Genre != "Jazz" {
					t.Errorf("updated row = %+v", c)
				}
			}},
		{"a genre and artist edit stops updates",
			func(t *testing.T, s *Store, g, m int64) {
				mustApply(t, s, g, "src", testToday, ev("a", "A", later))
				mustUpdate(t, s, g, m, importedID(t, s, g, "src", "a"), Concert{Artist: "Mine", Date: later, Venue: "V", Genre: "Jazz"})
			},
			[]Event{ev("a", "A", "2026-07-02")}, ImportCounts{Kept: 1}, nil},
		{"genre-only edits after a full one, past the pruning, still stop updates",
			func(t *testing.T, s *Store, g, m int64) {
				mustApply(t, s, g, "src", testToday, ev("a", "A", later))
				id := importedID(t, s, g, "src", "a")
				mustUpdate(t, s, g, m, id, Concert{Artist: "Mine", Date: later, Venue: "V"})
				for i := range maxRevisions + 1 {
					if rev := mustUpdate(t, s, g, m, id, Concert{Artist: "Mine", Date: later, Venue: "V", Genre: strconv.Itoa(i)}); genreOnly(t, s, rev) {
						t.Errorf("genre edit %d after a full one: genre only, want a full revision", i)
					}
				}
			},
			[]Event{ev("a", "A", "2026-07-02")}, ImportCounts{Kept: 1}, nil},
		{"a deleted row with genre-only edits stays deleted",
			func(t *testing.T, s *Store, g, m int64) {
				mustApply(t, s, g, "src", testToday, ev("a", "A", later))
				id := importedID(t, s, g, "src", "a")
				mustUpdate(t, s, g, m, id, Concert{Artist: "A", Date: later, Venue: "V", Genre: "Jazz"})
				if err := s.DeleteConcert(ctx, g, 0, id); err != nil {
					t.Fatal(err)
				}
			},
			[]Event{ev("a", "A", "2026-07-02")}, ImportCounts{Kept: 1}, nil},
		{"another group's copy is its own",
			func(t *testing.T, s *Store, g, _ int64) {
				other := mustGroup(t, s, "other", "s2")
				mustApply(t, s, other.ID, "src", testToday, ev("a", "A", later))
				if err := s.DeleteConcert(ctx, other.ID, 0, importedID(t, s, other.ID, "src", "a")); err != nil {
					t.Fatal(err)
				}
			},
			[]Event{ev("a", "A", later)}, ImportCounts{Inserted: 1}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := openTest(t)
			g := mustGroup(t, s, "g", "s")
			m := mustMember(t, s, g.ID, "Léa")
			if tt.setup != nil {
				tt.setup(t, s, g.ID, m.ID)
			}
			if got := mustApply(t, s, g.ID, "src", testToday, tt.events...); got != tt.want {
				t.Errorf("counts = %+v, want %+v", got, tt.want)
			}
			if tt.check != nil {
				tt.check(t, s, g.ID)
			}
		})
	}
}

// mustUpdate is UpdateConcert by member m on testToday; it returns the revision.
func mustUpdate(t *testing.T, s *Store, g, m, id int64, c Concert) int64 {
	t.Helper()
	rev, err := s.UpdateConcert(context.Background(), g, m, id, c, testToday)
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

// genreOnly reads revision rev's genre_only.
func genreOnly(t *testing.T, s *Store, rev int64) bool {
	t.Helper()
	var b bool
	if err := s.db.QueryRowContext(context.Background(), "SELECT genre_only FROM concert_revisions WHERE id = ?", rev).Scan(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

// TestGenreOnlyRevision: an edit of the genre alone is genre only on an import never edited
// otherwise, full on a concert added by hand.
func TestGenreOnlyRevision(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m := mustMember(t, s, g.ID, "Léa")
	mustApply(t, s, g.ID, "src", testToday, ev("a", "A", later))
	imported := importedID(t, s, g.ID, "src", "a")
	if rev := mustUpdate(t, s, g.ID, m.ID, imported, Concert{Artist: "A", Date: later, Venue: "V", Genre: "Jazz"}); !genreOnly(t, s, rev) {
		t.Error("import's genre edit: a full revision, want genre only")
	}
	byHand := mustConcert(t, s, g.ID, m.ID, Concert{Artist: "B", Date: later, Venue: "V"}, testToday)
	if rev := mustUpdate(t, s, g.ID, m.ID, byHand, Concert{Artist: "B", Date: later, Venue: "V", Genre: "Jazz"}); genreOnly(t, s, rev) {
		t.Error("manual concert's genre edit: genre only, want a full revision")
	}
}

// TestApplyImportsMemberGenre: on a row with genre-only edits, the member's genre wins over the
// venue's, without counting an update, until emptied.
func TestApplyImportsMemberGenre(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m := mustMember(t, s, g.ID, "Léa")
	mustApply(t, s, g.ID, "src", testToday, ev("a", "A", later))
	id := importedID(t, s, g.ID, "src", "a")
	mustUpdate(t, s, g.ID, m.ID, id, Concert{Artist: "A", Date: later, Venue: "V", Genre: "Jazz"})
	withGenre := func(genre string) Event {
		e := ev("a", "A", later)
		e.Genre = genre
		return e
	}
	sync := func(genre string, want ImportCounts, wantGenre string) {
		t.Helper()
		if got := mustApply(t, s, g.ID, "src", testToday, withGenre(genre)); got != want {
			t.Errorf("venue genre %q: counts = %+v, want %+v", genre, got, want)
		}
		if c, _ := s.Concert(ctx, g.ID, id); c.Genre != wantGenre {
			t.Errorf("venue genre %q: genre = %q, want %q", genre, c.Genre, wantGenre)
		}
	}
	sync("", ImportCounts{}, "Jazz")
	sync("Pop", ImportCounts{}, "Jazz")
	mustUpdate(t, s, g.ID, m.ID, id, Concert{Artist: "A", Date: later, Venue: "V"})
	sync("Pop", ImportCounts{Updated: 1}, "Pop")
}

// TestSetGenre: a sync between the page's read and SetGenre loses nothing, and the row still
// follows its venue; a second SetGenre changes nothing.
func TestSetGenre(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m := mustMember(t, s, g.ID, "Léa")
	mustApply(t, s, g.ID, "src", testToday, ev("a", "A", later))
	id := importedID(t, s, g.ID, "src", "a")
	mustApply(t, s, g.ID, "src", testToday, ev("a", "A", "2026-07-02")) // after the page's read
	rev, err := s.SetGenre(ctx, g.ID, m.ID, id, "Jazz")
	if err != nil || rev == 0 || !genreOnly(t, s, rev) {
		t.Fatalf("SetGenre = %d, %v; want a genre-only revision", rev, err)
	}
	if c, _ := s.Concert(ctx, g.ID, id); c.Date != "2026-07-02" || c.Genre != "Jazz" || c.LastRevID != rev {
		t.Errorf("after SetGenre: %+v", c)
	}
	if got := mustApply(t, s, g.ID, "src", testToday, ev("a", "A", "2026-07-03")); got != (ImportCounts{Updated: 1, Moved: 1}) {
		t.Errorf("sync after SetGenre: counts = %+v, want an update", got)
	}
	if rev, err := s.SetGenre(ctx, g.ID, m.ID, id, "Rock"); !errors.Is(err, ErrHasGenre) || rev != 0 {
		t.Errorf("second SetGenre = %d, %v; want ErrHasGenre", rev, err)
	}
	if rs, _ := s.Revisions(ctx, g.ID, id); len(rs) != 1 {
		t.Errorf("%d revisions, want 1", len(rs))
	}
	if c, _ := s.Concert(ctx, g.ID, id); c.Genre != "Jazz" {
		t.Errorf("genre = %q after a refused SetGenre", c.Genre)
	}
	if err := s.DeleteConcert(ctx, g.ID, 0, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGenre(ctx, g.ID, m.ID, id, "Rock"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetGenre on a deleted concert: %v, want ErrNotFound", err)
	}
}

// TestRevertGenre: going back before a genre-only revision is itself genre only, and refused
// once a full revision followed it, as the row's other fields are then the group's.
func TestRevertGenre(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m := mustMember(t, s, g.ID, "Léa")
	mustApply(t, s, g.ID, "src", testToday, ev("a", "A", later))
	id := importedID(t, s, g.ID, "src", "a")
	added, err := s.SetGenre(ctx, g.ID, m.ID, id, "Jazz")
	if err != nil {
		t.Fatal(err)
	}
	reverted, err := s.RevertGenre(ctx, g.ID, m.ID, id, added, "")
	if err != nil || reverted == 0 || !genreOnly(t, s, reverted) {
		t.Fatalf("RevertGenre = %d, %v; want a genre-only revision", reverted, err)
	}
	if rev, err := s.RevertGenre(ctx, g.ID, m.ID, id, added, ""); err != nil || rev != 0 {
		t.Errorf("RevertGenre to the current genre = %d, %v; want 0, nil", rev, err)
	}

	mustUpdate(t, s, g.ID, m.ID, id, Concert{Artist: "A", Date: later, Time: "20:00", Venue: "V", Genre: "Rock"})
	if rev, err := s.RevertGenre(ctx, g.ID, m.ID, id, reverted, "Jazz"); !errors.Is(err, ErrEditedSince) || rev != 0 {
		t.Errorf("RevertGenre after a full revision = %d, %v; want ErrEditedSince", rev, err)
	}
	if c, _ := s.Concert(ctx, g.ID, id); c.Genre != "Rock" {
		t.Errorf("genre = %q after a refused RevertGenre, want Rock", c.Genre)
	}
}

func TestApplyImportsRefusesNoSource(t *testing.T) {
	t.Parallel()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	if _, err := s.ApplyImports(context.Background(), g.ID, "", []Event{ev("a", "A", later)}, testToday); err == nil {
		t.Fatal("import without a source: want an error")
	}
}

// TestApplyImportsUnfollowed: a sync that read its followers before an unfollow inserts nothing.
func TestApplyImportsUnfollowed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	if err := s.Follow(ctx, g.ID, "src"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Unfollow(ctx, g.ID, "src"); err != nil {
		t.Fatal(err)
	}
	n, err := s.ApplyImports(ctx, g.ID, "src", []Event{ev("a", "A", later), ev("b", "B", later)}, testToday)
	if err != nil || n != (ImportCounts{Unfollowed: 2}) {
		t.Errorf("ApplyImports = %+v, %v; want 2 unfollowed", n, err)
	}
	if importedID(t, s, g.ID, "src", "a") != 0 {
		t.Error("event imported into a group that no longer follows the venue")
	}
}

// TestApplyImportsDedup: a new event is dropped when the group has the same bill that day,
// from another source or by hand, live or deleted; a source's own rows are its other shows.
func TestApplyImportsDedup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name, source, artist, date string // existing row; source "" = added by hand
		deleted                    bool
		event                      string // artist of the event, dated later, from "src"
		dup                        bool
	}{
		{"same artist by hand", "", "Zaz", later, false, "zaz", true},
		{"hand row is the event plus a guest", "", "Zaz + Guest", later, false, "ZAZ", true},
		{"event is the hand row plus a guest", "", "Zaz", later, false, "Zaz • Guest", true},
		{"separator /", "", "Zaz / Guest", later, false, "Zaz", true},
		{"separator ,", "", "Zaz", later, false, "Zaz, Guest", true},
		{"separator &", "", "Zaz & Guest", later, false, "Zaz", true},
		{"deleted by a member", "", "Zaz", later, true, "Zaz", true},
		{"another source", "other", "Zaz", later, false, "Zaz + Guest", true},
		{"another source, deleted", "other", "Zaz", later, true, "Zaz", true},
		{"prefix without separator", "", "Zaz", later, false, "Zazie", false},
		{"separator without spaces", "", "Zaz", later, false, "Zaz+Guest", false},
		{"another day", "", "Zaz", "2026-07-02", false, "Zaz", false},
		{"same source, another id: another show", "src", "Zaz", later, false, "Zaz", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := openTest(t)
			g := mustGroup(t, s, "g", "s")
			var id int64
			if tt.source == "" {
				id = mustConcert(t, s, g.ID, mustMember(t, s, g.ID, "Léa").ID, Concert{Artist: tt.artist, Date: tt.date, Venue: "V"}, testToday)
			} else {
				mustApply(t, s, g.ID, tt.source, testToday, ev("old", tt.artist, tt.date))
				id = importedID(t, s, g.ID, tt.source, "old")
			}
			if tt.deleted {
				if err := s.DeleteConcert(ctx, g.ID, 0, id); err != nil {
					t.Fatal(err)
				}
			}
			want := ImportCounts{Inserted: 1}
			if tt.dup {
				want = ImportCounts{Duplicate: 1}
			}
			if got := mustApply(t, s, g.ID, "src", testToday, ev("new", tt.event, later)); got != want {
				t.Errorf("counts = %+v, want %+v", got, want)
			}
		})
	}
}

// TestApplyImportsDedupTicket: a row that day with the event's ticket link is the same show,
// whatever the titles (a member typed « Chinese Man Records : Independent Music Live », the
// venue lists « Independent Music Live »).
func TestApplyImportsDedupTicket(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, source, ticket, eventTicket string // existing row; source "" = added by hand
		dup                               bool
	}{
		{"same link by hand", "", "https://t.example/858", "https://t.example/858", true},
		{"same link, another source", "other", "https://t.example/858", "https://t.example/858", true},
		{"same link, same source: another show", "src", "https://t.example/858", "https://t.example/858", false},
		{"another link", "", "https://t.example/1", "https://t.example/2", false},
		{"no links", "", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := openTest(t)
			g := mustGroup(t, s, "g", "s")
			old := Concert{Artist: "Chinese Man Records : Independent Music Live", Date: later, Venue: "V", TicketURL: tt.ticket}
			if tt.source == "" {
				mustConcert(t, s, g.ID, mustMember(t, s, g.ID, "Léa").ID, old, testToday)
			} else {
				mustApply(t, s, g.ID, tt.source, testToday, Event{SourceID: "old", Concert: old})
			}
			want := ImportCounts{Inserted: 1}
			if tt.dup {
				want = ImportCounts{Duplicate: 1}
			}
			e := ev("new", "Independent Music Live", later)
			e.TicketURL = tt.eventTicket
			if got := mustApply(t, s, g.ID, "src", testToday, e); got != want {
				t.Errorf("counts = %+v, want %+v", got, want)
			}
		})
	}
}

// TestApplyImportsHeadroom: imports stop at MaxConcerts-memberReserve upcoming concerts,
// counted once per transaction, moves of a past row into the future included.
func TestApplyImportsHeadroom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m := mustMember(t, s, g.ID, "Léa")
	mustApply(t, s, g.ID, "src", "2026-05-01", ev("past", "P", "2026-05-31"))
	if _, err := s.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO concerts (group_id, token, artist, date, venue, created_at)
		SELECT ?, lower(hex(randomblob(12))), 'Filler', ?, 'V', '2026-01-01T00:00:00Z' FROM n`,
		MaxConcerts-memberReserve-1, g.ID, later); err != nil {
		t.Fatal(err)
	}
	// Room for one: the move into the future takes it, the new events are refused.
	got := mustApply(t, s, g.ID, "src", testToday, ev("past", "P", later), ev("a", "A", later), ev("b", "B", later))
	if want := (ImportCounts{Updated: 1, Moved: 1, Full: 2}); got != want {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
	if got := mustApply(t, s, g.ID, "src", testToday, ev("a", "A", later)); got != (ImportCounts{Full: 1}) {
		t.Fatalf("at the headroom: counts = %+v", got)
	}
	// Members keep their share.
	mustConcert(t, s, g.ID, m.ID, Concert{Artist: "Mine", Date: later, Venue: "V"}, testToday)
}

// TestPurgeOrder: at the row cap, rows go oldest first by category, never a live upcoming one.
func TestPurgeOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m := mustMember(t, s, g.ID, "Léa")
	row := func(source, date string, deleted, answered bool) int64 {
		t.Helper()
		var id int64
		if source == "" {
			id = mustConcert(t, s, g.ID, m.ID, Concert{Artist: "A", Date: date, Venue: "V"}, "2026-01-01")
		} else {
			mustApply(t, s, g.ID, source, "2026-01-01", ev(date+source, "A", date))
			id = importedID(t, s, g.ID, source, date+source)
		}
		if answered {
			if err := s.SetStatus(ctx, g.ID, id, m.ID, Interested); err != nil {
				t.Fatal(err)
			}
		}
		if deleted {
			if err := s.DeleteConcert(ctx, g.ID, 0, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	upcomingTombstone := row("src", "2026-06-02", true, false)
	pastAnswered := row("src", "2026-05-02", false, true)
	pastByHand := row("", "2026-05-01", false, false)
	upcomingDeleted := row("", "2026-06-03", true, false)
	pastUnanswered := row("src", "2026-05-03", false, false)
	pastDeleted := row("", "2026-05-04", true, false)
	keep := []int64{row("src", "2026-06-04", false, false), row("", "2026-06-05", false, false)}
	want := []int64{pastDeleted, pastUnanswered, upcomingDeleted, pastByHand, pastAnswered, upcomingTombstone}

	fill := func() { // to the row cap, with live upcoming rows
		t.Helper()
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM concerts WHERE group_id = ?", g.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
			INSERT INTO concerts (group_id, token, artist, date, venue, created_at)
			SELECT ?, lower(hex(randomblob(12))), 'Filler', ?, 'V', '2026-01-01T00:00:00Z' FROM n`, 2*MaxConcerts-n, g.ID, later); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(id int64) bool {
		_, err := s.Concert(ctx, g.ID, id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		return err == nil
	}
	purge := func() {
		t.Helper()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if err := purgeIfFull(ctx, tx, g.ID, testToday); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range append(want, 0) {
		fill()
		purge()
		for _, gone := range want[:i] {
			if exists(gone) {
				t.Fatalf("purge %d: row %d came back", i, gone)
			}
		}
		for _, other := range append(want[min(i+1, len(want)):], keep...) {
			if !exists(other) {
				t.Fatalf("purge %d: row %d purged, want %d first", i, other, id)
			}
		}
		if id != 0 && exists(id) {
			t.Fatalf("purge %d: row %d kept", i, id)
		}
	}
}
