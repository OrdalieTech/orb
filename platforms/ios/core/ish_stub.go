//go:build ios && appshell && !ish

package main

import (
	"errors"
	"io"

	"github.com/OrdalieTech/orb/agent/tools"
)

func startIOSLinux(_, _, _ string) {}

func iosBashOperations() tools.BashOperations { return nil }

func openIOSTerminal(_ string, _, _ uint16) (io.ReadWriteCloser, func(cols, rows uint16) error, error) {
	return nil, nil, errors.New("embedded Linux was not compiled into this iOS build")
}
