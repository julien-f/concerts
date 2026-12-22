package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a test's temporary file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestDeployKeys runs deploy/lib.sh's deploy-key functions on a temporary authorized_keys.
func TestDeployKeys(t *testing.T) {
	t.Parallel()
	lib, err := filepath.Abs("../../deploy/lib.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// Each call in its own shell: die exits.
	lib1 := func(args ...string) (string, int) {
		return runSh(t, nil, `set -eu; . "$1"; shift; "$@"`, append([]string{lib}, args...)...)
	}
	pub := map[string]string{}
	fp := map[string]string{}
	for _, k := range []string{"a", "b", "c"} {
		key := filepath.Join(dir, k)
		if out, code := runSh(t, nil, `ssh-keygen -q -t ed25519 -N '' -C "$1@host" -f "$2"`, k, key); code != 0 {
			t.Fatalf("ssh-keygen: %s", out)
		}
		pub[k] = strings.TrimSpace(readFile(t, key+".pub"))
		out, _ := runSh(t, nil, `ssh-keygen -lf "$1" | awk '{ print $2 }'`, key+".pub")
		fp[k] = strings.TrimSpace(out)
	}
	a := filepath.Join(dir, "authorized_keys")
	has := func(k string) bool { return strings.Contains(readFile(t, a), strings.Fields(pub[k])[1]) }
	count := func() int { return strings.Count(readFile(t, a), "\n") }

	if out, code := lib1("keys_add", a, filepath.Join(dir, "a.pub")); code != 0 {
		t.Fatalf("add creates the file: %s", out)
	}
	if got := readFile(t, a); got != "restrict "+pub["a"]+"\n" {
		t.Errorf("added key: %q, want it with restrict", got)
	}
	if st, _ := os.Stat(a); st.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, want 0644", st.Mode().Perm())
	}
	if out, code := lib1("keys_add", a, filepath.Join(dir, "b.pub")); code != 0 {
		t.Fatalf("add a second key: %s", out)
	}
	if out, code := lib1("keys_add", a, filepath.Join(dir, "a.pub")); code != 0 || !strings.Contains(out, "already allowed") || count() != 2 {
		t.Errorf("add an allowed key again: exit %d, %d lines, output %q", code, count(), out)
	}

	two := filepath.Join(dir, "two.pub")
	writeFile(t, two, pub["a"]+"\n"+pub["c"]+"\n", 0o600)
	bad := filepath.Join(dir, "bad.pub")
	writeFile(t, bad, "ssh-ed25519 garbage x\n", 0o600)
	opt := filepath.Join(dir, "opt.pub")
	writeFile(t, opt, `command="sh" `+pub["c"]+"\n", 0o600)
	for name, f := range map[string]string{"two keys in one file": two, "invalid key": bad, "key with options": opt} {
		if _, code := lib1("keys_add", a, f); code == 0 {
			t.Errorf("%s accepted", name)
		}
	}
	if count() != 2 {
		t.Errorf("refused adds changed the file:\n%s", readFile(t, a))
	}

	if out, code := lib1("keys_remove", a, fp["a"]); code != 0 || has("a") || !has("b") {
		t.Errorf("remove by fingerprint: exit %d, output %q, file:\n%s", code, out, readFile(t, a))
	}
	if _, code := lib1("keys_remove", a, fp["c"]); code == 0 {
		t.Error("unknown fingerprint accepted")
	}
	if out, code := lib1("keys_remove", a, fp["b"]); code == 0 || !strings.Contains(out, "is the last key") || !has("b") {
		t.Errorf("last key: exit %d, output %q", code, out)
	}
	if _, err := os.Stat(a + ".new"); !os.IsNotExist(err) {
		t.Errorf("leftover after a refusal: %v", err)
	}

	for _, f := range []string{"SHA256:x", "MD5:aa", fp["b"] + ";id", fp["b"] + " x", strings.TrimPrefix(fp["b"], "SHA256:")} {
		if _, code := lib1("check_fingerprint", f); code == 0 {
			t.Errorf("fingerprint %q accepted", f)
		}
	}
	if out, code := lib1("check_fingerprint", fp["b"]); code != 0 {
		t.Errorf("real fingerprint refused: %s", out)
	}
}
