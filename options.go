package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

type options struct {
	path, flavour, agent string // empty when not given
	rebuild              bool
	agentArgs            []string // everything after --
}

func parseArgs(args []string) (options, error) {
	var o options
	if i := slices.Index(args, "--"); i >= 0 {
		args, o.agentArgs = args[:i], args[i+1:]
	}

	fs := flag.NewFlagSet("agent-bound", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.flavour, "flavour", "", "")
	fs.StringVar(&o.agent, "agent", "", "")
	fs.BoolVar(&o.rebuild, "rebuild", false, "")

	// The flag package stops at the first non-flag, so take that as the
	// path and carry on with the rest.
	for {
		if err := fs.Parse(args); err != nil {
			return options{}, err
		}
		if fs.NArg() == 0 {
			return o, nil
		}
		if o.path != "" {
			return options{}, errors.New("only one path can be given")
		}
		o.path, args = fs.Arg(0), fs.Args()[1:]
	}
}

// choose shows a menu of names, starting on def: arrow keys move and Enter
// picks. The terminal must be passing on single keys; see rawTerminal.
func choose(in *bufio.Reader, out io.Writer, label string, names []string, def string) (string, error) {
	const hideCursor, showCursor = "\x1b[?25l", "\x1b[?25h"
	selected := max(slices.Index(names, def), 0)

	fmt.Fprintf(out, "%s%s: (arrows to move, Enter to pick)\n", hideCursor, label)
	defer fmt.Fprint(out, showCursor)
	for {
		for i, name := range names {
			if i == selected {
				fmt.Fprintf(out, "\x1b[36m❯ %s\x1b[0m\n", name)
			} else {
				fmt.Fprintf(out, "  %s\n", name)
			}
		}
		key, err := readKey(in)
		if err != nil {
			return "", err
		}
		switch key {
		case keyUp:
			selected = (selected + len(names) - 1) % len(names)
		case keyDown:
			selected = (selected + 1) % len(names)
		case keyEnter:
			// Replace the menu with the answer.
			fmt.Fprintf(out, "\x1b[%dA\x1b[J%s: %s\n", len(names)+1, label, names[selected])
			return names[selected], nil
		}
		fmt.Fprintf(out, "\x1b[%dA", len(names)) // back up, to redraw
	}
}

type key int

const (
	keyOther key = iota
	keyUp
	keyDown
	keyEnter
)

func readKey(in *bufio.Reader) (key, error) {
	b, err := in.ReadByte()
	if err != nil || b == 3 || b == 4 { // Ctrl-C, Ctrl-D
		return keyOther, errors.New("cancelled")
	}
	if b == '\n' || b == '\r' {
		return keyEnter, nil
	}
	if b != 0x1b || in.Buffered() == 0 {
		return keyOther, nil
	}
	// Special keys arrive as ESC [ or ESC O, then a sequence ending in a
	// letter or ~. Read all of it, so that no part counts as another key.
	if b, _ = in.ReadByte(); b != '[' && b != 'O' {
		return keyOther, nil
	}
	for {
		if b, err = in.ReadByte(); err != nil {
			return keyOther, errors.New("cancelled")
		}
		switch {
		case b == 'A':
			return keyUp, nil
		case b == 'B':
			return keyDown, nil
		case b >= '@' && b <= '~':
			return keyOther, nil
		}
	}
}

// rawTerminal makes the terminal pass on every key at once, without showing
// it. It fails if stdin is not a terminal.
func rawTerminal() (restore func(), err error) {
	stty := func(args ...string) (string, error) {
		cmd := exec.Command("stty", args...)
		cmd.Stdin = os.Stdin
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	saved, err := stty("-g")
	if err != nil {
		return nil, err
	}
	// -isig: choose handles Ctrl-C itself, so the terminal is always restored.
	if _, err := stty("-icanon", "-echo", "-isig", "min", "1", "time", "0"); err != nil {
		return nil, err
	}
	return func() { stty(saved) }, nil
}
