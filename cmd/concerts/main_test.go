package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"concerts/internal/store"
)

// TestServeSocketActivation passes a Unix listener as fd 3 to a child serve, as systemd does.
func TestServeSocketActivation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		listenPID string
		pidNS     bool
	}{
		{"LISTEN_PID matches", "$$", false},
		// systemd 257 with PrivatePIDs=yes sets LISTEN_PID to a host PID while the service is PID 1.
		{"PID 1 in a PID namespace", "999999", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testServeSocket(t, tc.listenPID, tc.pidNS)
		})
	}
}

func testServeSocket(t *testing.T, listenPID string, pidNS bool) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "s") // sun_path holds 108 bytes: keep the name short
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	f, err := ln.File()
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()

	// POSIX leaves unspecified whether `VAR=x exec …` exports VAR; export does.
	cmd := exec.Command("sh", "-c", `export LISTEN_PID=`+listenPID+` LISTEN_FDS=1; exec "$0" "$@"`, os.Args[0], "-test.run=^TestServeSocketChild$") //nolint:gosec // G204: re-runs this test binary
	if pidNS {
		// sh, then serve, is PID 1; SIGTERM reaches serve directly.
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWPID,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}},
		}
	}
	cmd.ExtraFiles = []*os.File{f} // fd 3
	cmd.Env = append(os.Environ(), "SERVE_SOCKET_CHILD=1",
		"CONCERTS_DB="+filepath.Join(dir, "c.db"), "CONCERTS_BASE_URL=http://concerts.test",
		"CONCERTS_ADDR=unused:bad",                         // a TCP fallback fails instead of passing
		"GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0") // see CLAUDE.md Pitfalls
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close() // the child holds the only copy: if it dies, connect fails instead of hanging
	done := false
	t.Cleanup(func() {
		if !done {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	// No readiness wait: the request sits in the socket's backlog until the child accepts it.
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}
	resp, err := (&http.Client{Transport: tr}).Get("http://concerts/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	tr.CloseIdleConnections()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "ok" {
		t.Errorf("GET /healthz = %d %q, want 200 ok", resp.StatusCode, body)
	}

	_ = cmd.Process.Signal(syscall.SIGTERM)
	err = cmd.Wait()
	done = true
	if err != nil {
		t.Fatalf("child: %v\n%s", err, &out)
	}
	if _, err := os.Stat(sock); err != nil {
		t.Errorf("socket file gone after shutdown (systemd owns it; requests would fail until the socket unit restarts): %v", err)
	}
	if !strings.Contains(out.String(), "addr="+sock) {
		t.Errorf("child did not log the inherited socket:\n%s", &out)
	}
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	now := func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "c.db"), now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// noSnapshot is a cli.snapshot without CONCERTS_SNAPSHOT_DIR.
func noSnapshot(context.Context, int64) error { return nil }

func TestRenameMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "g", "s")
	if err != nil {
		t.Fatal(err)
	}
	m, err := st.CreateMember(ctx, g.ID, "Lea", 0)
	if err != nil {
		t.Fatal(err)
	}

	if err := renameMember(ctx, st, io.Discard, strconv.FormatInt(g.ID, 10), "lea", "\u200bLéa"); err == nil {
		t.Error("invisible character accepted")
	}
	var out bytes.Buffer
	if err := renameMember(ctx, st, &out, strconv.FormatInt(g.ID, 10), "lea", "  Léa   B. "); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Member(ctx, g.ID, m.ID); got.Name != "Léa B." {
		t.Errorf("name = %q, want the cleaned %q", got.Name, "Léa B.")
	}
	if want := fmt.Sprintf("member \"lea\" of group %d renamed \"Léa B.\"\n", g.ID); out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
	out.Reset()
	if err := deleteMember(ctx, st, &out, noSnapshot, strconv.FormatInt(g.ID, 10), "léa b."); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("member \"léa b.\" of group %d deleted\n", g.ID); out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
}

func TestGroupCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "Les  copains", "s") // stored as given: new-group cleans before
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, g.ID, "Lea", 0); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(g.ID, 10)
	var out bytes.Buffer

	if err := renameGroup(ctx, st, &out, id, "\u200bX"); err == nil {
		t.Error("invisible character accepted")
	}
	if err := renameGroup(ctx, st, &out, id, "  Les   amis "); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("group %d renamed \"Les amis\"\n", g.ID); out.String() != want {
		t.Errorf("rename output %q, want %q", out.String(), want)
	}

	out.Reset()
	if err := listGroups(ctx, st, &out); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(out.String(), "\n"); !strings.HasPrefix(lines[0], "ID  NAME      MEMBERS  CONCERTS  CREATED") ||
		!strings.HasPrefix(lines[1], id+"   Les amis  1        0         ") {
		t.Errorf("list-groups output:\n%s", out.String())
	}

	out.Reset()
	var notes bytes.Buffer
	if err := rotateSecret(ctx, st, &out, &notes, "https://x", id); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "https://x/g/") || !strings.Contains(notes.String(), "recreates it (« Mon agenda » on « Quoi de neuf »)") {
		t.Errorf("rotate-secret output %q, notes %q", out.String(), notes.String())
	}

	err = deleteGroup(ctx, st, io.Discard, noSnapshot, id, "Les copains")
	if err == nil || err.Error() != fmt.Sprintf(`group %d is named "Les amis", not "Les copains": nothing deleted`, g.ID) {
		t.Errorf("wrong name: err = %v", err)
	}
	out.Reset()
	if err := deleteGroup(ctx, st, &out, noSnapshot, id, " Les  amis"); err != nil { // cleaned like new-group's
		t.Fatal(err)
	}
	if want := fmt.Sprintf("group %d \"Les amis\" deleted: 1 members, 0 concerts\n", g.ID); out.String() != want {
		t.Errorf("delete output %q, want %q", out.String(), want)
	}

	raw, err := st.CreateGroup(ctx, " Old  raw", "s2") // before new-group cleaned names
	if err != nil {
		t.Fatal(err)
	}
	if err := deleteGroup(ctx, st, io.Discard, noSnapshot, strconv.FormatInt(raw.ID, 10), " Old  raw"); err != nil {
		t.Errorf("raw name as listed: %v", err)
	}
}

