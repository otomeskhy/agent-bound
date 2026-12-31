package main

import (
	"os"
	"os/exec"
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

func git(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestFindEnvFiles(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{
		".env", ".env.local", "apps/web/.env", "in-git/.env", "in-git/.env.local", // wanted
		".env.example", ".env.sample", ".env.template", ".env.dist", ".env.local.example", ".envrc", "env",
		".git/.env", "node_modules/x/.env", "vendor/.env", "venv/.env/lib.py", "secret",
	} {
		write(t, at(name), "KEY=x")
	}
	symlink(t, "secret", at(".env.link"))
	symlink(t, "missing", at(".env.broken"))
	symlink(t, "apps", at(".env.folder"))
	git(t, "init", "-q", at("in-git"))
	git(t, "-C", at("in-git"), "add", ".env")

	hide, tracked, err := findEnvFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".env", ".env.link", ".env.local", "apps/web/.env", "in-git/.env.local"}; !slices.Equal(hide, want) {
		t.Errorf("hide: got %q, want %q", hide, want)
	}
	if want := []string{"in-git/.env"}; !slices.Equal(tracked, want) {
		t.Errorf("tracked: got %q, want %q", tracked, want)
	}
}

func TestFindEnvFilesRefusesPathsDockerCannotMount(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a,b", ".env"), "")
	if _, _, err := findEnvFiles(dir); err == nil || !strings.Contains(err.Error(), "a,b/.env") {
		t.Errorf("got %v, want an error naming the file", err)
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
		path, err := emptyFile(dir)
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

// The agent can edit the project's git settings, so git must not run programs
// named there on the Mac.
func TestInGitRunsNothingFromTheProject(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	script := filepath.Join(dir, "script")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "repo")
	write(t, filepath.Join(repo, ".env"), "x")
	git(t, "init", "-q", repo)
	git(t, "-C", repo, "add", ".env")
	git(t, "-C", repo, "config", "core.fsmonitor", script)
	if !inGit(filepath.Join(repo, ".env")) {
		t.Error("tracked file not recognised")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("git ran a program from the project's settings")
	}
}
