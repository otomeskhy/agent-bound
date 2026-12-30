package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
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

// choose asks for one of names. An empty answer picks def.
func choose(in *bufio.Reader, out io.Writer, label string, names []string, def string) (string, error) {
	fmt.Fprintf(out, "%s:\n", label)
	for i, name := range names {
		suffix := ""
		if name == def {
			suffix = " (default)"
		}
		fmt.Fprintf(out, "  %d) %s%s\n", i+1, name, suffix)
	}
	for {
		fmt.Fprint(out, "> ")
		line, err := in.ReadString('\n')
		if err != nil {
			return "", errors.New("no choice made")
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return def, nil
		}
		if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(names) {
			return names[n-1], nil
		}
	}
}
