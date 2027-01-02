package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// findEnvFiles lists the .env files in the project, as paths inside it, and the
// folders it could not look into. For a link it gives the file the link leads
// to, as the link can lead elsewhere in the container. It does not ask git which
// files it tracks: the agent can edit the project's git settings, and some of
// those make git run a program.
func findEnvFiles(project string) (hide, unread []string, err error) {
	err = filepath.WalkDir(project, func(path string, d fs.DirEntry, walkErr error) error {
		name, err := filepath.Rel(project, path)
		if err != nil {
			return err
		}
		if walkErr != nil {
			unread = append(unread, name)
			return nil
		}
		if d.IsDir() {
			if path != project && slices.Contains([]string{".git", "node_modules", "vendor"}, d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !isEnvName(d.Name()) {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if name = linkedFile(project, path); name == "" {
				return nil
			}
		}
		if !mountable(name) {
			return fmt.Errorf("cannot hide %q: Docker cannot mount a path with a comma, double quote or control character; rename it, or use --allow-env", name)
		}
		hide = append(hide, name)
		return nil
	})
	slices.Sort(hide)
	return slices.Compact(hide), unread, err // Docker refuses to cover a file twice
}

// linkedFile returns the path inside the project of the file a link leads to.
// It is empty for links to nothing, as Docker would create the missing file,
// and for links out of the project, which lead nowhere in the container.
func linkedFile(project, link string) string {
	project, err := filepath.EvalSymlinks(project)
	if err != nil {
		return ""
	}
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		return ""
	}
	name, inside := strings.CutPrefix(target, project+"/")
	if info, err := os.Stat(target); err != nil || info.IsDir() || !inside {
		return ""
	}
	return name
}

func isEnvName(name string) bool {
	name = strings.ToLower(name) // macOS usually ignores letter case
	return name == ".env" || strings.HasPrefix(name, ".env.") &&
		!slices.Contains([]string{".example", ".sample", ".template", ".dist"}, filepath.Ext(name))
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

// writeFile returns a file to mount, and makes sure of what is in it.
func writeFile(dir, name, content string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	return path, os.WriteFile(path, []byte(content), 0o644)
}
