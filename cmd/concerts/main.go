// Command concerts runs the concerts web app.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"concerts/internal/agenda"
	"concerts/internal/push"
	"concerts/internal/store"
	"concerts/internal/validate"
	"concerts/internal/web"
)

// cli is what a command runs with.
type cli struct {
	st      *store.Store
	log     *slog.Logger
	baseURL string
	out     io.Writer
	// snapshot is called by a command losing data once its checks pass, before it changes anything.
	snapshot snapshotFunc
}

// snapshotFunc copies the database before a command changes the group's data; a no-op unless configured.
type snapshotFunc func(ctx context.Context, groupID int64) error

type runFunc func(ctx context.Context, c cli, a []string) error

// command is one subcommand: dispatch and usage both come from commands.
type command struct {
	name    string
	args    string // as shown in the usage; one word per argument
	help    string // lines after the first are indented under it
	section string
	// needsURL: CONCERTS_BASE_URL is checked before the store opens.
	needsURL bool
	// snapshot: it loses data, so it calls cli.snapshot (CONCERTS_SNAPSHOT_DIR).
	snapshot bool
	run      runFunc
	// setup, when set, replaces run: it returns the store's clock and the command to run with it.
	setup func() (func() time.Time, runFunc)
}

// devSection is the last section; deploy/admin cuts its usage there and refuses those commands.
const devSection = "server and development"

