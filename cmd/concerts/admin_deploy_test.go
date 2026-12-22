package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestAdminDeploy runs deploy/admin's deploy, rollback and restore against fake systemctl, sudo,
// curl and sleep, which log their arguments to $HOME/argv.log, and fake binaries named after their version.
func TestAdminDeploy(t *testing.T) {
	t.Parallel()
	script, err := filepath.Abs("../../deploy/admin")
	if err != nil {
		t.Fatal(err)
	}
	stubs := t.TempDir()
	for name, body := range map[string]string{
		"systemctl": `echo "systemctl $*" >>"$HOME/argv.log"
[ "$1" = show ] && echo 'CONCERTS_BASE_URL=https://x.example CONCERTS_DB=data/c.db'
[ "$1" = cat ] && echo 'ExecStart=/bin/sh -c '\''exec /home/x/bin/concerts nightly-backup "backups/x.db"'\'
exit 0`,
		"sudo": `echo "sudo $*" >>"$HOME/argv.log"; exit ${SUDO_EXIT:-0}`,
		// $HOME/curl.fails: how many calls fail before CURL_EXIT applies.
		"curl": `echo "curl $*" >>"$HOME/argv.log"
n=$(cat "$HOME/curl.fails" 2>/dev/null || echo 0)
if [ "$n" -gt 0 ]; then echo $((n - 1)) >"$HOME/curl.fails"; exit 1; fi
exit ${CURL_EXIT:-0}`,
		"sleep": `echo "sleep $*" >>"$HOME/argv.log"`,
	} {
		writeFile(t, filepath.Join(stubs, name), "#!/bin/sh\n"+body+"\n", 0o700)
	}

	type home string
	path := func(h home, p string) string { return filepath.Join(string(h), p) }
	// bin writes bin/<file>, a binary that logs "<version> <args>"; its backup copies the live database.
	bin := func(h home, version, file string) {
		writeFile(t, path(h, "bin/"+file), "#!/bin/sh\necho \""+version+" $*\" >>\"$HOME/argv.log\"\n"+
			`if [ "$1" = backup ]; then cat data/c.db >"$2"; fi`+"\n", 0o700)
	}
	version := func(h home, file string) string {
		b, err := os.ReadFile(path(h, "bin/"+file)) //nolint:gosec // G304: the test's home
		if err != nil {
			return ""
		}
		v, _, _ := strings.Cut(strings.TrimPrefix(string(b), "#!/bin/sh\necho \""), " ")
		return v
	}
	fresh := func() home {
		h := home(t.TempDir())
		for _, d := range []string{"bin", "data", "backups"} {
			if err := os.Mkdir(path(h, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return h
	}
	// deployed: v1 running, v2 uploaded, a live database.
	deployed := func() home {
		h := fresh()
		bin(h, "v1", "concerts")
		bin(h, "v2", "concerts.new")
		writeFile(t, path(h, "data/c.db"), "live", 0o600)
		return h
	}
	adm := func(h home, env []string, args ...string) (string, int) {
		cmd := exec.Command("sh", append([]string{script}, args...)...) //nolint:gosec // G204: the repository's own script
		cmd.Env = append([]string{"HOME=" + string(h), "PATH=" + stubs + ":/usr/bin:/bin"}, env...)
		out, err := cmd.CombinedOutput()
		if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
			return string(out), exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(out), 0
	}
	argv := func(h home) string { b, _ := os.ReadFile(path(h, "argv.log")); return string(b) } //nolint:gosec // G304: the test's home
	exists := func(h home, p string) bool { _, err := os.Stat(path(h, p)); return err == nil }
	const snap, failed = "backups/pre-deploy.db", "backups/pre-deploy.db.deploy-failed"
	curlFails := []string{"CURL_EXIT=1"}

	t.Run("first deploy", func(t *testing.T) {
		h := fresh()
		bin(h, "v1", "concerts.new")
		out, code := adm(h, nil, "deploy")
		if code != 0 || version(h, "concerts") != "v1" || exists(h, "bin/concerts.prev") || exists(h, snap) ||
			strings.Count(argv(h), "systemctl restart") != 1 || !strings.Contains(out, "healthz ok") {
			t.Errorf("exit %d, output:\n%s\nlog:\n%s", code, out, argv(h))
		}
	})
	t.Run("deploy without the new binary", func(t *testing.T) {
		h := fresh()
		out, code := adm(h, nil, "deploy")
		if code == 0 || !strings.Contains(out, "bin/concerts.new missing") || strings.Contains(argv(h), "systemctl restart") {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
	})
	t.Run("deploy", func(t *testing.T) {
		h := deployed()
		out, code := adm(h, nil, "deploy")
		if code != 0 || version(h, "concerts") != "v2" || version(h, "concerts.prev") != "v1" ||
			readFile(t, path(h, snap)) != "live" || exists(h, failed) {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
		if log := argv(h); !strings.Contains(log, "v1 backup "+snap+".new\n") || strings.Contains(log, "v2 backup") {
			t.Errorf("the old binary must take the snapshot:\n%s", log)
		}
	})
	t.Run("failed healthz, then a deploy while still failing", func(t *testing.T) {
		h := deployed()
		out, code := adm(h, curlFails, "deploy")
		if code == 0 || !strings.Contains(out, "healthz failed") || !exists(h, failed) || version(h, "concerts") != "v2" {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
		if n := strings.Count(argv(h), "sleep "); n != 20 {
			t.Errorf("%d tries, want 20", n)
		}
		// Keeps the last good pair; healthz passes on its second call.
		writeFile(t, path(h, "data/c.db"), "newer", 0o600)
		bin(h, "v3", "concerts.new")
		writeFile(t, path(h, "curl.fails"), "1", 0o600)
		out, code = adm(h, nil, "deploy")
		if code != 0 || !strings.Contains(out, "last deploy failed") || version(h, "concerts") != "v3" ||
			version(h, "concerts.prev") != "v1" || readFile(t, path(h, snap)) != "live" || exists(h, failed) {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
	})
	t.Run("deploy after a good one snapshots again", func(t *testing.T) {
		h := deployed()
		if out, code := adm(h, nil, "deploy"); code != 0 {
			t.Fatalf("exit %d, output:\n%s", code, out)
		}
		writeFile(t, path(h, "data/c.db"), "newer", 0o600)
		bin(h, "v3", "concerts.new")
		out, code := adm(h, nil, "deploy")
		if code != 0 || version(h, "concerts.prev") != "v2" || readFile(t, path(h, snap)) != "newer" {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
	})

	t.Run("rollback", func(t *testing.T) {
		h := deployed()
		if out, code := adm(h, nil, "deploy"); code != 0 {
			t.Fatalf("exit %d, output:\n%s", code, out)
		}
		writeFile(t, path(h, "data/c.db"), "after", 0o600)
		writeFile(t, path(h, "data/c.db-wal"), "wal", 0o600)
		out, code := adm(h, nil, "rollback")
		if code != 0 || version(h, "concerts") != "v1" || readFile(t, path(h, "data/c.db")) != "live" || exists(h, "data/c.db-wal") {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
		kept, _ := filepath.Glob(path(h, "data/c.db.pre-rollback-*"))
		if len(kept) != 2 || readFile(t, kept[0]) != "after" || readFile(t, kept[1]) != "wal" {
			t.Errorf("kept aside: %v", kept)
		}
		log := argv(h)
		if !strings.Contains(log, "systemctl stop ") || !strings.Contains(log, "systemctl start ") || !strings.Contains(out, "healthz ok") || !strings.Contains(out, "rotate-secret") {
			t.Errorf("rollback must stop, start, check and warn; output:\n%s\nlog:\n%s", out, log)
		}
	})
	for name, prepare := range map[string]func(home){
		"rollback without a previous binary": func(h home) {},
		"rollback without a snapshot": func(h home) {
			if err := os.Link(path(h, "bin/concerts"), path(h, "bin/concerts.prev")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := deployed()
			prepare(h)
			out, code := adm(h, nil, "rollback")
			if code == 0 || !strings.Contains(out, "nothing to roll back to") || strings.Contains(argv(h), "systemctl stop") {
				t.Errorf("exit %d, output:\n%s", code, out)
			}
		})
	}
	t.Run("rollback failing once stopped", func(t *testing.T) {
		h := deployed()
		if out, code := adm(h, nil, "deploy"); code != 0 {
			t.Fatalf("exit %d, output:\n%s", code, out)
		}
		out, code := adm(h, []string{"SUDO_EXIT=1"}, "rollback")
		if code == 0 || !strings.Contains(out, "failed with the service stopped") {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
	})

	t.Run("restore", func(t *testing.T) {
		for _, arg := range []string{"backups/x.db", ""} {
			h := deployed()
			writeFile(t, path(h, "backups/x.db"), "old", 0o600)
			writeFile(t, path(h, "data/c.db-wal"), "wal", 0o600)
			if arg == "" {
				arg = path(h, "backups/x.db")
			}
			out, code := adm(h, nil, "restore", arg)
			kept, _ := filepath.Glob(path(h, "data/c.db.pre-restore-*"))
			if code != 0 || readFile(t, path(h, "data/c.db")) != "old" || exists(h, "data/c.db-wal") ||
				len(kept) != 2 || !strings.Contains(out, "healthz ok") {
				t.Errorf("restore %s: exit %d, kept %v, output:\n%s", arg, code, kept, out)
			}
		}
	})
	for _, tc := range []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"../x.db"}, 2, "pick a snapshot in backups/"},
		{[]string{"backups/../x.db"}, 2, "pick a snapshot in backups/"},
		{[]string{"other/x.db"}, 2, "pick a snapshot in backups/"},
		{[]string{"backups/x.txt"}, 2, "pick a snapshot in backups/"},
		{[]string{"/tmp/backups/x.db"}, 2, "pick a snapshot in backups/"},
		{[]string{"backups/empty.db"}, 1, "missing or empty"},
		{[]string{"backups/none.db"}, 1, "missing or empty"},
		{nil, 2, "usage"},
	} {
		t.Run("restore refused "+strings.Join(tc.args, " "), func(t *testing.T) {
			h := deployed()
			writeFile(t, path(h, "backups/empty.db"), "", 0o600)
			out, code := adm(h, nil, append([]string{"restore"}, tc.args...)...)
			if code != tc.code || !strings.Contains(out, tc.out) || readFile(t, path(h, "data/c.db")) != "live" ||
				strings.Contains(argv(h), "systemctl stop") {
				t.Errorf("exit %d, want %d with %q; output:\n%s", code, tc.code, tc.out, out)
			}
		})
	}
}
