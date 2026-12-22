package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runSh runs a shell script with env added to a minimal environment; returns its output and exit code.
func runSh(t *testing.T, env []string, script string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...) //nolint:gosec // G204: the test's own scripts
	cmd.Env = append([]string{"PATH=/usr/bin:/bin"}, env...)
	out, err := cmd.CombinedOutput()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return string(out), exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), 0
}

// TestMakeInstallKey: the deploy key reaches root's shell on the server under a fixed name, and a
// leading ~/ in its path still works, though quoted.
func TestMakeInstallKey(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for _, tc := range []struct{ key, cp string }{
		{filepath.Join(home, "my key;x.pub"), "cp '" + filepath.Join(home, "my key;x.pub") + "' "},
		{"~/k.pub", "cp '" + filepath.Join(home, "k.pub") + "' "},
	} {
		out, code := runSh(t, []string{"HOME=" + home}, `make -n -C ../.. install NAME=concerts ADMIN_HOST=admin@server.invalid \
			PROXY_USER=caddy BASE_URL=https://c.test DEPLOY_KEY="$1"`, tc.key)
		if code != 0 {
			t.Fatalf("make -n install: exit %d\n%s", code, out)
		}
		if !strings.Contains(out, "install.sh concerts caddy https://c.test $d/key.pub;") {
			t.Errorf("DEPLOY_KEY=%s: install.sh not given key.pub:\n%s", tc.key, out)
		}
		if !strings.Contains(out, tc.cp) {
			t.Errorf("DEPLOY_KEY=%s: no %q:\n%s", tc.key, tc.cp, out)
		}
	}
}