var commands = []command{
	{name: "list-groups", help: "ids, names, member and concert counts", section: "groups",
		run: func(ctx context.Context, c cli, _ []string) error { return listGroups(ctx, c.st, c.out) }},
	{name: "new-group", args: `"<name>"`, help: "print the new group's link", section: "groups", needsURL: true,
		run: func(ctx context.Context, c cli, a []string) error {
			_, err := newGroup(ctx, c.st, c.out, c.baseURL, a[0])
			return err
		}},
	{name: "rename-group", args: `<group-id> "<new-name>"`, help: "names need not be unique", section: "groups",
		run: func(ctx context.Context, c cli, a []string) error { return renameGroup(ctx, c.st, c.out, a[0], a[1]) }},
	{name: "rotate-secret", args: "<group-id>", help: "replace the link (the old one stops working) and print it",
		section: "groups", needsURL: true,
		run: func(ctx context.Context, c cli, a []string) error {
			return rotateSecret(ctx, c.st, c.out, os.Stderr, c.baseURL, a[0])
		}},
	{name: "delete-group", args: `<group-id> "<name>"`, section: "groups", snapshot: true,
		help: "delete the group and everything it holds; <name> as list-groups shows it",
		run: func(ctx context.Context, c cli, a []string) error {
			return deleteGroup(ctx, c.st, c.out, c.snapshot, a[0], a[1])
		}},

	{name: "list-members", args: "<group-id>", section: "members",
		help: "names, « compte » (claimed) or « libre », join and last-visit dates, answers,\n" +
			"concerts added, push devices and kinds",
		run: func(ctx context.Context, c cli, a []string) error { return listMembers(ctx, c.st, c.out, a[0]) }},
	{name: "rename-member", args: `<group-id> "<name>" "<new-name>"`, help: "keeps their answers and concerts",
		section: "members",
		run: func(ctx context.Context, c cli, a []string) error {
			return renameMember(ctx, c.st, c.out, a[0], a[1], a[2])
		}},
	{name: "merge-members", args: `<group-id> "<name>" "<into-name>"`, section: "members", snapshot: true,
		help: "move <name>'s answers, concerts and devices to <into-name>, then delete <name>;\n" +
			"refused while both answered a concert differently",
		run: func(ctx context.Context, c cli, a []string) error {
			return mergeMembers(ctx, c.st, c.out, c.snapshot, a[0], a[1], a[2])
		}},
	{name: "delete-member", args: `<group-id> "<name>"`, help: "their answers go too", section: "members", snapshot: true,
		run: func(ctx context.Context, c cli, a []string) error {
			return deleteMember(ctx, c.st, c.out, c.snapshot, a[0], a[1])
		}},
	{name: "find-member", args: `"<text>"`, section: "members",
		help: "members of every group whose name holds <text>, case and accents ignored,\n" +
			"quoted as the other commands take them",
		run: func(ctx context.Context, c cli, a []string) error { return findMember(ctx, c.st, c.out, a[0]) }},

	{name: "device-code", args: `<group-id> "<name>"`, section: "accounts",
		help: "print a code valid 1 h that signs a browser in to <name>'s account, and the members\n" +
			"that account holds; claims <name> for a new account if free",
		run: func(ctx context.Context, c cli, a []string) error { return deviceCode(ctx, c.st, c.out, a[0], a[1]) }},
	{name: "sign-out", args: `<group-id> "<name>"`, section: "accounts",
		help: "sign every device of <name>'s account out (a lost phone) and renew its calendar feeds",
		run:  func(ctx context.Context, c cli, a []string) error { return signOut(ctx, c.st, c.out, a[0], a[1]) }},
	{name: "release", args: `<group-id> "<name>"`, section: "accounts",
		help: "free <name>, taken by the wrong person, for its owner to claim; deletes its push\n" +
			"devices and renews its calendar feed",
		run: func(ctx context.Context, c cli, a []string) error { return release(ctx, c.st, c.out, a[0], a[1]) }},
	{name: "list-accounts", section: "accounts",
		help: "each account's signed-in devices, last visit and members (« - »: none, e.g. after release)",
		run:  func(ctx context.Context, c cli, _ []string) error { return listAccounts(ctx, c.st, c.out) }},

	{name: "list-venues", help: "venues groups can follow, with the ids of the groups following each", section: "venues",
		run: func(ctx context.Context, c cli, _ []string) error { return listVenues(ctx, c.st, c.out) }},
	{name: "follow-venue", args: "<group-id> <venue-key>", section: "venues",
		help: "import the venue's upcoming concerts into the group, from the next sync",
		run:  func(ctx context.Context, c cli, a []string) error { return followVenue(ctx, c.st, c.out, a[0], a[1]) }},
	{name: "unfollow-venue", args: "<group-id> <venue-key>", section: "venues", snapshot: true,
		help: "stop; deletes its imported concerts nobody answered or edited\n(a genre added alone is no edit)",
		run: func(ctx context.Context, c cli, a []string) error {
			return unfollowVenue(ctx, c.st, c.out, c.snapshot, a[0], a[1])
		}},

	{name: "sources", section: "alerts",
		help: "the operator (or « aucun ») and each source's state: ok or failing, why, since when,\n" +
			"runs failed in a row, last good read, what the operator was last told",
		run: func(ctx context.Context, c cli, _ []string) error { return listSources(ctx, c.st, c.out) }},
	{name: "set-operator", args: `<group-id> "<name>"`, section: "alerts",
		help: "send source alerts to the push devices of <name>'s account (claimed: see device-code)",
		run:  func(ctx context.Context, c cli, a []string) error { return setOperator(ctx, c.st, c.out, a[0], a[1]) }},
	{name: "unset-operator", help: "send source alerts to nobody: they wait until set-operator", section: "alerts",
		run: func(ctx context.Context, c cli, _ []string) error { return unsetOperator(ctx, c.st, c.out) }},

	{name: "sync", help: "import the followed venues' concerts (a timer runs it daily)", section: "timers",
		run: func(ctx context.Context, c cli, _ []string) error {
			return agenda.Sync(ctx, c.st, agenda.NewClient(), agenda.Venues, time.Now, agenda.Sleep, c.log)
		}},
	{name: "notify", help: "send members' push notifications and source alerts (a timer runs it every 15 min)", section: "timers",
		needsURL: true,
		run:      func(ctx context.Context, c cli, _ []string) error { return notify(ctx, c.st, c.baseURL, c.log) }},

	{name: "backup", args: "<file>", help: "write a consistent snapshot of the database; <file> must not exist",
		section: "database",
		run: func(ctx context.Context, c cli, a []string) error {
			return backup(ctx, c.st, a[0])
		}},
	{name: "nightly-backup", args: "<file>", section: "database",
		help: "backup, recording its outcome for the operator's alerts (the backup timer runs it):\n" +
			"a failure alerts at once, none good for 36 h too",
		run: func(ctx context.Context, c cli, a []string) error { return nightlyBackup(ctx, c.st, a[0], c.log) }},

	{name: "serve", help: "serve the app (run by systemd)", section: devSection, needsURL: true,
		run: func(ctx context.Context, c cli, _ []string) error {
			return serve(ctx, c.log, c.st, env("CONCERTS_ADDR", "127.0.0.1:8080"), c.baseURL, false)
		}},
	{name: "serve-demo", section: devSection, needsURL: true,
		help: "serve, its ticketing pages answered by the demo's, dated from today:\n" +
			"needs a database « concerts demo » filled today",
		run: func(ctx context.Context, c cli, _ []string) error {
			return serve(ctx, c.log, c.st, env("CONCERTS_ADDR", "127.0.0.1:8080"), c.baseURL, true)
		}},
	{name: "demo", help: "add a demo group", section: devSection, needsURL: true,
		setup: func() (func() time.Time, runFunc) {
			clock := &demoClock{base: time.Now}
			return clock.now, func(ctx context.Context, c cli, _ []string) error { return demo(ctx, c.st, c.baseURL, clock) }
		}},
}

