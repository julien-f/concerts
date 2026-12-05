// Command concerts runs the concerts web app.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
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

const usage = `usage:
  concerts serve
  concerts new-group "<name>"                    print the new group's link
  concerts list-groups
  concerts list-members <group-id>               names, join and last-visit dates, answers, concerts added, push devices and kinds
  concerts rotate-secret <group-id>              replace the link (the old one stops working) and print it
  concerts delete-member <group-id> <name>
  concerts rename-member <group-id> <name> <new-name>   keeps their answers and concerts
  concerts backup <file>                         write a consistent snapshot of the database; <file> must not exist
  concerts list-venues                           venues groups can follow, with the ids of the groups following each
  concerts follow-venue <group-id> <venue-key>   import the venue's upcoming concerts into the group, from the next sync
  concerts unfollow-venue <group-id> <venue-key> stop; deletes its imported concerts nobody answered or edited
                                                 (a genre added alone is no edit)
  concerts sync                                  import the followed venues' concerts (run daily by a timer)
  concerts notify                                send members' push notifications (run every 15 min by a timer)
  concerts demo                                  add a demo group (development)
  concerts serve-demo                            serve, its ticketing pages answered by the demo's, dated from
                                                 today: needs a database « concerts demo » filled today (development)

environment:
  CONCERTS_ADDR      listen address (default 127.0.0.1:8080); serve uses the socket
                     systemd passes instead, when started by a .socket unit
  CONCERTS_DB        SQLite database path (default concerts.db)
  CONCERTS_BASE_URL  public base URL, e.g. https://concerts.example.com
                     (required by serve, serve-demo, new-group, rotate-secret, notify and demo)
`

// contactURL is set by make build from CONTACT_URL (local.mk); empty in go run and tests.
var contactURL string

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(os.Args[1:], log); err != nil {
		log.Error("fatal", "err", err)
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dbPath := env("CONCERTS_DB", "concerts.db")
	baseURL := os.Getenv("CONCERTS_BASE_URL")

	var cmd func(*store.Store) error
	needsURL := false
	now := time.Now // the store's clock
	switch {
	case len(args) == 1 && args[0] == "serve":
		needsURL = true
		cmd = func(st *store.Store) error {
			return serve(ctx, log, st, env("CONCERTS_ADDR", "127.0.0.1:8080"), baseURL, false)
		}
	case len(args) == 1 && args[0] == "serve-demo":
		needsURL = true
		cmd = func(st *store.Store) error {
			return serve(ctx, log, st, env("CONCERTS_ADDR", "127.0.0.1:8080"), baseURL, true)
		}
	case len(args) == 2 && args[0] == "new-group":
		needsURL = true
		cmd = func(st *store.Store) error { _, err := newGroup(ctx, st, baseURL, args[1]); return err }
	case len(args) == 1 && args[0] == "list-groups":
		cmd = func(st *store.Store) error { return listGroups(ctx, st) }
	case len(args) == 2 && args[0] == "list-members":
		cmd = func(st *store.Store) error { return listMembers(ctx, st, os.Stdout, args[1]) }
	case len(args) == 2 && args[0] == "rotate-secret":
		needsURL = true
		cmd = func(st *store.Store) error { return rotateSecret(ctx, st, baseURL, args[1]) }
	case len(args) == 3 && args[0] == "delete-member":
		cmd = func(st *store.Store) error { return deleteMember(ctx, st, args[1], args[2]) }
	case len(args) == 4 && args[0] == "rename-member":
		cmd = func(st *store.Store) error { return renameMember(ctx, st, args[1], args[2], args[3]) }
	case len(args) == 2 && args[0] == "backup":
		cmd = func(st *store.Store) error {
			if err := st.Backup(ctx, args[1]); err != nil {
				return fmt.Errorf("backup %s: %w", args[1], err)
			}
			return nil
		}
	case len(args) == 1 && args[0] == "list-venues":
		cmd = func(st *store.Store) error { return listVenues(ctx, st, os.Stdout) }
	case len(args) == 3 && args[0] == "follow-venue":
		cmd = func(st *store.Store) error { return followVenue(ctx, st, args[1], args[2]) }
	case len(args) == 3 && args[0] == "unfollow-venue":
		cmd = func(st *store.Store) error { return unfollowVenue(ctx, st, args[1], args[2]) }
	case len(args) == 1 && args[0] == "sync":
		cmd = func(st *store.Store) error {
			return agenda.Sync(ctx, st, agenda.NewClient(), agenda.Venues, time.Now, agenda.Sleep, log)
		}
	case len(args) == 1 && args[0] == "notify":
		needsURL = true
		cmd = func(st *store.Store) error { return notify(ctx, st, baseURL, log) }
	case len(args) == 1 && args[0] == "demo":
		needsURL = true
		clock := &demoClock{base: time.Now}
		now = clock.now
		cmd = func(st *store.Store) error { return demo(ctx, st, baseURL, clock) }
	default:
		fmt.Fprint(os.Stderr, usage)
		return errors.New("invalid arguments")
	}
	if needsURL {
		if _, err := web.ParseBaseURL(baseURL); err != nil {
			return fmt.Errorf("CONCERTS_BASE_URL: %w", err)
		}
	}

	st, err := store.Open(ctx, dbPath, now)
	if err != nil {
		return err
	}
	// Runs after serve's Shutdown, so in-flight requests finish before the DB closes.
	return errors.Join(cmd(st), st.Close())
}

