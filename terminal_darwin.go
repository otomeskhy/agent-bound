package main

import (
	"bytes"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

const virtualTerminalWorks = true

// virtualTerminal makes a terminal: what is written to outside is typed into
// inside. It passes on every byte as it is.
func virtualTerminal() (outside, inside *os.File, err error) {
	outside, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var name [128]byte // the size TIOCPTYGNAME expects
	for _, call := range []struct {
		request uintptr
		arg     unsafe.Pointer
	}{
		{syscall.TIOCPTYGRANT, nil},
		{syscall.TIOCPTYUNLK, nil},
		{syscall.TIOCPTYGNAME, unsafe.Pointer(&name[0])},
	} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, outside.Fd(), call.request, uintptr(call.arg)); errno != 0 {
			outside.Close()
			return nil, nil, os.NewSyscallError("ioctl", errno)
		}
	}
	path, _, _ := bytes.Cut(name[:], []byte{0})
	inside, err = os.OpenFile(string(path), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		outside.Close()
		return nil, nil, err
	}
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = inside
	if err := stty.Run(); err != nil {
		outside.Close()
		inside.Close()
		return nil, nil, err
	}
	return outside, inside, nil
}
