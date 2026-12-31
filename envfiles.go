package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// findEnvFiles lists the .env files in the project, as paths inside it. Those
// in git are listed apart: hiding them is no use, as their content is in the
// history, and the agent could commit the empty version.
func findEnvFiles(project string) (hide, tracked []string, err error) {
	err = filepath.WalkDir(project, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // not readable for the user, so not for the agent either
		}
		if d.IsDir() {
			if slices.Contains([]string{".git", "node_modules", "vendor"}, d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !isEnvName(d.Name()) {
			return nil
		}
		// Skip links to nothing: Docker would create the missing file.
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			return nil
		}
		name, err := filepath.Rel(project, path)
		if err != nil {
			return err
		}
		if inGit(path) {
			tracked = append(tracked, name)
			return nil
		}
		if strings.ContainsAny(name, `,"`) {
			return fmt.Errorf("cannot hide %s: Docker cannot mount a path with a comma or double quote; rename it, or use --allow-env", name)
		}
		hide = append(hide, name)
		return nil
	})
	return hide, tracked, err
}

func isEnvName(name string) bool {
	name = strings.ToLower(name) // macOS usually ignores letter case
	return name == ".env" || strings.HasPrefix(name, ".env.") &&
		!slices.Contains([]string{".example", ".sample", ".template", ".dist"}, filepath.Ext(name))
}

func inGit(path string) bool {
	dir, name := filepath.Split(path)
	// The agent can edit the project's git settings: fsmonitor names a program to run.
	return exec.Command("git", "-c", "core.fsmonitor=false", "--literal-pathspecs", "-C", dir, "ls-files", "--error-unmatch", "--", name).Run() == nil
}

// statAll and replaced tell whether a file was swapped for another one, which
// takes the cover off in a running container.
func statAll(project string, names []string) (map[string]os.FileInfo, error) {
	result := map[string]os.FileInfo{}
	for _, name := range names {
		info, err := os.Stat(filepath.Join(project, name))
		if err != nil {
			return nil, err
		}
		result[name] = info
	}
	return result, nil
}

func replaced(project string, before map[string]os.FileInfo) []string {
	var result []string
	for name, old := range before {
		if info, err := os.Stat(filepath.Join(project, name)); err == nil && !os.SameFile(old, info) {
			result = append(result, name)
		}
	}
	slices.Sort(result)
	return result
}

// emptyFile returns the file that covers others, and makes sure it is empty.
func emptyFile(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "empty")
	return path, os.WriteFile(path, nil, 0o644)
}
