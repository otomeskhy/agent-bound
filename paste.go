package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// pastedFolder is where the container sees the images that were pasted.
const pastedFolder = "/pasted"

// pastedImage copies the image to dir if a paste is nothing but the path of
// one on this Mac, and returns the path the container has for the copy.
// Otherwise it is empty.
func pastedImage(paste, project, dir string) string {
	path := strings.TrimSpace(paste)
	if !filepath.IsAbs(path) && !strings.HasPrefix(path, "'") {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		path = unquote(path)
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".webp"}, ext) {
		return ""
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil || contains(project, path) { // the container has those already
		return ""
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	f, err := os.CreateTemp(dir, "image-*"+ext)
	if err != nil {
		return ""
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return ""
	}
	return pastedFolder + "/" + filepath.Base(f.Name())
}

// unquote undoes what terminals do to a path, so that a shell can take it.
func unquote(path string) string {
	if len(path) > 1 && path[0] == '\'' && path[len(path)-1] == '\'' {
		return strings.ReplaceAll(path[1:len(path)-1], `'\''`, "'")
	}
	var out strings.Builder
	escaped := false
	for _, c := range path {
		if c == '\\' && !escaped {
			escaped = true
			continue
		}
		out.WriteRune(c)
		escaped = false
	}
	return out.String()
}

// passOnInput copies what is typed, until the end. Only a paste can be
// replaced, if change returns something for it. Terminals mark a paste when
// the agent asks for that. Nothing is held back: a paste that arrives in
// pieces is passed on as it is.
func passOnInput(in io.Reader, out io.Writer, change func(paste string) string) {
	const start, end = "\x1b[200~", "\x1b[201~"
	buf := make([]byte, 32*1024)
	for {
		n, err := in.Read(buf)
		data := buf[:n]
		if paste, ok := strings.CutPrefix(string(data), start); ok {
			if paste, ok = strings.CutSuffix(paste, end); ok {
				if changed := change(paste); changed != "" {
					data = []byte(start + changed + end)
				}
			}
		}
		if _, writeErr := out.Write(data); err != nil || writeErr != nil {
			return
		}
	}
}

// watchPastes returns a terminal to give to docker in place of stdin.
func watchPastes(change func(paste string) string) (terminal *os.File, stop func(), err error) {
	outside, inside, err := virtualTerminal()
	if err != nil {
		return nil, nil, err
	}
	// Docker does this for the terminal it gets, so do it for the real one.
	restore, err := rawTerminal("raw", "-echo")
	if err != nil {
		outside.Close()
		inside.Close()
		return nil, nil, fmt.Errorf("stty: %w", err)
	}
	go passOnInput(os.Stdin, outside, change)
	return inside, restore, nil
}
