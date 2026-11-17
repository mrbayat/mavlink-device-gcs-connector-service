package probe

import (
	"testing"

	"github.com/bluenviron/gomavlib/v3/pkg/dialects/ardupilotmega"
)

func TestGCSHeartbeatTypeAndFields(t *testing.T) {
	hb := GCSHeartbeat()
	if hb.Type != ardupilotmega.MAV_TYPE_GCS {
		t.Fatalf("Type=%v want MAV_TYPE_GCS", hb.Type)
	}
	if hb.Autopilot != ardupilotmega.MAV_AUTOPILOT_INVALID {
		t.Fatalf("Autopilot=%v", hb.Autopilot)
	}
	if hb.SystemStatus != ardupilotmega.MAV_STATE_ACTIVE {
		t.Fatalf("SystemStatus=%v", hb.SystemStatus)
	}
	if hb.GetID() != 0 {
		t.Fatalf("msg id=%d", hb.GetID())
	}
}
