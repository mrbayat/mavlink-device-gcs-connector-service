//go:build windows

package video

import (
	"context"
	"time"

	"golang.org/x/sys/windows/svc"
)

const (
	windowsServiceName = "mavlink-device-gcs-connector-video"
	// Service Control Manager waits about 20s for a stop; stay well inside it.
	serviceStopGrace = 10 * time.Second
)

// runUntilStop runs fn under the Service Control Manager when started as a
// Windows service, and until a console signal otherwise.
func runUntilStop(fn func(context.Context) error) error {
	isService, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !isService {
		return runUntilSignal(fn)
	}
	h := &serviceHandler{fn: fn}
	if err := svc.Run(windowsServiceName, h); err != nil {
		return err
	}
	return h.err
}

type serviceHandler struct {
	fn  func(context.Context) error
	err error
}

type superviseResult struct {
	err       error
	requested bool
}

func (h *serviceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	stop := make(chan struct{})
	stopping := false
	result := make(chan superviseResult, 1)
	go func() {
		err, requested := superviseUntil(stop, h.fn, serviceStopGrace)
		result <- superviseResult{err: err, requested: requested}
	}()

	changes <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case res := <-result:
			if res.requested {
				return false, 0
			}
			// Ended on its own: report a failure so the recovery action restarts it.
			h.err = res.err
			return false, 1
		case req := <-r:
			switch req.Cmd {
			case svc.Stop, svc.Shutdown:
				if !stopping {
					stopping = true
					changes <- svc.Status{State: svc.StopPending}
					close(stop)
				}
			default: // Interrogate and any other command
				changes <- req.CurrentStatus
			}
		}
	}
}
