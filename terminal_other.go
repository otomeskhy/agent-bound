//go:build !darwin

package main

import (
	"errors"
	"os"
)

const virtualTerminalWorks = false

func virtualTerminal() (outside, inside *os.File, err error) {
	return nil, nil, errors.New("only works on macOS")
}
