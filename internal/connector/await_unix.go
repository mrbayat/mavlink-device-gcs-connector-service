//go:build !windows

package connector

import "io"

func awaitStop(stderr io.Writer, c *Connector) int {
	return runUntilSignal(stderr, c)
}
