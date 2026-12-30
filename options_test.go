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

func TestChoose(t *testing.T) {
	names := []string{"base", "go", "node"}
	for input, want := range map[string]string{
		"\n":        "base",
		"3\n":       "node",
		"9\nx\n2\n": "go",
	} {
		got, err := choose(bufio.NewReader(strings.NewReader(input)), io.Discard, "Flavour", names, "base")
		if err != nil || got != want {
			t.Errorf("input %q: got %q, %v; want %q", input, got, err, want)
		}
	}
}

func TestChooseStopsAtEndOfInput(t *testing.T) {
	if got, err := choose(bufio.NewReader(strings.NewReader("")), io.Discard, "Flavour", []string{"base"}, "base"); err == nil {
		t.Errorf("got %q, want an error", got)
	}
}

func TestChooseOutput(t *testing.T) {
	var out strings.Builder
	if _, err := choose(bufio.NewReader(strings.NewReader("\n")), &out, "Flavour", []string{"base", "go", "node"}, "base"); err != nil {
		t.Fatal(err)
	}
	want := "Flavour:\n  1) base (default)\n  2) go\n  3) node\n> "
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}
