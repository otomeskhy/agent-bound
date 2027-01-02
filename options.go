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
	"strconv"
	"strings"
)

type options struct {
	path, flavour, agent string // empty when not given
	rebuild, version     bool
	allowEnv, editEnv    bool
	readOnlyGit          bool
	noImagePaste         bool
	ports                []port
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
	fs.BoolVar(&o.version, "version", false, "")
	fs.BoolVar(&o.version, "v", false, "")
	fs.BoolVar(&o.allowEnv, "allow-env", false, "")
	fs.BoolVar(&o.editEnv, "edit-env", false, "")
	fs.BoolVar(&o.readOnlyGit, "read-only-git", false, "")
	fs.BoolVar(&o.noImagePaste, "no-image-paste", false, "")
	fs.Func("port", "", func(s string) error {
		p, err := parsePort(s)
		o.ports = append(o.ports, p)
		return err
	})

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

// rawTerminal changes settings of the terminal, to get every key at once. It
// fails if stdin is not a terminal.
func rawTerminal(settings ...string) (restore func(), err error) {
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
	if _, err := stty(settings...); err != nil {
		return nil, err
	}
	return func() { stty(saved) }, nil
}

// port is a port on the Mac and the one in the container it leads to.
type port struct{ mac, container uint16 }

func (p port) String() string {
	if p.mac == p.container {
		return fmt.Sprint(p.mac)
	}
	return fmt.Sprintf("%d:%d", p.mac, p.container)
}

// parsePort accepts only numbers, never an address, because that could open
// the port to the network.
func parsePort(s string) (port, error) {
	mac, inside, both := strings.Cut(s, ":")
	if !both {
		inside = mac
	}
	m, err1 := strconv.ParseUint(mac, 10, 16)
	c, err2 := strconv.ParseUint(inside, 10, 16)
	if err1 != nil || err2 != nil || m == 0 || c == 0 {
		return port{}, errors.New("use a port like 3000, or 8081:8080 for 8081 on the Mac and 8080 in the container")
	}
	return port{uint16(m), uint16(c)}, nil
}
