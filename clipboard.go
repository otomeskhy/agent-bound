package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// clipboardVariable tells the xclip script in the image where to ask.
const clipboardVariable = "AGENT_BOUND_CLIPBOARD"

// startClipboard lets the container ask this Mac for the image on its
// clipboard. The address holds a secret, as other programs and containers can
// reach the port too.
func startClipboard(read func(context.Context) []byte) (address string, stop func(), err error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	path := "/" + rand.Text()
	server := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte(path)) != 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			image := read(r.Context())
			if image == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(image)
		}),
	}
	go server.Serve(listener)
	port := listener.Addr().(*net.TCPAddr).Port
	return fmt.Sprintf("http://host.docker.internal:%d%s", port, path), func() { server.Close() }, nil
}

// clipboardScript prints the image as PNG in base64, or nothing. It never
// looks at text. A screenshot can be there as TIFF only. So can the icon of a
// file copied in Finder, which is not what anyone wants to paste.
const clipboardScript = `
ObjC.import("AppKit")
function run([name]) {
  const board = name ? $.NSPasteboard.pasteboardWithName(name) : $.NSPasteboard.generalPasteboard
  let png = board.dataForType("public.png")
  if (png.isNil()) {
    const tiff = board.dataForType("public.tiff")
    if (tiff.isNil() || !board.stringForType("public.file-url").isNil()) return ""
    const image = $.NSBitmapImageRep.imageRepWithData(tiff)
    if (image.isNil()) return ""
    png = image.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $())
  }
  return png.base64EncodedStringWithOptions(0).js
}`

// clipboardImage returns the image on a clipboard as PNG, or nil. An empty
// name means the one in use.
func clipboardImage(ctx context.Context, name string) []byte {
	out, err := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", clipboardScript, name).Output()
	if err != nil {
		return nil
	}
	image, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil || len(image) == 0 {
		return nil
	}
	return image
}