func TestMergeMembersCommand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "g", "s")
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(g.ID, 10)
	var ms []store.Member
	for _, name := range []string{"Lea", "Zoé"} {
		m, err := st.CreateMember(ctx, g.ID, name, 0)
		if err != nil {
			t.Fatal(err)
		}
		ms = append(ms, m)
	}
	c, err := st.CreateConcert(ctx, g.ID, ms[0].ID, store.Concert{Artist: "Muse", Date: "2027-01-02", Venue: "V"}, "2026-06-01")
	if err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{store.Going, store.Interested} {
		if err := st.SetStatus(ctx, g.ID, c, ms[i].ID, status); err != nil {
			t.Fatal(err)
		}
	}

	var out bytes.Buffer
	err = mergeMembers(ctx, st, &out, noSnapshot, id, "Lea", "Zoé")
	if want := "\"Lea\" and \"Zoé\" answered these concerts differently:\n  2027-01-02  Muse\n" +
		"have \"Lea\" clear these answers in the app, then rerun; or keep both names\n"; err == nil || out.String() != want {
		t.Errorf("conflict: err = %v, output %q, want %q", err, out.String(), want)
	}
	if err := st.SetStatus(ctx, g.ID, c, ms[0].ID, store.Interested); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := mergeMembers(ctx, st, &out, noSnapshot, id, "Lea", "Zoé"); err != nil {
		t.Fatal(err)
	}
	if want := "\"Lea\" merged into \"Zoé\": 0 answers, 1 concerts, 0 devices moved (notifications: added reminders tickets);\n" +
		"browsers signed in as \"Lea\" are now \"Zoé\", unless \"Zoé\" had an account: then they get the invitation\n"; out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
}

func TestListMembers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "g", "s")
	if err != nil {
		t.Fatal(err)
	}
	for name, account := range map[string]int64{"Zoé": 0, "léa": store.NewAccount} {
		if _, err := st.CreateMember(ctx, g.ID, name, account); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := listMembers(ctx, st, &out, strconv.FormatInt(g.ID, 10)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "NAME") ||
		strings.Join(strings.Fields(lines[1]), " ") != "léa compte 2026-06-01 - 0 0 0 added reminders tickets" ||
		!strings.HasPrefix(lines[2], "Zoé  ") || strings.Fields(lines[2])[1] != "libre" {
		t.Errorf("list-members output:\n%s", out.String())
	}
	if err := listMembers(ctx, st, &out, "x"); err == nil {
		t.Error("non-numeric group id accepted")
	}
}

func TestAccountCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "Les copains", "s")
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateGroup(ctx, "Boulot", "s2")
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(g.ID, 10)
	zoe, err := st.CreateMember(ctx, g.ID, "Zoé", 0)
	if err != nil {
		t.Fatal(err)
	}
	lea, token, err := st.CreateMemberSignIn(ctx, g.ID, "Léa", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, other.ID, "Léa B.", lea.AccountID); err != nil {
		t.Fatal(err)
	}

	for _, cmd := range []func(context.Context, *store.Store, io.Writer, string, string) error{signOut, release} {
		if err := cmd(ctx, st, io.Discard, id, "zoé"); err == nil || !strings.Contains(err.Error(), "free") && !strings.Contains(err.Error(), "not claimed") {
			t.Errorf("on a free member: err = %v, want one saying it is free", err)
		}
	}
	if err := deviceCode(ctx, st, io.Discard, id, "Nobody"); err == nil {
		t.Error("device-code for an unknown member succeeded")
	}

	var out bytes.Buffer
	if err := deviceCode(ctx, st, &out, id, "léa"); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("account holding:\n  \"Léa\" in group %d \"Les copains\"\n  \"Léa B.\" in group %d \"Boulot\"\n"+
		"code ddd ddd, valid until 15:00 (Paris), once, typed on group %d's invitation\n", g.ID, other.ID, g.ID)
	digits := regexp.MustCompile(`code (\d{3}) (\d{3}),`)
	m := digits.FindStringSubmatch(out.String())
	if m == nil || digits.ReplaceAllString(out.String(), "code ddd ddd,") != want {
		t.Fatalf("device-code output:\n%s\nwant:\n%s", out.String(), want)
	}
	if got, _, err := st.UseDeviceCode(ctx, m[1]+m[2], g.ID, 0); err != nil || got != lea.AccountID {
		t.Errorf("UseDeviceCode = %d, %v; want Léa's account %d", got, err, lea.AccountID)
	}

	out.Reset()
	if err := deviceCode(ctx, st, &out, id, "Zoé"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "\"Zoé\" was free: claimed for a new account\naccount holding:\n  \"Zoé\"") {
		t.Errorf("device-code on a free member:\n%s", out.String())
	}
	if got, err := st.Member(ctx, g.ID, zoe.ID); err != nil || got.AccountID == 0 || got.AccountID == lea.AccountID {
		t.Errorf("Zoé = %+v, %v; want claimed by a new account", got, err)
	}

	out.Reset()
	if err := signOut(ctx, st, &out, id, "Léa"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\"Léa B.\" in group") || !strings.Contains(out.String(), "every device signed out") {
		t.Errorf("sign-out output:\n%s", out.String())
	}
	if _, err := st.DeviceAccount(ctx, token); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Léa's device after sign-out: %v, want ErrNotFound", err)
	}

	out.Reset()
	if err := release(ctx, st, &out, id, "léa"); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Member(ctx, g.ID, lea.ID); err != nil || got.AccountID != 0 {
		t.Errorf("Léa after release = %+v, %v; want free", got, err)
	}
	if err := release(ctx, st, io.Discard, id, "léa"); err == nil {
		t.Error("released twice")
	}
}

func TestVenueCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "g", "s")
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(g.ID, 10)
	if err := followVenue(ctx, st, io.Discard, id, "nowhere"); err == nil {
		t.Error("unknown venue followed")
	}
	if err := followVenue(ctx, st, io.Discard, "999", "mc2"); err == nil {
		t.Error("unknown group followed a venue")
	}
	for _, key := range []string{"mc2", "lilyade", "mc2"} { // following twice changes nothing
		if err := followVenue(ctx, st, io.Discard, id, key); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := followVenue(ctx, st, &out, id, "mc2"); err != nil || out.String() != "group 1 follows mc2: imported from the next sync\n" {
		t.Errorf("follow-venue: %v, output %q", err, out.String())
	}
	out.Reset()
	if err := listVenues(ctx, st, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"KEY", "mc2  ", "MC2", "La Belle Électrique", "retour-de-scene"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("list-venues lacks %q:\n%s", want, out.String())
		}
	}
	for _, line := range strings.Split(out.String(), "\n") {
		following := strings.HasSuffix(line, " "+id)
		if (strings.HasPrefix(line, "mc2 ") || strings.HasPrefix(line, "lilyade ")) != following {
			t.Errorf("list-venues line %q: want group %s on mc2 and lilyade only", line, id)
		}
	}
	out.Reset()
	if err := unfollowVenue(ctx, st, &out, noSnapshot, id, "mc2"); err != nil {
		t.Fatal(err)
	}
	if want := "group 1 no longer follows mc2: 0 imported concerts deleted (nobody answered or edited them beyond their genre)\n"; out.String() != want {
		t.Errorf("unfollow-venue output %q, want %q", out.String(), want)
	}
	if err := unfollowVenue(ctx, st, io.Discard, noSnapshot, id, "mc2"); err == nil {
		t.Error("unfollowing a venue not followed succeeded")
	}
	if got, err := st.Followed(ctx, g.ID); err != nil || !slices.Equal(got, []string{"lilyade"}) {
		t.Errorf("followed = %v, %v; want lilyade", got, err)
	}
}

func TestOperatorCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "Les copains", "s")
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(g.ID, 10)
	if _, err := st.CreateMember(ctx, g.ID, "Zoé", 0); err != nil {
		t.Fatal(err)
	}
	lea, err := st.CreateMember(ctx, g.ID, "Léa", store.NewAccount)
	if err != nil {
		t.Fatal(err)
	}
	sources := func() string {
		t.Helper()
		var out bytes.Buffer
		if err := listSources(ctx, st, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	if got := sources(); got != "operator: aucun\nKEY  STATE  KIND  SINCE  FAILURES  LAST OK  TOLD\n" {
		t.Errorf("sources on a fresh database:\n%s", got)
	}
	if err := setOperator(ctx, st, io.Discard, id, "zoé"); err == nil || !strings.Contains(err.Error(), "free") {
		t.Errorf("set-operator on a free member: %v, want one saying it is free", err)
	}
	var out bytes.Buffer
	if err := setOperator(ctx, st, &out, id, "léa"); err != nil {
		t.Fatal(err)
	}
	if want := "account holding:\n  \"Léa\" in group 1 \"Les copains\"\nis the operator: source alerts go to its push devices\n"; out.String() != want {
		t.Errorf("set-operator output:\n%s\nwant:\n%s", out.String(), want)
	}
	if err := st.SourceResult(ctx, "mc2", store.SourceDown); err != nil {
		t.Fatal(err)
	}
	if err := st.SourceResult(ctx, store.SyncSource, ""); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("operator: account %d \"Léa\" in group 1\n", lea.AccountID) +
		"KEY   STATE    KIND  SINCE                 FAILURES  LAST OK               TOLD\n" +
		"mc2   failing  down  2026-06-01T12:00:00Z  1         -                     ok\n" +
		"sync  ok       -     2026-06-01T12:00:00Z  0         2026-06-01T12:00:00Z  ok\n"
	if got := sources(); got != want {
		t.Errorf("sources:\n%s\nwant:\n%s", got, want)
	}
	if err := unsetOperator(ctx, st, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := sources(); !strings.HasPrefix(got, "operator: aucun\n") {
		t.Errorf("sources after unset-operator:\n%s", got)
	}
}

// TestCommands: each command is in the usage, and the wrong number of arguments is refused
// before anything opens; help prints the usage without creating a database.
func TestCommands(t *testing.T) {
	t.Parallel()
	u := usage()
	var needURL, snapshotted []string
	for _, c := range commands {
		if !strings.Contains(u, "\n  "+strings.TrimSpace(c.name+" "+c.args)+" ") {
			t.Errorf("usage lacks %s", c.name)
		}
		if c.needsURL {
			needURL = append(needURL, c.name)
		}
		args := append([]string{c.name}, strings.Fields(c.args)...)
		wrong := [][]string{append(slices.Clone(args), "extra")}
		if len(args) > 1 {
			wrong = append(wrong, args[:len(args)-1])
		}
		for _, args := range wrong {
			err := run(args, slog.New(slog.DiscardHandler))
			if ue := (*usageError)(nil); !errors.As(err, &ue) || ue.usage != commandUsage(c) {
				t.Errorf("run(%q) = %v, want the usage of %s alone", args, err, c.name)
			}
		}
		if c.snapshot {
			snapshotted = append(snapshotted, c.name)
		}
	}
	if want := "(required by " + strings.Join(needURL, ", ") + ")"; !strings.Contains(u, want) {
		t.Errorf("usage lacks %q", want)
	}
	if want := "it), " + strings.Join(snapshotted, ", ") + "\n"; len(snapshotted) != 4 || !strings.Contains(u, want) {
		t.Errorf("usage lacks the snapshotting commands %q", want)
	}
	if got := commandUsage(commands[slices.IndexFunc(commands, func(c command) bool { return c.name == "merge-members" })]); got != "usage: concerts merge-members <group-id> \"<name>\" \"<into-name>\"\n"+
		"  move <name>'s answers, concerts and devices to <into-name>, then delete <name>;\n"+
		"  refused while both answered a concert differently\n" {
		t.Errorf("merge-members usage:\n%s", got)
	}
	for _, args := range [][]string{nil, {"help", "x"}, {"nope"}} {
		err := run(args, slog.New(slog.DiscardHandler))
		if ue := (*usageError)(nil); !errors.As(err, &ue) || ue.usage != u {
			t.Errorf("run(%q) = %v, want the whole usage", args, err)
		}
	}
}

// TestMainExit runs main in a child: exit codes and what reaches stderr, the journal's view of a unit.
func TestMainExit(t *testing.T) {
	t.Parallel()
	if args, ok := os.LookupEnv("CONCERTS_TEST_MAIN"); ok {
		os.Args = append([]string{"concerts"}, strings.Split(args, "\x1f")...)
		main()
		return
	}
	ctx := context.Background()
	dir := t.TempDir()
	db := filepath.Join(dir, "c.db")
	st, err := store.Open(ctx, db, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	g, err := st.CreateGroup(ctx, "g", "s")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Lea", "Zoé"} {
		if _, err := st.CreateMember(ctx, g.ID, name, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	snaps := filepath.Join(dir, "snaps")
	if err := os.Mkdir(snaps, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args      []string
		snapDir   string
		code      int
		out, err  string // err: stderr's prefix
		snapshots int
	}{
		{[]string{"rename-group", "1"}, "", 2, "", "usage: concerts rename-group <group-id> \"<new-name>\"\n  names need not be unique\n", 0},
		{[]string{"nope"}, "", 2, "", "usage: concerts <command>\n", 0},
		{[]string{"list-members", "x"}, "", 1, "", "concerts: group id \"x\": not a number (see list-groups)\n", 0},
		{[]string{"rename-group", "99", "x"}, "", 1, "", "concerts: group 99: not found\n", 0},
		{[]string{"delete-member", "1", "Nobody"}, snaps, 1, "", "concerts: member \"Nobody\" of group 1: not found\n", 0},
		{[]string{"delete-member", "1", "Zoé"}, "", 0, "member \"Zoé\" of group 1 deleted\n", "", 0},
		{[]string{"delete-member", "1", "Lea"}, snaps, 0, "backup: " + snaps + "/concerts-pre-delete-member-1-", "", 1},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMainExit$") //nolint:gosec // G204: re-runs this test binary
		cmd.Env = append(os.Environ(), "CONCERTS_TEST_MAIN="+strings.Join(tc.args, "\x1f"), "CONCERTS_DB="+db,
			"CONCERTS_SNAPSHOT_DIR="+tc.snapDir, "GORACE=atexit_sleep_ms=0")
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if code != tc.code || !strings.HasPrefix(stdout.String(), tc.out) || !strings.HasPrefix(stderr.String(), tc.err) {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want %d, %q…, %q…", tc.args, code, stdout.String(), stderr.String(), tc.code, tc.out, tc.err)
		}
		if files, _ := os.ReadDir(snaps); len(files) != tc.snapshots {
			t.Errorf("%q: %d snapshots, want %d", tc.args, len(files), tc.snapshots)
		}
	}
}

// TestHelp runs in a child: run prints to os.Stdout and reads CONCERTS_DB.
func TestHelp(t *testing.T) {
	t.Parallel()
	if os.Getenv("CONCERTS_TEST_HELP") == "1" {
		if err := run([]string{"help"}, slog.New(slog.DiscardHandler)); err != nil {
			t.Fatal(err)
		}
		return
	}
	db := filepath.Join(t.TempDir(), "none.db")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelp$") //nolint:gosec // G204: re-runs this test binary
	cmd.Env = append(os.Environ(), "CONCERTS_TEST_HELP=1", "CONCERTS_DB="+db, "GORACE=atexit_sleep_ms=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("help: %v", err)
	}
	if !strings.HasPrefix(string(out), "usage: concerts <command>\n") {
		t.Errorf("help output:\n%s", out)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Errorf("help touched the database: %v", err)
	}
}

// adminCommands are the ones deploy/admin handles itself; it passes the others on to bin/concerts.
var adminCommands = []string{"deploy", "rollback", "restore", "sync", "notify", "logs"}

func TestAdminScript(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../deploy/admin")
	if err != nil {
		t.Fatal(err)
	}
	usageText := src[bytes.Index(src, []byte("usage() {")):bytes.Index(src, []byte("\n}\n"))]
	for _, name := range adminCommands {
		if !regexp.MustCompile(`\n(\S+ \| )*` + name + `( \| \S+)*\)\n`).Match(src) {
			t.Errorf("deploy/admin has no case for %s", name)
		}
		if !bytes.Contains(usageText, []byte(name)) {
			t.Errorf("deploy/admin's usage lacks %s", name)
		}
	}
	if !bytes.Contains(usageText, []byte("'/^"+devSection+":/,$d'")) {
		t.Errorf("deploy/admin's usage does not cut bin/concerts help at %q", devSection)
	}
	if !strings.Contains(string(src), "\n*)\n\texec bin/concerts \"$@\"\n") {
		t.Error("deploy/admin no longer passes other commands on to bin/concerts")
	}
	// The case refusing an older binary after a rollback names exactly the commands that snapshot.
	var snapshotted []string
	for _, c := range commands {
		if c.snapshot {
			snapshotted = append(snapshotted, c.name)
		}
	}
	slices.Sort(snapshotted)
	m := regexp.MustCompile(`\n((?:[a-z-]+ \| )*delete-group(?: \| [a-z-]+)*)\)\n`).FindSubmatch(src)
	if m == nil {
		t.Fatal("deploy/admin has no case for the snapshotting commands")
	}
	cased := strings.Split(string(m[1]), " | ")
	slices.Sort(cased)
	if !slices.Equal(cased, snapshotted) {
		t.Errorf("deploy/admin checks the binary before %v, want %v", cased, snapshotted)
	}
}

// TestAdmin runs deploy/admin with stubs: systemctl gives the service's environment, bin/concerts
// logs its arguments with CONCERTS_SNAPSHOT_DIR, and its help can fail or predate snapshots.
func TestAdmin(t *testing.T) {
	t.Parallel()
	script, err := filepath.Abs("../../deploy/admin")
	if err != nil {
		t.Fatal(err)
	}
	stubs := t.TempDir()
	for name, body := range map[string]string{
		"systemctl": `[ "$1" = show ] && echo 'CONCERTS_BASE_URL=https://x.example CONCERTS_DB=data/c.db'
[ "$1" = cat ] && [ -z "${OLD_BACKUP_UNIT-}" ] && echo 'ExecStart=/bin/sh -c '\''exec /home/x/bin/concerts nightly-backup "backups/x.db"'\'
exit 0`,
		"sudo": "exit 0",
		"curl": "exit 0",
	} {
		if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // G306: an executable stub
			t.Fatal(err)
		}
	}
	// OLD_BINARY: a binary from before in-binary snapshots, as after a rollback.
	concerts := `echo "$* [$CONCERTS_SNAPSHOT_DIR]" >>"$HOME/calls"
case $1 in
help)
	printf 'usage: concerts <command>\n\ngroups:\n  list-groups  ids\n\nserver and development:\n  serve  x\n'
	[ -n "${OLD_BINARY-}" ] || printf 'environment:\n  CONCERTS_SNAPSHOT_DIR\n'
	[ -z "${HELP_FAILS-}" ] || exit 1 # after its output: only the exit code tells
	;;
esac
`
	for _, tc := range []struct {
		name  string
		args  []string
		env   string
		code  int
		calls string // bin/concerts' arguments then [CONCERTS_SNAPSHOT_DIR], one call per line
	}{
		{"help", []string{"help"}, "", 0, "help [backups]\n"},
		{"dev refused", []string{"demo"}, "", 2, ""},
		{"passed on", []string{"list-groups"}, "", 0, "list-groups [backups]\n"},
		{"nightly-backup passed on", []string{"nightly-backup", "backups/x.db"}, "", 0, "nightly-backup backups/x.db [backups]\n"},
		{"deploy refused with an old backup unit", []string{"deploy"}, "OLD_BACKUP_UNIT=1", 1, ""},
		{"any command refused with an old backup unit", []string{"list-groups"}, "OLD_BACKUP_UNIT=1", 1, ""},
		{"delete passed on", []string{"delete-member", "2", "a"}, "", 0, "help [backups]\ndelete-member 2 a [backups]\n"},
		{"old binary refused", []string{"delete-group", "2", "g"}, "OLD_BINARY=1", 2, "help [backups]\n"},
		{"failing help refused", []string{"unfollow-venue", "2", "mc2"}, "HELP_FAILS=1", 2, "help [backups]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			if err := os.Mkdir(filepath.Join(home, "bin"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "bin", "concerts"), []byte("#!/bin/sh\n"+concerts), 0o700); err != nil { //nolint:gosec // G306: an executable stub
				t.Fatal(err)
			}
			cmd := exec.Command("sh", append([]string{script}, tc.args...)...) //nolint:gosec // G204: the repository's own script
			cmd.Env = []string{"HOME=" + home, "PATH=" + stubs + ":/usr/bin:/bin"}
			if tc.env != "" {
				cmd.Env = append(cmd.Env, tc.env)
			}
			out, err := cmd.CombinedOutput()
			code := 0
			if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
				code = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != tc.code {
				t.Errorf("exit %d, want %d; output:\n%s", code, tc.code, out)
			}
			calls, _ := os.ReadFile(filepath.Join(home, "calls"))
			if got := string(calls); got != tc.calls {
				t.Errorf("bin/concerts calls:\n%s\nwant:\n%s", got, tc.calls)
			}
			if tc.name == "help" && (!strings.Contains(string(out), "groups:\n  list-groups") ||
				strings.Contains(string(out), "serve") || !strings.Contains(string(out), "admin only:")) {
				t.Errorf("admin help:\n%s", out)
			}
			if strings.HasSuffix(tc.name, "refused with an old backup unit") && !strings.Contains(string(out), "does not call nightly-backup: rerun make install") {
				t.Errorf("output:\n%s", out)
			}
		})
	}
}

// TestDeployNotifyLikeSync: wherever a deploy file names a sync unit, it names the notify one
// too (same line, or the same line for notify), so a restore stops both before swapping the
// database and every sudo grant admin uses exists.
func TestDeployNotifyLikeSync(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../deploy/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if !strings.Contains(l, "-sync.") || strings.Contains(l, "-notify.") {
				continue
			}
			if want := strings.ReplaceAll(l, "-sync.", "-notify."); !slices.Contains(lines, want) {
				t.Errorf("%s:%d names a sync unit and no notify one: %s", filepath.Base(f), i+1, l)
			}
		}
	}
}

