//go:build unix

package connector

import (
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func watchStatus(stop <-chan struct{}, stderr io.Writer, line func() string) {
	if stderr == nil {
		return
	}
	tick := time.NewTicker(statusPeriod)
	defer tick.Stop()
	usr1 := make(chan os.Signal, 1)
	signal.Notify(usr1, syscall.SIGUSR1)
	defer signal.Stop(usr1)

	write := func() { _, _ = io.WriteString(stderr, line()) }
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			write()
		case <-usr1:
			write()
		}
	}
}
