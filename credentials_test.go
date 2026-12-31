package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseEnv(t *testing.T) {
	names, got, err := parseEnv("# comment\n\nPLAIN=one\n  export EXPORTED=two\nDOUBLE=\"three four\"\nSINGLE='five'\n" +
		"INSIDE=a=b#c \"d\" $HOME \\n\nHALF=\"six\nQUOTE=\"\nEMPTY=\nWINDOWS=seven\r\nLAST=eight")
	if err != nil {
		t.Fatal(err)
	}
	want := "PLAIN=one\nEXPORTED=two\nDOUBLE=three four\nSINGLE=five\n" +
		"INSIDE=a=b#c \"d\" $HOME \\n\nHALF=\"six\nQUOTE=\"\nEMPTY=\nWINDOWS=seven\nLAST=eight\n"
	if got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	if want := []string{"PLAIN", "EXPORTED", "DOUBLE", "SINGLE", "INSIDE", "HALF", "QUOTE", "EMPTY", "WINDOWS", "LAST"}; !slices.Equal(names, want) {
		t.Errorf("names: got %q, want %q", names, want)
	}
}

func TestParseEnvErrorsHideTheContent(t *testing.T) {
	for _, line := range []string{"SECRET", "=SECRET", "A SECRET=x", "NAME =SECRET", "1SECRET=x", "export", "A-SECRET=x", "SECRET=\xff", "SECRET=\x00"} {
		_, _, err := parseEnv("OK=1\n" + line + "\n")
		if err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%q: got %v, want an error with the line number and not the content", line, err)
		}
	}
}

func TestCheckConfigDir(t *testing.T) {
	home := fakeHome(t)
	real := filepath.Join(home, "dotfiles", "config")
	mkdir(t, filepath.Join(real, "agent-bound", "shop-123"))
	symlink(t, real, filepath.Join(home, ".config"))
	dir := filepath.Join(home, ".config", "agent-bound")
	mkdir(t, filepath.Join(home, "code"))

	for _, project := range []string{"dotfiles", "dotfiles/config", "dotfiles/config/agent-bound", "dotfiles/config/agent-bound/shop-123"} {
		if err := checkConfigDir(filepath.Join(home, project), dir); err == nil {
			t.Errorf("%s: got no error", project)
		}
	}
	if err := checkConfigDir(filepath.Join(home, "code"), dir); err != nil {
		t.Errorf("other project: got %v", err)
	}
	// Also before the folder exists: it could be created while the agent runs.
	if err := os.RemoveAll(filepath.Join(real, "agent-bound")); err != nil {
		t.Fatal(err)
	}
	if err := checkConfigDir(filepath.Join(home, "dotfiles"), dir); err == nil {
		t.Error("no settings yet: got no error")
	}
}

func TestCheckConfigDirRefusesPathsDockerCannotMount(t *testing.T) {
	home := fakeHome(t)
	mkdir(t, filepath.Join(home, "code"))
	if err := checkConfigDir(filepath.Join(home, "code"), filepath.Join(home, "a,b", "agent-bound")); err == nil {
		t.Error("got no error")
	}
}

func TestCredentialsFileIsPerProject(t *testing.T) {
	a, b := credentialsFile("/c", "/Users/me/code/shop"), credentialsFile("/c", "/Users/me/work/shop")
	if a == b {
		t.Error("projects with the same folder name share credentials")
	}
	if !strings.HasPrefix(a, "/c/shop-") || filepath.Base(a) != "agent.env" {
		t.Errorf("got %s", a)
	}
}

func TestEditEnv(t *testing.T) {
	dir := t.TempDir()
	editor := filepath.Join(dir, "my-editor")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\n[ \"$1\" = --wait ] && echo KEY=x > \"$2\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", "'"+editor+"' --wait")
	file := filepath.Join(dir, "a b", "shop-1", "agent.env")
	if err := editEnv(file); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); string(data) != "KEY=x\n" {
		t.Errorf("got %q: the editor did not get its option and the file", data)
	}
	for path, want := range map[string]os.FileMode{file: 0o600, filepath.Dir(file): 0o700} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: got %v, %v; want mode %v", path, info, err, want)
		}
	}
}

func TestPipeDoesNotBlockOnMuchText(t *testing.T) {
	text := strings.Repeat("x", 1<<20)
	r, err := pipe(text)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, []byte(text)) {
		t.Errorf("got %d bytes, %v", len(got), err)
	}
}