// TestDeployNightlyBackup: the backup timer records its outcome, admin's own snapshots do not, and
// every admin command refuses an installed unit that does not (TestAdmin); admin's reset-failed lines are granted as written.
func TestDeployNightlyBackup(t *testing.T) {
	t.Parallel()
	read := func(name string) string {
		b, err := os.ReadFile("../../deploy/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	unit, admin, install := read("concerts-backup.service"), read("admin"), read("install.sh")
	if !strings.Contains(unit, "\nExecStart=/bin/sh -c 'exec /home/@NAME@/bin/concerts nightly-backup ") {
		t.Error("the backup unit does not call nightly-backup")
	}
	if n := strings.Count(admin, "bin/concerts backup "); n != 1 || strings.Contains(admin, "bin/concerts nightly-backup") {
		t.Errorf("deploy/admin's own snapshots: %d plain backups, want 1 (pre-deploy) and no nightly-backup", n)
	}
	if !strings.Contains(admin, "systemctl cat $N-backup.service 2>/dev/null | grep -q '/concerts nightly-backup ' ||") {
		t.Error("deploy/admin no longer checks the installed backup unit")
	}
	for _, l := range regexp.MustCompile(`\$SYSTEMCTL reset-failed .*`).FindAllString(admin, -1) {
		grant := strings.ReplaceAll(strings.Replace(l, "$SYSTEMCTL", "$S", 1), "$N", "$NAME")
		if !strings.Contains(install, "\t"+grant+", \\\\\n") {
			t.Errorf("install.sh grants no %q", grant)
		}
	}
}

func TestNightlyBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	sources := func(st *store.Store) string {
		t.Helper()
		srcs, err := st.Sources(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range srcs {
			out = append(out, strings.TrimSpace(s.Key+" "+s.State+" "+s.Kind))
		}
		return strings.Join(out, ", ")
	}

	st := openStore(t)
	if err := backup(ctx, st, filepath.Join(dir, "manual.db")); err != nil {
		t.Fatal(err)
	}
	if got := sources(st); got != "" {
		t.Errorf("after a plain backup: sources %q, want none", got)
	}
	if err := nightlyBackup(ctx, st, filepath.Join(dir, "a.db"), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if got := sources(st); got != "backup ok" {
		t.Errorf("after a nightly backup: sources %q", got)
	}
	for name, file := range map[string]string{
		"missing directory": filepath.Join(dir, "none", "b.db"),
		"existing target":   filepath.Join(dir, "a.db"),
	} {
		st := openStore(t)
		if err := nightlyBackup(ctx, st, file, slog.New(slog.DiscardHandler)); err == nil {
			t.Errorf("%s: no error", name)
		}
		if got := sources(st); got != "backup failing failed" {
			t.Errorf("%s: sources %q", name, got)
		}
	}

	// A good snapshot whose outcome cannot be recorded exits 0, so systemd still runs the pruning.
	db := filepath.Join(t.TempDir(), "c.db")
	st, err := store.Open(ctx, db, func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if _, err := raw.ExecContext(ctx, `CREATE TRIGGER full BEFORE INSERT ON sources BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	if err := nightlyBackup(ctx, st, filepath.Join(dir, "c.db"), slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
		t.Errorf("recording failed: err = %v, want nil", err)
	}
	if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "disk full") {
		t.Errorf("recording failed: logs %q, want an error naming the cause", logs.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "c.db")); err != nil {
		t.Errorf("recording failed: no snapshot: %v", err)
	}
}

// TestSnapshot: a command losing data snapshots only once its checks pass, and changes nothing
// when the snapshot fails.
func TestSnapshot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	g, err := st.CreateGroup(ctx, "g", "s")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, g.ID, "Lea", 0); err != nil {
		t.Fatal(err)
	}
	if err := st.Follow(ctx, g.ID, "mc2"); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 6, 1, 14, 0, 5, 0, time.UTC)
	snapIn := func(dir string, w io.Writer) snapshotFunc {
		return func(ctx context.Context, id int64) error { return snapshot(ctx, st, w, dir, "delete-member", id, at) }
	}
	leaKept := func(what string) {
		t.Helper()
		if _, err := st.MemberNamed(ctx, g.ID, "Lea"); err != nil {
			t.Errorf("%s: Lea = %v, want kept", what, err)
		}
	}
	dir := t.TempDir()
	snap := snapIn(dir, io.Discard)
	id := strconv.FormatInt(g.ID, 10)
	for what, call := range map[string]func() error{
		"wrong name":                  func() error { return deleteMember(ctx, st, io.Discard, snap, id, "Nobody") },
		"unknown group":               func() error { return deleteMember(ctx, st, io.Discard, snap, "999", "Lea") },
		"unknown group, delete-group": func() error { return deleteGroup(ctx, st, io.Discard, snap, "999", "g") },
		"wrong group name":            func() error { return deleteGroup(ctx, st, io.Discard, snap, id, "h") },
		"venue not followed":          func() error { return unfollowVenue(ctx, st, io.Discard, snap, id, "lilyade") },
		"merge into nobody":           func() error { return mergeMembers(ctx, st, io.Discard, snap, id, "Lea", "Nobody") },
		"merge into itself":           func() error { return mergeMembers(ctx, st, io.Discard, snap, id, "Lea", "lea") },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: no error", what)
		}
		if files, _ := os.ReadDir(dir); len(files) != 0 {
			t.Fatalf("%s: snapshot written", what)
		}
	}

	if err := deleteMember(ctx, st, io.Discard, snapIn(filepath.Join(dir, "none"), io.Discard), id, "Lea"); err == nil {
		t.Error("missing directory: no error")
	}
	leaKept("missing directory")
	file := filepath.Join(dir, "concerts-pre-delete-member-1-2026-06-01T140005.db")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := deleteMember(ctx, st, io.Discard, snap, id, "Lea"); err == nil {
		t.Error("existing file: no error")
	}
	leaKept("existing file")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := deleteMember(ctx, st, &out, snapIn(dir, &out), id, "Lea"); err != nil {
		t.Fatal(err)
	}
	if want := "backup: " + file + "\nmember \"Lea\" of group 1 deleted\n"; out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
	snapped, err := store.Open(ctx, file, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = snapped.Close() }()
	if _, err := snapped.MemberNamed(ctx, g.ID, "Lea"); err != nil {
		t.Errorf("Lea in the snapshot: %v, want there", err)
	}
}

func TestListAccounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	var out bytes.Buffer
	if err := listAccounts(ctx, st, &out); err != nil || out.String() != "ID  DEVICES  SEEN  MEMBERS\n" {
		t.Errorf("no account: %v, output %q", err, out.String())
	}
	g, err := st.CreateGroup(ctx, "Les copains", "s")
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateGroup(ctx, "Boulot", "s2")
	if err != nil {
		t.Fatal(err)
	}
	lea, token, err := st.CreateMemberSignIn(ctx, g.ID, "Léa", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.CreateMemberSignIn(ctx, other.ID, "Max", ""); err != nil { // a device never refreshed
		t.Fatal(err)
	}
	device, err := st.DeviceAccount(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetDeviceSeen(ctx, device.ID, "2026-05-30"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, other.ID, "Léa B.", lea.AccountID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, g.ID, "Zoé", store.NewAccount); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseMember(ctx, g.ID, "Zoé"); err != nil { // her account now holds no member
		t.Fatal(err)
	}
	out.Reset()
	if err := listAccounts(ctx, st, &out); err != nil {
		t.Fatal(err)
	}
	want := "ID  DEVICES  SEEN        MEMBERS\n" +
		"1   1        2026-05-30  \"Léa\" in group 1 \"Les copains\", \"Léa B.\" in group 2 \"Boulot\"\n" +
		"2   1        -           \"Max\" in group 2 \"Boulot\"\n" +
		"3   0        -           -\n"
	if out.String() != want {
		t.Errorf("list-accounts:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestFindMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	for _, g := range []struct {
		name    string
		members []string
	}{{"Les copains", []string{"Élodie", "Zoé"}}, {"Boulot", []string{"élodie B.", "50%"}}} {
		grp, err := st.CreateGroup(ctx, g.name, g.name)
		if err != nil {
			t.Fatal(err)
		}
		for i, name := range g.members {
			account := int64(0)
			if i == 0 {
				account = store.NewAccount
			}
			if _, err := st.CreateMember(ctx, grp.ID, name, account); err != nil {
				t.Fatal(err)
			}
		}
	}
	const header = "GROUP  GROUP NAME     NAME         ACCOUNT\n"
	both := header + "1      \"Les copains\"  \"Élodie\"     compte\n" + "2      \"Boulot\"       \"élodie B.\"  compte\n"
	for text, want := range map[string]string{
		"ÉLO": both,
		"elo": both,
		"%":   "GROUP  GROUP NAME  NAME   ACCOUNT\n2      \"Boulot\"    \"50%\"  libre\n",
		"xyz": "GROUP  GROUP NAME  NAME  ACCOUNT\n",
	} {
		var out bytes.Buffer
		if err := findMember(ctx, st, &out, text); err != nil || out.String() != want {
			t.Errorf("find-member %q: %v, output:\n%s\nwant:\n%s", text, err, out.String(), want)
		}
	}
	for _, text := range []string{"", " "} {
		if err := findMember(ctx, st, io.Discard, text); err == nil {
			t.Errorf("find-member %q accepted", text)
		}
	}
}

func TestNewGroupCleansName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openStore(t)
	for _, name := range []string{"  ", "a\u200bb"} {
		if _, err := newGroup(ctx, st, io.Discard, "http://x", name); err == nil {
			t.Errorf("newGroup(%q) accepted", name)
		}
	}
	g, err := newGroup(ctx, st, io.Discard, "http://x", " Les\tcopains  du concert ")
	if err != nil || g.Name != "Les copains du concert" {
		t.Errorf("newGroup = %q, %v; want the cleaned name", g.Name, err)
	}
}

// TestRunChecksBaseURL: a command printing a link refuses a base URL serve would refuse,
// before rotate-secret kills the old link. Not parallel: t.Setenv.
func TestRunChecksBaseURL(t *testing.T) {
	t.Setenv("CONCERTS_DB", filepath.Join(t.TempDir(), "c.db"))
	for _, u := range []string{"", "x", "ftp://h", "https://h/?x"} {
		t.Setenv("CONCERTS_BASE_URL", u)
		for _, cmd := range []string{"rotate-secret 1", "notify"} {
			if err := run(strings.Fields(cmd), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "CONCERTS_BASE_URL") {
				t.Errorf("%s, base URL %q: err = %v, want one naming CONCERTS_BASE_URL", cmd, u, err)
			}
		}
	}
}

// TestDemo: make demo and verify-ui depend on it; it must keep up with the store.
func TestDemo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clock := &demoClock{base: func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "c.db"), clock.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := demo(ctx, st, "http://x", clock); err != nil {
		t.Fatal(err)
	}
	gs, err := st.Groups(ctx)
	if err != nil || len(gs) != 3 || gs[1].Name != "Les collègues" || gs[2].Name != "La chorale" {
		t.Fatalf("groups = %+v, %v; want the demo group, then Léa's colleagues, then Sam's choir", gs, err)
	}
	// Notification kinds of every scope: the account's, a group's own, « Rien ».
	for _, tc := range []struct {
		group int
		name  string
		want  string
	}{{0, "Marc", "[added reminders tickets] false"}, {0, "Sam", "[reminders tickets] true"}, {2, "Sam", "[] true"}} {
		m, err := st.MemberNamed(ctx, gs[tc.group].ID, tc.name)
		if got := fmt.Sprint(m.PushKinds, " ", m.Override); err != nil || got != tc.want {
			t.Errorf("%s in %s: kinds %s, %v; want %s", tc.name, gs[tc.group].Name, got, err, tc.want)
		}
	}
	// demo also runs on the live database (deploy/admin): it must never reach members' phones.
	if subs, err := st.Subscriptions(ctx); err != nil || len(subs) != 0 {
		t.Errorf("push subscriptions = %+v, %v; want none", subs, err)
	}
	ms, err := st.Members(ctx, gs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	var free []string
	for _, m := range ms {
		if m.AccountID == 0 {
			free = append(free, m.Name)
		}
	}
	if !slices.Equal(free, []string{"Léa"}) {
		t.Errorf("free names = %v, want Léa alone: verify-ui signs in as her, the others hold accounts", free)
	}
	cs, err := st.Concerts(ctx, gs[0].ID)
	if err != nil || len(cs) != 49 {
		t.Errorf("concerts = %d, %v; want 49", len(cs), err)
	}
	// « Nouveau » needs an import a day or more after its venue's first sync.
	var first, last time.Time
	for _, c := range cs {
		if c.Source == "belle-electrique" {
			if first.IsZero() || c.CreatedAt.Before(first) {
				first = c.CreatedAt
			}
			if c.CreatedAt.After(last) {
				last = c.CreatedAt
			}
		}
	}
	if last.Sub(first) < 24*time.Hour {
		t.Errorf("belle-electrique imports created from %v to %v: none « Nouveau »", first, last)
	}
}

func TestServeSocketChild(t *testing.T) {
	if os.Getenv("SERVE_SOCKET_CHILD") == "" {
		t.Skip("run by TestServeSocketActivation")
	}
	if err := run([]string{"serve"}, slog.New(slog.NewTextHandler(os.Stderr, nil))); err != nil {
		t.Fatal(err)
	}
}