// writeCommand writes c's line and its help's further lines, the help in a column at width.
func writeCommand(b *strings.Builder, width int, c command) {
	lines := strings.Split(c.help, "\n")
	fmt.Fprintf(b, "  %-*s  %s\n", width, c.name+" "+c.args, lines[0])
	for _, l := range lines[1:] {
		fmt.Fprintf(b, "  %*s  %s\n", width, "", l)
	}
}

// usage lists the commands by section, in the table's order, then the environment.
func usage() string {
	width := 0
	for _, c := range commands {
		width = max(width, len(strings.TrimSpace(c.name+" "+c.args)))
	}
	var b strings.Builder
	b.WriteString("usage: concerts <command>\n")
	var needURL, snapshotted []string
	section := ""
	for _, c := range commands {
		if c.section != section {
			section = c.section
			fmt.Fprintf(&b, "\n%s:\n", section)
		}
		writeCommand(&b, width, c)
		if c.needsURL {
			needURL = append(needURL, c.name)
		}
		if c.snapshot {
			snapshotted = append(snapshotted, c.name)
		}
	}
	fmt.Fprintf(&b, `
environment:
  CONCERTS_ADDR      listen address (default 127.0.0.1:8080); serve uses the socket
                     systemd passes instead, when started by a .socket unit
  CONCERTS_DB        SQLite database path (default concerts.db)
  CONCERTS_BASE_URL  public base URL, e.g. https://concerts.example.com
                     (required by %s)
  CONCERTS_SNAPSHOT_DIR
                     when set (bin/admin sets it), %s
                     first write concerts-pre-<command>-<group-id>-<time>.db there,
                     once their checks pass
`, strings.Join(needURL, ", "), strings.Join(snapshotted, ", "))
	return strings.TrimRight(b.String(), " \n") + "\n"
}

// commandUsage is c's usage line and help: what a call with the wrong arguments prints.
func commandUsage(c command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "usage: concerts %s\n", strings.TrimSpace(c.name+" "+c.args))
	for _, l := range strings.Split(c.help, "\n") {
		fmt.Fprintf(&b, "  %s\n", l)
	}
	return b.String()
}

// usageError is a call naming no command, or with the wrong arguments: main prints usage, exits 2.
type usageError struct{ usage string }

func (e *usageError) Error() string { return "invalid arguments" }

// contactURL is set by make build from CONTACT_URL (local.mk); empty in go run and tests.
var contactURL string

