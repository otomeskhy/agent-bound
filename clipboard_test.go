package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestClipboardHelper(t *testing.T) {
	var image []byte
	asked := 0
	address, stop, err := startClipboard(func(context.Context) []byte { asked++; return image })
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() != "host.docker.internal" || len(u.Path) < 20 {
		t.Fatalf("address %q, %v", address, err)
	}
	get := func(path string) (int, string) {
		t.Helper()
		r, err := http.Get("http://127.0.0.1:" + u.Port() + path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		body, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(body)
	}

	if code, body := get(u.Path); code != http.StatusNotFound || body != "" {
		t.Errorf("no image: got %d %q", code, body)
	}
	image = []byte("png")
	if code, body := get(u.Path); code != http.StatusOK || body != "png" {
		t.Errorf("image: got %d %q", code, body)
	}
	asked = 0
	for _, path := range []string{"/", "/wrong", u.Path + "x"} {
		if code, body := get(path); code != http.StatusForbidden || body != "" {
			t.Errorf("%q instead of the secret: got %d %q", path, code, body)
		}
	}
	if asked > 0 {
		t.Error("read the clipboard without the right secret")
	}

	other, stopOther, err := startClipboard(func(context.Context) []byte { return nil })
	if err != nil {
		t.Fatal(err)
	}
	stopOther()
	if o, _ := url.Parse(other); o.Path == u.Path {
		t.Error("two runs have the same secret")
	}
	stop()
	if _, err := http.Get("http://127.0.0.1:" + u.Port() + u.Path); err == nil {
		t.Error("still answers after the agent has stopped")
	}
}

// TestClipboardImage uses a clipboard of its own, not the one in use.
func TestClipboardImage(t *testing.T) {
	if _, err := exec.LookPath("osascript"); err != nil {
		t.Skip("needs macOS")
	}
	var picture bytes.Buffer
	png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 3, 2)))
	file := filepath.Join(t.TempDir(), "picture.png")
	write(t, file, picture.String())
	board := fmt.Sprintf("agent-bound-test-%d", os.Getpid())

	const data, tiff = `$.NSData.dataWithContentsOfFile(file)`, `$.NSImage.alloc.initWithContentsOfFile(file).TIFFRepresentation`
	const addPNG, addTIFF = `p.setDataForType(` + data + `, "public.png");`, `p.setDataForType(` + tiff + `, "public.tiff");`
	const addFile = `p.setStringForType("file:///tmp/x.pdf", "public.file-url");`
	for name, tt := range map[string]struct {
		put  string
		want bool
	}{
		"nothing":       {``, false},
		"text":          {`p.setStringForType("password", "public.utf8-plain-text");`, false},
		"png":           {addPNG, true},
		"tiff":          {addTIFF, true},
		"file and icon": {addFile + addTIFF, false},
		"file and png":  {addFile + addPNG, true},
	} {
		t.Run(name, func(t *testing.T) {
			script := `ObjC.import("AppKit"); function run([board, file]) { const p = $.NSPasteboard.pasteboardWithName(board); p.clearContents; ` + tt.put + ` }`
			if out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script, board, file).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			got := clipboardImage(context.Background(), board)
			if !tt.want {
				if got != nil {
					t.Errorf("got %d bytes, want nothing", len(got))
				}
				return
			}
			if size, err := png.DecodeConfig(bytes.NewReader(got)); err != nil || size.Width != 3 || size.Height != 2 {
				t.Errorf("not the picture: %v, %v, %s", size, err, base64.StdEncoding.EncodeToString(got[:min(len(got), 40)]))
			}
		})
	}
}
