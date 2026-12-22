package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestMigrateEventDetailsMore: migration 0019 marks every event page to read again, a date-only
// row too, and keeps what each gave.
func TestMigrateEventDetailsMore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ms, func(m migration) bool { return m.name == "0019_event_details_more.sql" })
	if i < 0 {
		t.Fatal("no migration 0019_event_details_more.sql")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(ctx, db, ms[:i]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO event_details (source, source_id, date, time, price, ticket_url, address, listen, read_at)
			VALUES ('src', 'full', '2026-03-14', '20:30', '9 €', 'https://example.com/t', '1 rue X', 'A	https://a.bandcamp.com', '2026-01-01T00:00:00Z'),
			('src', 'gone', '2026-03-15', NULL, NULL, NULL, NULL, NULL, '2026-01-01T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, ms[:i+1]); err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT source_id, coalesce(time, ''), coalesce(price, ''), coalesce(ticket_url, ''),
		coalesce(address, ''), coalesce(listen, ''), read_at IS NULL FROM event_details ORDER BY source_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var id, tm, price, link, address, listen string
		var unread bool
		if err := rows.Scan(&id, &tm, &price, &link, &address, &listen, &unread); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s|%s|%s|%s|%s|%s|%v", id, tm, price, link, address, listen, unread))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"full|20:30|9 €|https://example.com/t|1 rue X|A\thttps://a.bandcamp.com|true", "gone||||||true"}
	if !slices.Equal(got, want) {
		t.Errorf("event_details = %q, want %q", got, want)
	}
}

// unreadAfter applies the migrations before name, then rows (an INSERT), then name: the
// event_details rows left unread, by source_id.
func unreadAfter(t *testing.T, name, rows string) []string {
	t.Helper()
	ctx := context.Background()
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ms, func(m migration) bool { return m.name == name })
	if i < 0 {
		t.Fatalf("no migration %s", name)
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(ctx, db, ms[:i]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, ms[:i+1]); err != nil {
		t.Fatal(err)
	}
	res, err := db.QueryContext(ctx, `SELECT source_id FROM event_details WHERE read_at IS NULL ORDER BY source_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Close() }()
	var got []string
	for res.Next() {
		var id string
		if err := res.Scan(&id); err != nil {
			t.Fatal(err)
		}
		got = append(got, id)
	}
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

const readAt = "'2026-12-01T00:00:00Z'"

// TestMigrateRereadBelle: migration 0027 marks La Belle Électrique's rows without a ticket link
// to read again, and only those.
func TestMigrateRereadBelle(t *testing.T) {
	t.Parallel()
	got := unreadAfter(t, "0027_event_details_reread_belle.sql", `
		INSERT INTO event_details (source, source_id, date, ticket_url, description, read_at) VALUES
			('belle-electrique', 'neither', '2026-12-09', NULL, NULL, `+readAt+`),
			('belle-electrique', 'empty-link', '2026-12-09', '', 'Texte', `+readAt+`),
			('belle-electrique', 'no-description', '2026-12-09', 'https://billetterie.example/1', NULL, `+readAt+`),
			('belle-electrique', 'both', '2026-12-09', 'https://billetterie.example/2', 'Texte', `+readAt+`),
			('belle-electrique', 'unread', '2026-12-09', NULL, NULL, NULL),
			('amperage', 'other-venue', '2026-12-09', NULL, NULL, `+readAt+`);`)
	if want := []string{"empty-link", "neither", "unread"}; !slices.Equal(got, want) {
		t.Errorf("unread rows = %q, want %q", got, want)
	}
}

// TestMigrateRereadGlued: migration 0028 marks La Belle Électrique's rows whose description
// glues a lowercase letter to a capital to read again, and only those.
func TestMigrateRereadGlued(t *testing.T) {
	t.Parallel()
	got := unreadAfter(t, "0028_event_details_reread_glued.sql", `
		INSERT INTO event_details (source, source_id, date, description, read_at) VALUES
			('belle-electrique', 'glued', '2026-12-09', 'Léman'||char(10)||'LémanLéman sait', `+readAt+`),
			('belle-electrique', 'spaced', '2026-12-09', 'Léman'||char(10)||'Léman sait', `+readAt+`),
			('belle-electrique', 'no-description', '2026-12-09', NULL, `+readAt+`),
			('amperage', 'other-venue', '2026-12-09', 'SauvageAloïse', `+readAt+`);`)
	if want := []string{"glued"}; !slices.Equal(got, want) {
		t.Errorf("unread rows = %q, want %q", got, want)
	}
}

// TestMigrateAfterOn: migration 0029 leaves every existing member without an « Après mes sorties » date.
func TestMigrateAfterOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ms, func(m migration) bool { return m.name == "0029_member_after_on.sql" })
	if i < 0 {
		t.Fatal("no migration 0029_member_after_on.sql")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(ctx, db, ms[:i]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO groups (id, name, secret_hash, created_at) VALUES (1, 'Potes', x'00', '2026-01-01T00:00:00Z');
		INSERT INTO members (group_id, name, name_key, reminded_on, created_at) VALUES
			(1, 'Léa', 'lea', '2026-12-06', '2026-01-01T00:00:00Z'), (1, 'Tom', 'tom', NULL, '2026-01-01T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, ms[:i+1]); err != nil {
		t.Fatal(err)
	}
	var n, set int
	if err := db.QueryRowContext(ctx, "SELECT count(*), count(after_on) FROM members").Scan(&n, &set); err != nil {
		t.Fatal(err)
	}
	if n != 2 || set != 0 {
		t.Errorf("%d members, %d with after_on; want 2, 0", n, set)
	}
}

// TestMigrateFromPreviousSlice builds a database as the previous slice left it,
// with data, then checks Open migrates it and the data survives.
func TestMigrateFromPreviousSlice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, ms[:len(ms)-1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO groups (id, name, secret_hash, created_at) VALUES (1, 'Old', ?, '2026-01-01T00:00:00Z');
		INSERT INTO members (id, group_id, name, name_key, created_at) VALUES (1, 1, 'Léa', 'léa', '2026-01-01T00:00:00Z');
		INSERT INTO concerts (id, group_id, token, artist, date, venue, created_by, created_at)
			VALUES (1, 1, '0123456789abcdef01234567', 'A', '2026-03-14', 'V', 1, '2026-01-01T00:00:00Z');
		INSERT INTO members (id, group_id, name, name_key, created_at) VALUES (2, 1, 'Marc', 'marc', '2026-01-01T00:00:00Z');
		INSERT INTO members (id, group_id, name, name_key, created_at, own_push_kinds) VALUES (3, 1, 'Zoé', 'zoé', '2026-01-01T00:00:00Z', 'todo activity');
		INSERT INTO statuses (concert_id, member_id, status, rating, ticket, ticket_at) VALUES (1, 1, 'going', 'hated', NULL, NULL), (1, 2, 'interested', NULL, NULL, NULL);
		INSERT INTO concert_revisions (id, concert_id, artist, date, venue, edited_by, edited_at)
			VALUES (1, 1, 'Before', '2026-03-14', 'V', 1, '2026-01-02T00:00:00Z');
		INSERT INTO event_details (source, source_id, date, time, description, read_at)
			VALUES ('src', 'e', '2026-03-14', '20:30', 'Un.', '2026-01-01T00:00:00Z');`,
		hashSecret("old")); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(ctx, path, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	g, err := s.GroupBySecret(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Concert(ctx, g.ID, 1)
	if err != nil || c.AddedBy != "Léa" || c.Price != "" || c.Description != "" || c.Source != "" || c.LastRevID != 1 || c.Token != "0123456789abcdef01234567" {
		t.Fatalf("Concert = %+v, %v", c, err)
	}
	// Answers given before Web Push never notify; an unclaimed member follows the default, or its own kinds.
	var unset int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM statuses WHERE answered_at IS NULL").Scan(&unset); err != nil || unset != 2 {
		t.Errorf("statuses without answered_at: %d, %v", unset, err)
	}
	// A member not seen since the migration has no date yet.
	// Nobody has a feed yet: NULL tokens, which the unique index accepts for several members.
	if m, err := s.Member(ctx, g.ID, 1); err != nil || strings.Join(m.PushKinds, " ") != DefaultPushKinds || m.SeenOn != "" || m.FeedToken != "" {
		t.Errorf("Member = %+v, %v", m, err)
	}
	if m, err := s.Member(ctx, g.ID, 3); err != nil || fmt.Sprint(m.PushKinds) != "[todo activity]" || !m.Override {
		t.Errorf("Member = %+v, %v", m, err)
	}
	var tokens int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM members WHERE feed_token IS NOT NULL").Scan(&tokens); err != nil || tokens != 0 {
		t.Errorf("members with a feed token: %d, %v", tokens, err)
	}
	if _, err := s.SetFeedToken(ctx, "old", 2); err != nil {
		t.Errorf("SetFeedToken after the migration: %v", err)
	}
	if d, err := s.EventDetail(ctx, "src", "e"); err != nil || d.Time != "20:30" || d.Description != "Un." || d.ReadAt.IsZero() {
		t.Fatalf("EventDetail = %+v, %v", d, err)
	}
	// Answers and ratings stay; a going member can then offer places.
	statuses := func() string {
		t.Helper()
		ss, err := s.Statuses(ctx, g.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, st := range ss {
			got[st.Member.Name] = st.Status + "/" + st.Rating + "/" + st.Ticket
		}
		return fmt.Sprint(got)
	}
	if got := statuses(); got != "map[Léa:going/hated/ Marc:interested//]" {
		t.Fatalf("Statuses = %v", got)
	}
	if err := s.SetTicket(ctx, g.ID, 1, 1, Spare2, "2026-03-01"); err != nil {
		t.Fatal(err)
	}
	if got := statuses(); got != "map[Léa:going/hated/spare2 Marc:interested//]" {
		t.Fatalf("after SetTicket: Statuses = %v", got)
	}
	// The new columns take values, and an edit records the replaced ones.
	c.Price, c.Description, c.Listen = "20 €", "Un.\n\nDeux.", "A\thttps://youtu.be/x"
	if _, err := s.UpdateConcert(ctx, g.ID, 1, 1, c, testToday); err != nil {
		t.Fatal(err)
	}
	c.Price, c.Description, c.Listen = "", "", ""
	if _, err := s.UpdateConcert(ctx, g.ID, 1, 1, c, testToday); err != nil {
		t.Fatal(err)
	}
	rs, err := s.Revisions(ctx, g.ID, 1)
	if err != nil || len(rs) != 3 || rs[0].Price != "20 €" || rs[0].Description != "Un.\n\nDeux." || rs[0].Listen != "A\thttps://youtu.be/x" || rs[2].Artist != "Before" || rs[2].Price != "" {
		t.Fatalf("Revisions = %+v, %v", rs, err)
	}
}

func TestMembers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	other := mustGroup(t, s, "other", "s2")

	for _, name := range []string{"Zoé", "élodie", "Marc"} {
		if _, err := s.CreateMember(ctx, g.ID, name, 0); err != nil {
			t.Fatal(err)
		}
	}
	marc, err := s.CreateMember(ctx, g.ID, "MARC", 0)
	if !errors.Is(err, ErrDuplicate) || marc.Name != "Marc" {
		t.Fatalf("CreateMember(MARC) = %v, %v; want ErrDuplicate with the existing Marc", marc, err)
	}
	if _, err := s.CreateMember(ctx, g.ID, "Élodie", 0); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("CreateMember(Élodie) err = %v; want ErrDuplicate (Unicode case folding)", err)
	}
	if _, err := s.CreateMember(ctx, other.ID, "Marc", 0); err != nil {
		t.Fatalf("same name in another group: %v", err)
	}

	ms, err := s.Members(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(ms); got != fmt.Sprintf("[{%d Marc [] false   0 } {%d Zoé [] false   0 } {%d élodie [] false   0 }]", marc.ID, ms[1].ID, ms[2].ID) {
		t.Fatalf("Members = %s", got)
	}
	if _, err := s.Member(ctx, other.ID, marc.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Member from another group: err = %v, want ErrNotFound", err)
	}

	if err := s.DeleteMember(ctx, g.ID, "marc"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMember(ctx, g.ID, "marc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeleteMember: err = %v, want ErrNotFound", err)
	}
}

func TestMemberSummaries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	zoe := mustMember(t, s, g.ID, "Zoé")
	lea := mustMember(t, s, g.ID, "léa")
	c1 := mustConcert(t, s, g.ID, zoe.ID, Concert{Artist: "A", Date: "2026-03-01", Venue: "V"}, "2026-01-02")
	c2 := mustConcert(t, s, g.ID, zoe.ID, Concert{Artist: "B", Date: "2026-03-02", Venue: "V"}, "2026-01-02")
	for _, c := range []int64{c1, c2} {
		if err := s.SetStatus(ctx, g.ID, c, zoe.ID, Going); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteConcert(ctx, g.ID, 0, c2); err != nil { // neither its answer nor its creation count
		t.Fatal(err)
	}
	if err := s.Subscribe(ctx, 0, []PushTarget{{GroupID: g.ID, MemberID: zoe.ID}}, "https://push.example/1", []byte("k"), []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSeen(ctx, zoe.ID, "2026-01-03"); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Member(ctx, g.ID, zoe.ID); err != nil || m.SeenOn != "2026-01-03" {
		t.Fatalf("Member = %+v, %v; want SeenOn 2026-01-03", m, err)
	}

	ms, err := s.MemberSummaries(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []MemberSummary{
		{Name: lea.Name, CreatedAt: "2026-01-02T03:04:05Z", PushKinds: "todo added activity"},
		{Name: "Zoé", CreatedAt: "2026-01-02T03:04:05Z", SeenOn: "2026-01-03", Answers: 1, Added: 1, Devices: 1, PushKinds: "todo added activity"},
	}
	if !slices.Equal(ms, want) {
		t.Errorf("MemberSummaries =\n%+v, want\n%+v", ms, want)
	}
}

func TestRenameMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s1")
	other := mustGroup(t, s, "other", "s2")
	lea := mustMember(t, s, g.ID, "lea")
	mustMember(t, s, g.ID, "Zoé")
	elsewhere := mustMember(t, s, other.ID, "lea")

	for _, tc := range []struct {
		from, to string
		want     error
	}{
		{"LEA", "Léa", nil}, // looked up case-insensitively; keeps the id, hence the answers
		{"léa", "LÉA", nil}, // a case-only change is not a duplicate of itself
		{"Léa", "zoé", ErrDuplicate},
		{"Marc", "Max", ErrNotFound},
	} {
		if err := s.RenameMember(ctx, g.ID, tc.from, tc.to); !errors.Is(err, tc.want) {
			t.Errorf("RenameMember(%q, %q) err = %v, want %v", tc.from, tc.to, err, tc.want)
		}
	}
	if m, _ := s.Member(ctx, g.ID, lea.ID); m.Name != "LÉA" {
		t.Errorf("renamed member = %q, want LÉA", m.Name)
	}
	if _, err := s.CreateMember(ctx, g.ID, "léa", 0); !errors.Is(err, ErrDuplicate) {
		t.Errorf("CreateMember(léa) after rename: err = %v, want ErrDuplicate (name_key updated)", err)
	}
	if m, _ := s.Member(ctx, other.ID, elsewhere.ID); m.Name != "lea" {
		t.Errorf("member of another group renamed to %q", m.Name)
	}
}

func TestGroupsAndRotateSecret(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "old")
	lea, err := s.CreateMember(ctx, g.ID, "Léa", 0)
	if err != nil {
		t.Fatal(err)
	}
	other := mustGroup(t, s, "other", "o")
	zoe := mustMember(t, s, other.ID, "Zoé")
	feeds := map[int64]string{}
	for secret, m := range map[string]Member{"old": lea, "o": zoe} {
		if feeds[m.ID], err = s.SetFeedToken(ctx, secret, m.ID); err != nil {
			t.Fatal(err)
		}
	}

	gs, err := s.Groups(ctx)
	if err != nil || len(gs) != 2 || gs[0].Members != 1 || gs[0].Name != "g" {
		t.Fatalf("Groups = %+v, %v", gs, err)
	}

	if err := s.RotateSecret(ctx, g.ID, "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GroupBySecret(ctx, "old"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old secret still works: %v", err)
	}
	if got, err := s.GroupBySecret(ctx, "new"); err != nil || got.ID != g.ID {
		t.Fatalf("GroupBySecret(new) = %v, %v", got, err)
	}
	// The old link's holder could have read or created any member's feed: they go, another group's stay.
	if _, _, err := s.FeedByToken(ctx, feeds[lea.ID]); !errors.Is(err, ErrNotFound) {
		t.Errorf("feed after rotation: err = %v, want ErrNotFound", err)
	}
	if _, _, err := s.FeedByToken(ctx, feeds[zoe.ID]); err != nil {
		t.Errorf("another group's feed after rotation: %v", err)
	}
	// A « Nouvelle adresse » that passed the old secret before the rotation creates nothing after it.
	if _, err := s.SetFeedToken(ctx, "old", lea.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetFeedToken with the old secret: err = %v, want ErrNotFound", err)
	}
	if m, err := s.Member(ctx, g.ID, lea.ID); err != nil || m.FeedToken != "" {
		t.Errorf("Member = %+v, %v; want no FeedToken", m, err)
	}
	if err := s.RotateSecret(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown group: err = %v, want ErrNotFound", err)
	}
}

// SetNewsSeen only moves forward, and AccountMember reads it; an unknown member changes nothing.
func TestSetNewsSeen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g := mustGroup(t, s, "g", "s")
	m, err := s.CreateMember(ctx, g.ID, "Léa", NewAccount)
	if err != nil {
		t.Fatal(err)
	}
	other := mustMember(t, s, g.ID, "Tom")
	seen := func(want string) {
		t.Helper()
		got, err := s.AccountMember(ctx, g.ID, m.AccountID)
		if err != nil {
			t.Fatal(err)
		}
		if got.NewsSeenAt != want {
			t.Errorf("NewsSeenAt = %q, want %q", got.NewsSeenAt, want)
		}
	}
	seen("")
	for _, step := range []struct{ at, want string }{
		{"2026-06-01T20:00:00Z", "2026-06-01T20:00:00Z"},
		{"2026-06-01T20:00:01Z", "2026-06-01T20:00:01Z"}, // later: moves
		{"2026-06-01T19:00:00Z", "2026-06-01T20:00:01Z"}, // earlier: kept
		{"2026-06-01T20:00:01Z", "2026-06-01T20:00:01Z"}, // equal: kept
	} {
		if err := s.SetNewsSeen(ctx, m.ID, step.at); err != nil {
			t.Fatal(err)
		}
		seen(step.want)
	}
	if err := s.SetNewsSeen(ctx, 999, "2027-01-01T00:00:00Z"); err != nil {
		t.Errorf("unknown member: %v", err)
	}
	seen("2026-06-01T20:00:01Z")
	if got, err := s.Member(ctx, g.ID, other.ID); err != nil || got.NewsSeenAt != "" {
		t.Errorf("Tom: %q, %v; want untouched", got.NewsSeenAt, err)
	}
}

