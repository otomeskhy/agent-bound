package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestPastedImage(t *testing.T) {
	home := fakeHome(t)
	project, other := filepath.Join(home, "shop"), filepath.Join(home, "other")
	mkdir(t, project)
	for _, name := range []string{"shot.png", "my shot.PNG", "it's.jpg", `back\slash.png`, "notes.txt", "none"} {
		write(t, filepath.Join(other, name), "content of "+name)
	}
	write(t, filepath.Join(project, "logo.png"), "logo")
	mkdir(t, filepath.Join(other, "folder.png"))
	symlink(t, filepath.Join(other, "shot.png"), filepath.Join(project, "link.png"))

	for name, tt := range map[string]struct{ paste, want string }{ // want is the file that is copied
		"image":                 {other + "/shot.png", "shot.png"},
		"space around it":       {" " + other + "/shot.png\n", "shot.png"},
		"escaped space":         {other + `/my\ shot.PNG`, "my shot.PNG"},
		"plain space":           {other + "/my shot.PNG", "my shot.PNG"},
		"quotes":                {"'" + other + "/my shot.PNG'", "my shot.PNG"},
		"quote in quotes":       {"'" + other + `/it'\''s.jpg'`, "it's.jpg"},
		"escaped quote":         {other + `/it\'s.jpg`, "it's.jpg"},
		"backslash in the name": {other + `/back\slash.png`, `back\slash.png`},
		"link out of project":   {project + "/link.png", "shot.png"},
		"in the project":        {project + "/logo.png", ""},
		"missing":               {other + "/missing.png", ""},
		"folder":                {other + "/folder.png", ""},
		"not an image":          {other + "/notes.txt", ""},
		"no extension":          {other + "/none", ""},
		"text before it":        {"see " + other + "/shot.png", ""},
		"two images":            {other + "/shot.png " + other + "/shot.png", ""},
		"relative":              {"shot.png", ""},
		"empty":                 {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			got := pastedImage(tt.paste, project, dir)
			if tt.want == "" {
				if files, _ := os.ReadDir(dir); got != "" || len(files) > 0 {
					t.Errorf("got %q and %d files, want nothing", got, len(files))
				}
				return
			}
			copied, ok := strings.CutPrefix(got, pastedFolder+"/")
			if !ok || filepath.Ext(copied) != strings.ToLower(filepath.Ext(tt.want)) {
				t.Fatalf("got path %q", got)
			}
			if data, err := os.ReadFile(filepath.Join(dir, copied)); err != nil || string(data) != "content of "+tt.want {
				t.Errorf("the copy has %q, %v", data, err)
			}
		})
	}

	dir := t.TempDir()
	if a, b := pastedImage(other+"/shot.png", project, dir), pastedImage(other+"/shot.png", project, dir); a == b {
		t.Errorf("the second image replaces the first: both are %s", a)
	}
}

func TestPassOnInput(t *testing.T) {
	const start, end = "\x1b[200~", "\x1b[201~"
	change := func(paste string) string {
		if paste == "image" {
			return "copy"
		}
		return ""
	}
	for _, tt := range []struct{ in, want string }{
		{start + "image" + end, start + "copy" + end},
		{start + "text" + end, start + "text" + end},
		{start + end, start + end},
		{"image", "image"},
		{"x" + start + "image" + end, "x" + start + "image" + end},
		{start + "image", start + "image"},
		{"\x1b", "\x1b"},
		{"\x03\x16\x00\xff", "\x03\x16\x00\xff"},
	} {
		var out bytes.Buffer
		passOnInput(strings.NewReader(tt.in), &out, change)
		if out.String() != tt.want {
			t.Errorf("%q: got %q, want %q", tt.in, out.String(), tt.want)
		}
	}
	var out bytes.Buffer
	in := start + "image" + end
	passOnInput(iotest.OneByteReader(strings.NewReader(in)), &out, change)
	if out.String() != in {
		t.Errorf("in pieces: got %q, want %q", out.String(), in)
	}
}

func TestVirtualTerminal(t *testing.T) {
	outside, inside, err := virtualTerminal()
	if err != nil {
		if virtualTerminalWorks {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	defer outside.Close()
	defer inside.Close()
	if !isTerminal(inside) {
		t.Error("docker would not take it for a terminal")
	}
	// Every byte, and far more than a terminal holds at once.
	want := make([]byte, 300_000)
	for i := range want {
		want[i] = byte(i)
	}
	go passOnInput(bytes.NewReader(want), outside, func(string) string { return "" })
	got := make([]byte, len(want))
	if _, err := io.ReadFull(inside, got); err != nil || !bytes.Equal(got, want) {
		t.Errorf("input changed on the way: %v", err)
	}
}
