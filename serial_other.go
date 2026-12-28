//go:build !darwin

package main

import (
	"fmt"
	"io"
)

func openSerial(path string, baud int) (io.ReadWriteCloser, error) {
	return nil, fmt.Errorf("serial is only wired up on macOS for now; use -port tcp:host:port with `morphpad sim`")
}