// TestMigrateNewsSeen: migration 0037 starts existing members « all seen »; later ones start NULL.
func TestMigrateNewsSeen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, apply := migrateBefore(t, "0037_news_seen.sql")
	if _, err := db.ExecContext(ctx, `INSERT INTO groups (id, name, secret_hash, created_at) VALUES (1, 'A', x'01', '2026-01-01T00:00:00Z');
		INSERT INTO members (id, group_id, name, name_key, created_at) VALUES (1, 1, 'a', 'a', '2026-01-01T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	apply()
	if _, err := db.ExecContext(ctx, `INSERT INTO members (id, group_id, name, name_key, created_at) VALUES (2, 1, 'b', 'b', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	var before string
	var after sql.NullString
	if err := db.QueryRowContext(ctx, "SELECT (SELECT news_seen_at FROM members WHERE id = 1), (SELECT news_seen_at FROM members WHERE id = 2)").Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(time.RFC3339, before); err != nil || !strings.HasSuffix(before, "Z") || len(before) != len("2026-01-01T00:00:00Z") {
		t.Errorf("existing member: news_seen_at %q, want UTC RFC 3339 in whole seconds", before)
	}
	if after.Valid {
		t.Errorf("new member: news_seen_at %q, want NULL", after.String)
	}
}

// TestMemberProgressPushDevices: push subscriptions count by device, two endpoints of one device once, a row from
// before accounts alone; another group's rows don't count.
func TestMemberProgressPushDevices(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openTest(t)
	g, other := mustGroup(t, s, "g", "s1"), mustGroup(t, s, "other", "s2")
	lea := mustClaimed(t, s, g.ID, "Léa", NewAccount)
	lea2 := mustClaimed(t, s, other.ID, "Léa", lea.AccountID)
	phone, laptop := mustDevice(t, s, lea.AccountID), mustDevice(t, s, lea.AccountID)
	const ep = "https://fcm.googleapis.com/fcm/send/"
	for _, sub := range []struct {
		device int64
		target PushTarget
		ep     string
	}{
		{phone.ID, PushTarget{g.ID, lea.ID}, ep + "a"},
		{phone.ID, PushTarget{g.ID, lea.ID}, ep + "b"}, // the same phone, its endpoint renewed
		{0, PushTarget{g.ID, lea.ID}, ep + "c"},        // from before accounts
		{laptop.ID, PushTarget{other.ID, lea2.ID}, ep + "d"},
	} {
		if err := s.Subscribe(ctx, sub.device, []PushTarget{sub.target}, sub.ep, []byte("k"), []byte("a")); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.MemberProgress(ctx, lea.ID, "2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Progress{PushDevices: 2, Devices: 2}); p != want {
		t.Errorf("MemberProgress = %+v, want %+v", p, want)
	}
	if _, err := s.MemberProgress(ctx, 999, "2026-01-01"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown member: err = %v, want ErrNotFound", err)
	}
}
