package probe

import (
	"github.com/bluenviron/gomavlib/v3/pkg/dialects/ardupilotmega"
)

// GCSHeartbeat builds the outbound HEARTBEAT the probe must emit as a GCS
// (MAV_TYPE_GCS). Callers send it immediately at startup and rely on gomavlib's
// 1 Hz HeartbeatPeriod for the rest.
func GCSHeartbeat() *ardupilotmega.MessageHeartbeat {
	return &ardupilotmega.MessageHeartbeat{
		Type:           ardupilotmega.MAV_TYPE_GCS,
		Autopilot:      ardupilotmega.MAV_AUTOPILOT_INVALID,
		BaseMode:       0,
		CustomMode:     0,
		SystemStatus:   ardupilotmega.MAV_STATE_ACTIVE,
		MavlinkVersion: 3,
	}
}
