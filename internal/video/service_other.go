//go:build !windows

package video

import "context"

func runUntilStop(fn func(context.Context) error) error {
	return runUntilSignal(fn)
}
