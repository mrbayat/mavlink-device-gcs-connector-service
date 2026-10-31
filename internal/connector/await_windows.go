//go:build windows

package connector

import (
	"fmt"
	"io"

	"golang.org/x/sys/windows/svc"
)

const windowsServiceName = "mavlink-device-gcs-connector"

func awaitStop(stderr io.Writer, c *Connector) int {
	isService, err := svc.IsWindowsService()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if !isService {
		return runUntilSignal(stderr, c)
	}
	if err := svc.Run(windowsServiceName, &windowsService{c: c, stderr: stderr}); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

type windowsService struct {
	c      *Connector
	stderr io.Writer
}

func (s *windowsService) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	done := make(chan struct{})
	go watchStatus(done, s.stderr, func() string { return FormatStatus(s.c.Stats()) })

	changes <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		req := <-r
		switch req.Cmd {
		case svc.Stop, svc.Shutdown:
			close(done)
			changes <- svc.Status{State: svc.StopPending}
			return false, 0
		default: // Interrogate and any other command
			changes <- req.CurrentStatus
		}
	}
}