// newGroup creates a group and prints its link.
func newGroup(ctx context.Context, st *store.Store, baseURL, name string) (store.Group, error) {
	clean, ok := web.CleanGroupName(name)
	if !ok {
		return store.Group{}, fmt.Errorf("group name %q: empty, too long or with invisible characters", name)
	}
	secret := web.NewSecret()
	g, err := st.CreateGroup(ctx, clean, secret)
	if err == nil {
		fmt.Println(web.GroupURL(baseURL, secret))
	}
	return g, err
}

func listGroups(ctx context.Context, st *store.Store) error {
	gs, err := st.Groups(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	// tabwriter buffers: write errors surface at Flush.
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tMEMBERS\tCREATED")
	for _, g := range gs {
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%d\t%s\n", g.ID, g.Name, g.Members, g.CreatedAt)
	}
	return tw.Flush()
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
	_, _ = fmt.Fprintln(tw, "NAME\tJOINED\tSEEN\tANSWERS\tADDED\tDEVICES\tKINDS")
	for _, m := range ms {
		joined := m.CreatedAt
		if t, err := time.Parse(time.RFC3339, m.CreatedAt); err == nil {
			joined = validate.Today(t)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\t%s\n",
			m.Name, joined, cmp.Or(m.SeenOn, "-"), m.Answers, m.Added, m.Devices, m.PushKinds)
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

func rotateSecret(ctx context.Context, st *store.Store, baseURL, groupID string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	secret := web.NewSecret()
	if err := st.RotateSecret(ctx, id, secret); err != nil {
		return fmt.Errorf("group %d: %w", id, err)
	}
	fmt.Println(web.GroupURL(baseURL, secret))
	fmt.Fprintln(os.Stderr, "The old link no longer works; members pick their name again from the list.")
	return nil
}

func deleteMember(ctx context.Context, st *store.Store, groupID, name string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	if err := st.DeleteMember(ctx, id, name); err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	return nil
}

func renameMember(ctx context.Context, st *store.Store, groupID, name, newName string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	clean, ok := web.CleanName(newName)
	if !ok {
		return fmt.Errorf("new name %q: the picker would refuse it (length, first character, invisible characters)", newName)
	}
	if err := st.RenameMember(ctx, id, name, clean); err != nil {
		return fmt.Errorf("member %q of group %d: %w", name, id, err)
	}
	return nil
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

func followVenue(ctx context.Context, st *store.Store, groupID, key string) error {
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
	return nil
}

// unfollowVenue takes any key: a venue no longer compiled in can still be followed.
func unfollowVenue(ctx context.Context, st *store.Store, groupID, key string) error {
	id, err := parseGroupID(groupID)
	if err != nil {
		return err
	}
	n, err := st.Unfollow(ctx, id, key)
	if err != nil {
		return fmt.Errorf("group %d, venue %q: %w", id, key, err)
	}
	fmt.Fprintf(os.Stderr, "Deleted %d imported concerts nobody answered or edited beyond their genre.\n", n)
	return nil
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

// serve serves the app; demo answers ticketing pages offline and serves /catalogue.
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
