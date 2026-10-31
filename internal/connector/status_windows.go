//go:build windows

package connector

import (
	"io"
	"time"
)

func watchStatus(stop <-chan struct{}, stderr io.Writer, line func() string) {
	if stderr == nil {
		return
	}
	tick := time.NewTicker(statusPeriod)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			_, _ = io.WriteString(stderr, line())
		}
	}
}
