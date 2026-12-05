//go:build darwin

package main

import (
	"bufio"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"strings"

	"ezpanel/internal/localize"
)

func terminal() bool {
	_, e := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TIOCGETA)
	return e == nil
}
func readPassword(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	old, e := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if e != nil {
		return "", localize.Error("error.password_reading_requires_interactive_terminals")
	}
	next := *old
	next.Lflag &^= unix.ECHO
	if e = unix.IoctlSetTermios(fd, unix.TIOCSETA, &next); e != nil {
		return "", e
	}
	defer unix.IoctlSetTermios(fd, unix.TIOCSETA, old)
	fmt.Print(prompt)
	p, e := bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Println()
	return strings.TrimSuffix(strings.TrimSuffix(p, "\n"), "\r"), e
}