func main() {
	err := run(os.Args[1:], slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if u := (*usageError)(nil); errors.As(err, &u) {
		fmt.Fprint(os.Stderr, u.usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "concerts: %v\n", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func run(args []string, log *slog.Logger) error {
	if len(args) == 1 && slices.Contains([]string{"help", "-h", "--help"}, args[0]) {
		fmt.Print(usage())
		return nil // before the store opens: help creates or migrates no database
	}
	var cmd *command
	for i := range commands {
		if len(args) > 0 && commands[i].name == args[0] {
			cmd = &commands[i]
		}
	}
	if cmd == nil {
		return &usageError{usage()}
	}
	if len(args)-1 != len(strings.Fields(cmd.args)) {
		return &usageError{commandUsage(*cmd)}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c := cli{log: log, baseURL: os.Getenv("CONCERTS_BASE_URL"), out: os.Stdout,
		snapshot: func(context.Context, int64) error { return nil }}
	if cmd.needsURL {
		if _, err := web.ParseBaseURL(c.baseURL); err != nil {
			return fmt.Errorf("CONCERTS_BASE_URL: %w", err)
		}
	}
	now, runCmd := time.Now, cmd.run // the store's clock
	if cmd.setup != nil {
		now, runCmd = cmd.setup()
	}
	st, err := store.Open(ctx, env("CONCERTS_DB", "concerts.db"), now)
	if err != nil {
		return err
	}
	c.st = st
	if dir := os.Getenv("CONCERTS_SNAPSHOT_DIR"); cmd.snapshot && dir != "" {
		c.snapshot = func(ctx context.Context, groupID int64) error {
			return snapshot(ctx, st, c.out, dir, cmd.name, groupID, time.Now())
		}
	}
	// Runs after serve's Shutdown, so in-flight requests finish before the DB closes.
	return errors.Join(runCmd(ctx, c, args[1:]), st.Close())
}

// newGroup creates a group and prints its link.
func newGroup(ctx context.Context, st *store.Store, w io.Writer, baseURL, name string) (store.Group, error) {
	clean, ok := web.CleanGroupName(name)
	if !ok {
		return store.Group{}, fmt.Errorf("group name %q: empty, too long or with invisible characters", name)
	}
	secret := web.NewSecret()
	g, err := st.CreateGroup(ctx, clean, secret)
	if err == nil {
		_, _ = fmt.Fprintln(w, web.GroupURL(baseURL, secret))
	}
	return g, err
}

func listGroups(ctx context.Context, st *store.Store, w io.Writer) error {
	gs, err := st.Groups(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	// tabwriter buffers: write errors surface at Flush.
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tMEMBERS\tCONCERTS\tCREATED")
	for _, g := range gs {
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%d\t%d\t%s\n", g.ID, g.Name, g.Members, g.Concerts, g.CreatedAt)
	}
	return tw.Flush()
}

func renameGroup(ctx context.Context, st *store.Store, w io.Writer, groupID, name string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	clean, ok := web.CleanGroupName(name)
	if !ok {
		return fmt.Errorf("group name %q: empty, too long or with invisible characters", name)
	}
	if err := st.RenameGroup(ctx, id, clean); err != nil {
		return fmt.Errorf("group %d: %w", id, err)
	}
	_, err = fmt.Fprintf(w, "group %d renamed %q\n", id, clean)
	return err
}

// deleteGroup takes the name as listed, or as cleaned: groups created before new-group cleaned names keep theirs raw.
func deleteGroup(ctx context.Context, st *store.Store, w io.Writer, snapshot snapshotFunc, groupID, name string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	// Checked before the snapshot; DeleteGroup checks again, against a rename in between.
	gs, err := st.Groups(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(gs, func(g store.GroupSummary) bool { return g.ID == id })
	if i < 0 {
		return fmt.Errorf("group %d: %w", id, store.ErrNotFound)
	}
	matched := name
	if clean, _ := web.CleanGroupName(name); gs[i].Name != name && gs[i].Name == clean {
		matched = clean
	}
	if gs[i].Name != matched {
		return fmt.Errorf("group %d is named %q, not %q: nothing deleted", id, gs[i].Name, name)
	}
	if err := snapshot(ctx, id); err != nil {
		return err
	}
	members, concerts, err := st.DeleteGroup(ctx, id, matched)
	if mismatch := (*store.NameMismatchError)(nil); errors.As(err, &mismatch) {
		return fmt.Errorf("group %d is named %q, not %q: nothing deleted", id, mismatch.Name, name)
	}
	if err != nil {
		return fmt.Errorf("group %d: %w", id, err)
	}
	_, err = fmt.Fprintf(w, "group %d %q deleted: %d members, %d concerts\n", id, matched, members, concerts)
	return err
}

func listMembers(ctx context.Context, st *store.Store, w io.Writer, groupID string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	ms, err := st.MemberSummaries(ctx, id)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tACCOUNT\tJOINED\tSEEN\tANSWERS\tADDED\tDEVICES\tKINDS")
	for _, m := range ms {
		joined := m.CreatedAt
		if t, err := time.Parse(time.RFC3339, m.CreatedAt); err == nil {
			joined = validate.Today(t)
		}
		account := "libre" // as the invitation lists it: anyone holding the link can take it
		if m.Claimed {
			account = "compte"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%d\t%d\t%s\n",
			m.Name, account, joined, cmp.Or(m.SeenOn, "-"), m.Answers, m.Added, m.Devices, m.PushKinds)
	}
	return tw.Flush()
}

func parseGroupID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("group id %q: not a number (see list-groups)", s)
	}
	return id, nil
}

// rotateSecret prints the new link to w and what members must do again to notes.
func rotateSecret(ctx context.Context, st *store.Store, w, notes io.Writer, baseURL, groupID string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	secret := web.NewSecret()
	if err := st.RotateSecret(ctx, id, secret); err != nil {
		return fmt.Errorf("group %d: %w", id, err)
	}
	_, _ = fmt.Fprintln(w, web.GroupURL(baseURL, secret))
	_, _ = fmt.Fprintln(notes, "The old link no longer works; members open the new one, their account still recognized.\n"+
		"Their calendar feeds stopped too: each recreates it (« Mon agenda » on « Quoi de neuf ») and subscribes again.")
	return nil
}

func deleteMember(ctx context.Context, st *store.Store, w io.Writer, snapshot snapshotFunc, groupID, name string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	if _, err := st.MemberNamed(ctx, id, name); err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	if err := snapshot(ctx, id); err != nil {
		return err
	}
	if err := st.DeleteMember(ctx, id, name); err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	_, err = fmt.Fprintf(w, "member %q of group %d deleted\n", name, id)
	return err
}

func renameMember(ctx context.Context, st *store.Store, w io.Writer, groupID, name, newName string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	clean, ok := web.CleanName(newName)
	if !ok {
		return fmt.Errorf("new name %q: the invitation would refuse it (length, first character, invisible characters)", newName)
	}
	if err := st.RenameMember(ctx, id, name, clean); err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	_, err = fmt.Fprintf(w, "member %q of group %d renamed %q\n", name, id, clean)
	return err
}

// mergeMembers snapshots once both names exist; a merge then refused for conflicting answers leaves its snapshot.
func mergeMembers(ctx context.Context, st *store.Store, w io.Writer, snapshot snapshotFunc, groupID, name, into string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	var ids []int64
	for _, n := range []string{name, into} {
		m, err := st.MemberNamed(ctx, id, n)
		if err != nil {
			return fmt.Errorf("member %q of group %d: %w", n, id, err)
		}
		ids = append(ids, m.ID)
	}
	if ids[0] == ids[1] {
		return fmt.Errorf("%q and %q: %w", name, into, store.ErrSameMember)
	}
	if err := snapshot(ctx, id); err != nil {
		return err
	}
	m, err := st.MergeMembers(ctx, id, name, into)
	if conflict := (*store.ConflictError)(nil); errors.As(err, &conflict) {
		// Listed on w: the logger would print the error's line breaks as \n.
		_, _ = fmt.Fprintf(w, "%q and %q answered these concerts differently:\n", name, into)
		for _, c := range conflict.Concerts {
			_, _ = fmt.Fprintf(w, "  %s  %s\n", c.Date, c.Artist)
		}
		_, _ = fmt.Fprintf(w, "have %q clear these answers in the app, then rerun; or keep both names\n", name)
		return errors.New("nothing merged")
	}
	if err != nil {
		return fmt.Errorf("group %d: %w", id, err)
	}
	_, err = fmt.Fprintf(w, "%q merged into %q: %d answers, %d concerts, %d devices moved (notifications: %s);\n"+
		"browsers signed in as %q are now %q, unless %q had an account: then they get the invitation\n",
		name, into, m.Answers, m.Concerts, m.Devices, cmp.Or(m.PushKinds, "off"), name, into, into)
	return err
}

// operatorCodeTTL: the operator's code goes through a message the member may read late (U7).
const operatorCodeTTL = time.Hour

func deviceCode(ctx context.Context, st *store.Store, w io.Writer, groupID, name string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	m, err := st.MemberNamed(ctx, id, name)
	if err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	if m.AccountID == 0 {
		if m.AccountID, err = st.ClaimMember(ctx, id, m.ID, store.NewAccount); err != nil {
			return fmt.Errorf("member %q of group %d: %w", name, id, err)
		}
		_, _ = fmt.Fprintf(w, "%q was free: claimed for a new account\n", m.Name)
	}
	code, expires, err := st.NewDeviceCode(ctx, m.AccountID, operatorCodeTTL)
	if err != nil {
		return err
	}
	if err := printAccount(ctx, st, w, m.AccountID); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "code %s %s, valid until %s (Paris), once, typed on group %d's invitation\n",
		code[:3], code[3:], expires.In(validate.Paris).Format("15:04"), id)
	return err
}

// printAccount lists the members accountID holds, so the operator sees whose account they act on (S5).
func printAccount(ctx context.Context, st *store.Store, w io.Writer, accountID int64) error {
	ms, err := st.AccountMembers(ctx, accountID)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(w, "account holding:")
	for _, m := range ms {
		_, _ = fmt.Fprintf(w, "  %q in group %d %q\n", m.Name, m.Group.ID, m.Group.Name)
	}
	return nil
}

// claimedMember returns the account holding the group's member called name; an error if free.
func claimedMember(ctx context.Context, st *store.Store, groupID, name string) (int64, error) {
	id, err := parseGroupID(groupID)
	if err != nil {
		return 0, err
	}
	m, err := st.MemberNamed(ctx, id, name)
	if err != nil {
		return 0, fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	if m.AccountID == 0 {
		return 0, fmt.Errorf("member %q of group %d: free, no account: nothing to do", name, id)
	}
	return m.AccountID, nil
}

func signOut(ctx context.Context, st *store.Store, w io.Writer, groupID, name string) error {
	accountID, err := claimedMember(ctx, st, groupID, name)
	if err != nil {
		return err
	}
	if err := printAccount(ctx, st, w, accountID); err != nil {
		return err
	}
	if err := st.SignOut(ctx, accountID); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, "every device signed out, live code deleted, calendar feeds renewed;\n"+
		"device-code gives the member a way back in")
	return err
}

func release(ctx context.Context, st *store.Store, w io.Writer, groupID, name string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	if err := st.ReleaseMember(ctx, id, name); err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	_, err = fmt.Fprintf(w, "member %q of group %d is free: its owner claims it from the invitation, or device-code\n", name, id)
	return err
}

func listAccounts(ctx context.Context, st *store.Store, w io.Writer) error {
	as, err := st.Accounts(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tDEVICES\tSEEN\tMEMBERS")
	for _, a := range as {
		ms := make([]string, len(a.Members))
		for i, m := range a.Members {
			ms[i] = fmt.Sprintf("%q in group %d %q", m.Name, m.Group.ID, m.Group.Name)
		}
		_, _ = fmt.Fprintf(tw, "%d\t%d\t%s\t%s\n", a.ID, a.Devices, cmp.Or(a.SeenOn, "-"), cmp.Or(strings.Join(ms, ", "), "-"))
	}
	return tw.Flush()
}

// fold lowers s and drops its accents, for find-member.
func fold(s string) string { return validate.Unaccent.Replace(strings.ToLower(s)) }

// findMember lists each match as the other commands take it: group id, then the name quoted.
func findMember(ctx context.Context, st *store.Store, w io.Writer, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("find-member: empty text: list-members lists a whole group")
	}
	ms, err := st.AllMembers(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "GROUP\tGROUP NAME\tNAME\tACCOUNT")
	for _, m := range ms {
		if !strings.Contains(fold(m.Name), fold(text)) {
			continue
		}
		account := "libre"
		if m.Claimed {
			account = "compte"
		}
		_, _ = fmt.Fprintf(tw, "%d\t%q\t%q\t%s\n", m.Group.ID, m.Group.Name, m.Name, account)
	}
	return tw.Flush()
}

func listVenues(ctx context.Context, st *store.Store, w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KEY\tNAME\tGROUPS")
	for _, v := range agenda.Venues {
		ids, err := st.Followers(ctx, v.Key)
		if err != nil {
			return err
		}
		groups := make([]string, len(ids))
		for i, id := range ids {
			groups[i] = strconv.FormatInt(id, 10)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", v.Key, v.Name, strings.Join(groups, ","))
	}
	return tw.Flush()
}

func followVenue(ctx context.Context, st *store.Store, w io.Writer, groupID, key string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	if agenda.Name(key) == "" {
		return fmt.Errorf("venue %q: unknown (see list-venues)", key)
	}
	if err := st.Follow(ctx, id, key); err != nil {
		return fmt.Errorf("group %d: %w", id, err)
	}
	_, err = fmt.Fprintf(w, "group %d follows %s: imported from the next sync\n", id, key)
	return err
}

// unfollowVenue takes any key: a venue no longer compiled in can still be followed.
func unfollowVenue(ctx context.Context, st *store.Store, w io.Writer, snapshot snapshotFunc, groupID, key string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	followed, err := st.Followed(ctx, id)
	if err != nil {
		return err
	}
	if !slices.Contains(followed, key) {
		return fmt.Errorf("group %d does not follow %q (see list-venues)", id, key)
	}
	if err := snapshot(ctx, id); err != nil {
		return err
	}
	n, err := st.Unfollow(ctx, id, key)
	if err != nil {
		return fmt.Errorf("group %d, venue %q: %w", id, key, err)
	}
	_, err = fmt.Fprintf(w, "group %d no longer follows %s: %d imported concerts deleted (nobody answered or edited them beyond their genre)\n", id, key, n)
	return err
}

func setOperator(ctx context.Context, st *store.Store, w io.Writer, groupID, name string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	account, err := st.SetOperator(ctx, id, name)
	if errors.Is(err, store.ErrNotClaimed) {
		return fmt.Errorf("member %q of group %d: free, no account: device-code claims it", name, id)
	}
	if err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	if err := printAccount(ctx, st, w, account); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, "is the operator: source alerts go to its push devices")
	return err
}

func unsetOperator(ctx context.Context, st *store.Store, w io.Writer) error {
	if err := st.ClearOperator(ctx); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w, "no operator: source alerts wait until set-operator")
	return err
}

func backup(ctx context.Context, st *store.Store, file string) error {
	if err := st.Backup(ctx, file); err != nil {
		return fmt.Errorf("backup %s: %w", file, err)
	}
	return nil
}

// snapshot writes the database to dir before command changes groupID's data: admin restore on it
// undoes the command. The name matches the nightly pruning (concerts-*.db); an existing file fails.
func snapshot(ctx context.Context, st *store.Store, w io.Writer, dir, command string, groupID int64, now time.Time) error {
	file := filepath.Join(dir, fmt.Sprintf("concerts-pre-%s-%d-%s.db", command, groupID, now.Format("2006-01-02T150405")))
	// VACUUM INTO overwrites a file it cannot read as a database (seen with a 1-byte file).
	if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) { //nolint:gosec // G703: the operator's snapshot directory
		return fmt.Errorf("nothing changed: snapshot %s exists, or cannot be checked: %v", file, err)
	}
	if err := backup(ctx, st, file); err != nil {
		return fmt.Errorf("nothing changed: %w", err)
	}
	_, err := fmt.Fprintf(w, "backup: %s\n", file)
	return err
}

// nightlyBackup is backup recording its outcome as store.BackupSource. Only the nightly snapshot
// records: a manual or pre-deploy one must not hide a failing nightly run. What cannot be
// recorded turns stale in the end. Only a failed snapshot exits non-zero: systemd skips the
// unit's pruning after a failure, and a recording failure (full disk) is when it matters most.
func nightlyBackup(ctx context.Context, st *store.Store, file string, log *slog.Logger) error {
	err := backup(ctx, st, file)
	kind := ""
	if err != nil {
		kind = store.SourceFailed
	}
	if rerr := st.SourceResult(ctx, store.BackupSource, kind); rerr != nil {
		rerr = fmt.Errorf("record the backup's outcome: %w", rerr)
		if err != nil {
			return errors.Join(err, rerr)
		}
		log.ErrorContext(ctx, "nightly backup taken, outcome not recorded: stale alerts after 36 h", "err", rerr)
	}
	return err
}

func listSources(ctx context.Context, st *store.Store, w io.Writer) error {
	account, err := st.Operator(ctx)
	switch {
	case errors.Is(err, store.ErrNotFound):
		_, _ = fmt.Fprintln(w, "operator: aucun")
	case err != nil:
		return err
	default:
		ms, err := st.AccountMembers(ctx, account)
		if err != nil {
			return err
		}
		names := make([]string, len(ms))
		for i, m := range ms {
			names[i] = fmt.Sprintf("%q in group %d", m.Name, m.Group.ID)
		}
		_, _ = fmt.Fprintf(w, "operator: account %d %s\n", account, cmp.Or(strings.Join(names, ", "), "holding no member: alerts go nowhere"))
	}
	srcs, err := st.Sources(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KEY\tSTATE\tKIND\tSINCE\tFAILURES\tLAST OK\tTOLD")
	for _, s := range srcs {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
			s.Key, s.State, cmp.Or(s.Kind, "-"), cmp.Or(s.Since, "-"), s.Failures, cmp.Or(s.LastOK, "-"), s.Told)
	}
	return tw.Flush()
}

func notify(ctx context.Context, st *store.Store, baseURL string, log *slog.Logger) error {
	key, err := push.LoadKey(ctx, st)
	if err != nil {
		return err
	}
	s := &push.Sender{Client: push.NewClient(), Key: key, Subject: baseURL, Now: time.Now}
	return push.Notify(ctx, st, s, time.Now(), log)
}

// listen returns the socket systemd passes (fd 3, see sd_listen_fds(3)), else a TCP listener on addr.
func listen(addr string) (net.Listener, error) {
	// PID 1 is the process systemd started: systemd 257 with PrivatePIDs=yes sets LISTEN_PID to a host PID.
	// Remove once the server runs systemd 259+ (https://github.com/systemd/systemd/pull/39575).
	pid := os.Getenv("LISTEN_PID")
	if pid == "" || pid != strconv.Itoa(os.Getpid()) && os.Getpid() != 1 {
		return net.Listen("tcp", addr)
	}
	// An error rather than TCP: a service looking healthy but unreachable through the proxy hides the bug.
	if n := os.Getenv("LISTEN_FDS"); n != "1" {
		return nil, fmt.Errorf("LISTEN_FDS=%q: want exactly one socket", n)
	}
	f := os.NewFile(3, "systemd socket")
	defer func() { _ = f.Close() }() // FileListener holds its own close-on-exec copy
	return net.FileListener(f)
}

// serve serves the app; demo answers ticketing pages offline and serves /catalog.
func serve(ctx context.Context, log *slog.Logger, st *store.Store, addr, baseURL string, demo bool) error {
	cfg := web.Config{BaseURL: baseURL, ContactURL: contactURL, Now: time.Now, VenueName: agenda.Name, Catalogue: demo}
	if demo {
		cfg.Fetch = demoFetch(time.Now())
	}
	h, err := web.New(st, log, cfg)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	ln, err := listen(addr)
	if err != nil {
		return err
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	// The actual address, so a ":0" listener (scripts/verify-ui.sh) can be found.
	log.Info("listening", "addr", ln.Addr().String())

	select {
	case err = <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
