package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFindEnvFiles(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "shop")
	at := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{
		".env", ".env.local", "apps/web/.env", "closed/.env", // wanted, except for the last
		".env.example", ".env.sample", ".env.template", ".env.dist", ".env.local.example", ".envrc", "env",
		".git/.env", "node_modules/x/.env", "vendor/.env", "venv/.env/lib.py", "secret",
	} {
		write(t, at(name), "KEY=x")
	}
	symlink(t, "secret", at(".env.link"))
	symlink(t, "../../.env.local", at("apps/web/.env.local"))
	write(t, at("packages/config/keys"), "KEY=x")
	symlink(t, "../packages/config", at("node_modules/config"))
	symlink(t, "../../node_modules/config/keys", at("apps/web/.env.shared"))
	symlink(t, "missing", at(".env.broken"))
	write(t, filepath.Join(root, "shop-2", "secret"), "KEY=x")
	symlink(t, "../shop-2/secret", at(".env.outside"))
	symlink(t, "/dev/null", at(".env.device"))
	symlink(t, "apps", at(".env.folder"))
	os.Chmod(at("closed"), 0)
	defer os.Chmod(at("closed"), 0o700)

	hide, unread, err := findEnvFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".env", ".env.local", "apps/web/.env", "packages/config/keys", "secret"}; !slices.Equal(hide, want) {
		t.Errorf("hide: got %q, want %q", hide, want)
	}
	if want := []string{"closed"}; !slices.Equal(unread, want) {
		t.Errorf("unread: got %q, want %q", unread, want)
	}
}

// Docker reads only the first line of a mount, and would then mount the empty
// file somewhere else and writable.
func TestFindEnvFilesRefusesPathsDockerCannotMount(t *testing.T) {
	for _, folder := range []string{"a,b", `a"b`, "a\nb", "a\x1b[2Kb"} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, folder, ".env"), "")
		_, _, err := findEnvFiles(dir)
		if err == nil || !strings.Contains(err.Error(), "b/.env") || strings.ContainsAny(err.Error(), "\n\x1b") {
			t.Errorf("%q: got %v, want an error with the quoted name", folder, err)
		}
	}
}

func TestReplaced(t *testing.T) {
	dir := t.TempDir()
	names := []string{"same", "edited", "gone", "replaced"}
	for _, name := range names {
		write(t, filepath.Join(dir, name), "old")
	}
	before, err := statAll(dir, names)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "edited"), "new content")
	os.Remove(filepath.Join(dir, "gone"))
	write(t, filepath.Join(dir, "tmp"), "new")
	if err := os.Rename(filepath.Join(dir, "tmp"), filepath.Join(dir, "replaced")); err != nil {
		t.Fatal(err)
	}
	if got := replaced(dir, before); !slices.Equal(got, []string{"replaced"}) {
		t.Errorf("got %q, want only the replaced file", got)
	}
}

func TestEmptyFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config", "agent-bound")
	for _, step := range []string{"missing", "filled"} {
		path, err := writeFile(dir, "empty", "")
		if err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
			t.Errorf("%s: got %q, %v", step, data, err)
		}
		write(t, path, "not empty")
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("folder: got %v, %v; want it private", info, err)
	}
}

// Folders with these names are skipped inside a project, but can also be one.
func TestFindEnvFilesInAProjectNamedLikeASkippedFolder(t *testing.T) {
	for _, name := range []string{"vendor", "node_modules"} {
		dir := filepath.Join(t.TempDir(), name)
		write(t, filepath.Join(dir, ".env"), "KEY=x")
		if hide, _, err := findEnvFiles(dir); err != nil || !slices.Equal(hide, []string{".env"}) {
			t.Errorf("%s: got %q, %v; want .env", name, hide, err)
		}
	}
}
