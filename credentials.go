package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// credentialsFile holds what the user wants agents to have in this project.
func credentialsFile(configDir, project string) string {
	return filepath.Join(configDir, projectID(project), "agent.env")
}

// checkConfigDir refuses a project that would show an agent the credentials.
// Hidden folders in the home folder are refused already, but ~/.config can be
// a link to somewhere else.
func checkConfigDir(project, dir string) error {
	// Create it now, to know where it really is before an agent starts.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if !mountable(dir) {
		return fmt.Errorf("%q: Docker cannot mount a path with a comma, double quote or control character", dir)
	}
	for _, inside := range []bool{contains(project, dir), contains(dir, project)} {
		if inside {
			return fmt.Errorf("refusing to run in %s: agent-bound keeps credentials in %s", project, dir)
		}
	}
	return nil
}

// contains compares files rather than names: macOS usually ignores letter case.
func contains(folder, path string) bool {
	info, err := os.Stat(folder)
	if err != nil {
		return false
	}
	for ; ; path = filepath.Dir(path) {
		if other, err := os.Stat(path); err == nil && os.SameFile(info, other) {
			return true
		}
		if path == filepath.Dir(path) {
			return false
		}
	}
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// parseEnv reads NAME=value lines and returns them the way Docker wants them,
// which is without export and quotes. Errors never show what is in a line.
func parseEnv(text string) (names []string, normalised string, err error) {
	var out strings.Builder
	number := 0
	for line := range strings.Lines(text) {
		number++
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		name, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok || !envName.MatchString(name) {
			return nil, "", fmt.Errorf("line %d is not NAME=value", number)
		}
		if n := len(value); n > 1 && value[0] == value[n-1] && (value[0] == '"' || value[0] == '\'') {
			value = value[1 : n-1]
		}
		if !utf8.ValidString(value) || strings.Contains(value, "\x00") {
			return nil, "", fmt.Errorf("line %d has characters that are not text", number) // Docker's error would show the value
		}
		names = append(names, name)
		fmt.Fprintf(&out, "%s=%s\n", name, value)
	}
	return names, out.String(), nil
}

// editEnv opens the file in the user's editor, creating it if needed.
func editEnv(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.WriteString("# NAME=value lines. Every agent run on this project gets them, and can use them without asking.\n")
		f.Close()
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	cmd := exec.Command("open", "-t", file)
	if editor := os.Getenv("EDITOR"); editor != "" {
		cmd = exec.Command("sh", "-c", editor+` "$1"`, "sh", file) // it may contain options
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("opening %s: %w", file, err)
	}
	return nil
}

// pipe returns a file to read the text from, without it touching the disk.
func pipe(text string) (*os.File, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	go func() { // a pipe holds little, so writing may have to wait for the reader
		defer w.Close()
		w.WriteString(text)
	}()
	return r, nil
}
