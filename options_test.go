package main

import (
	"bufio"
	"errors"
	"flag"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want options
	}{
		{"nothing", nil, options{}},
		{"path first", []string{"p", "--flavour", "node", "--agent", "agy"}, options{path: "p", flavour: "node", agent: "agy"}},
		{"path between flags", []string{"--flavour", "node", "p", "--rebuild"}, options{path: "p", flavour: "node", rebuild: true}},
		{"ports", []string{"--port", "3000", "p", "--port", "8081:8080"}, options{path: "p", ports: []port{{3000, 3000}, {8081, 8080}}}},
		{"env flags", []string{"--allow-env", "--edit-env"}, options{allowEnv: true, editEnv: true}},
		{"version", []string{"--version"}, options{version: true}},
		{"version, short", []string{"-v"}, options{version: true}},
		{"read-only git", []string{"--read-only-git"}, options{readOnlyGit: true}},
		{"no image paste", []string{"--no-image-paste"}, options{noImagePaste: true}},
		{"agent args untouched", []string{"--agent", "claude", "--", "--rebuild", "x"}, options{agent: "claude", agentArgs: []string{"--rebuild", "x"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseArgs(tt.args)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseArgsErrors(t *testing.T) {
	if _, err := parseArgs([]string{"a", "b"}); err == nil || !strings.Contains(err.Error(), "only one path") {
		t.Errorf("two paths: got %v", err)
	}
	if _, err := parseArgs([]string{"--nope"}); err == nil {
		t.Error("unknown flag: got no error")
	}
	if _, err := parseArgs([]string{"--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("--help: got %v, want flag.ErrHelp", err)
	}
}

func TestParsePortRefuses(t *testing.T) {
	for _, s := range []string{"", "0", "65536", "+1", "a", "1:2:3", "0.0.0.0:3000", "0.0.0.0:3000:3000", "3000:", ":3000", "3000/udp", " 3000"} {
		if got, err := parsePort(s); err == nil {
			t.Errorf("%q: got %v, want an error", s, got)
		}
	}
	if _, err := parseArgs([]string{"--port", "0.0.0.0:3000:3000"}); err == nil || !strings.Contains(err.Error(), "8081:8080") {
		t.Errorf("got %v, want an error with an example", err)
	}
}

func TestChoose(t *testing.T) {
	const up, down = "\x1b[A", "\x1b[B"
	tests := []struct{ name, keys, want string }{
		{"enter picks the default", "\n", "go"},
		{"down", down + "\n", "node"},
		{"up", up + "\n", "base"},
		{"wraps at the bottom", down + down + "\n", "base"},
		{"wraps at the top", up + up + "\n", "node"},
		{"application mode arrows", "\x1bOB\n", "node"},
		{"carriage return", down + "\r", "node"},
		{"other keys do nothing", "x3\x1b[Z\x1b[C\x1b[3~" + down + "\n", "node"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := choose(bufio.NewReader(strings.NewReader(tt.keys)), io.Discard, "Flavour", []string{"base", "go", "node"}, "go")
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestChooseCancels(t *testing.T) {
	for name, keys := range map[string]string{"end of input": "", "Ctrl-C": "\x03", "Ctrl-D": "\x04"} {
		if got, err := choose(bufio.NewReader(strings.NewReader(keys)), io.Discard, "Flavour", []string{"base"}, "base"); err == nil {
			t.Errorf("%s: got %q, want an error", name, got)
		}
	}
}

func TestChooseShowsMenuThenAnswer(t *testing.T) {
	var out strings.Builder
	if _, err := choose(bufio.NewReader(strings.NewReader("\n")), &out, "Flavour", []string{"base", "go"}, "go"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Flavour:", "  base\n", "❯ go", "Flavour: go\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q does not contain %q", out.String(), want)
		}
	}
}
