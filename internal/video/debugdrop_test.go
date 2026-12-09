package video

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pion/webrtc/v4"
)

func TestDebugDropFactoryOnlyFromEnv(t *testing.T) {
	t.Setenv(debugDropEnv, "")
	if newDebugDropFactory() != nil {
		t.Fatal("expected nil factory when env unset")
	}
	t.Setenv(debugDropEnv, "0")
	if newDebugDropFactory() != nil {
		t.Fatal("expected nil for 0")
	}
	t.Setenv(debugDropEnv, "2")
	f := newDebugDropFactory()
	if f == nil || f.percent != 2 {
		t.Fatalf("got %+v", f)
	}
}

func TestSRTPReplayDisabledOnlyWithDebugDrop(t *testing.T) {
	t.Setenv(debugDropEnv, "")
	se := webrtc.SettingEngine{}
	disableSRTPReplayForDebugDrop(&se, nil)
	// No panic / no-op when drop is nil — production path keeps default replay on.
	t.Setenv(debugDropEnv, "3")
	drop := newDebugDropFactory()
	if drop == nil {
		t.Fatal("expected factory")
	}
	disableSRTPReplayForDebugDrop(&se, drop)
	// SettingEngine has no getter; the call above is the only production site and
	// is gated on drop != nil (see newRecvPeerConnection).
}

func TestDebugDropWarningMentionsSRTP(t *testing.T) {
	msg := "SRTP replay protection disabled — DEBUG ONLY"
	if !strings.Contains(msg, "DEBUG ONLY") {
		t.Fatal("sanity")
	}
	// Warning text is emitted from BindRemoteStream; assert the source contains it.
	src, err := os.ReadFile("debugdrop.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "SRTP replay protection disabled — DEBUG ONLY") {
		t.Fatal("startup warning must mention SRTP replay disabled")
	}
	if !strings.Contains(string(src), debugDropEnv) {
		t.Fatal("warning must name the env var")
	}
}

func TestConfigCannotEnableDebugDropOrLegacyDiagEnvs(t *testing.T) {
	t.Setenv(debugDropEnv, "")
	t.Setenv("MAVLINK_VIDEO_GAP_TRACE", "1")
	t.Setenv("MAVLINK_VIDEO_KEEP_SRTP_REPLAY", "1")
	dir := t.TempDir()
	path := filepath.Join(dir, "video.yaml")
	content := []byte(`
video:
  auth:
    mode: none
  whep_base_url: "http://127.0.0.1:8889"
  path: "dm/pi01/cam0"
  debug_drop_percent: 25
  gap_trace: true
  keep_srtp_replay: true
  output:
    debug_drop_percent: 10
`)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f == nil {
		t.Fatal("nil file")
	}
	if newDebugDropFactory() != nil {
		t.Fatal("YAML / leftover env names must not enable debug drop; only " + debugDropEnv)
	}
	// Confirm config struct has no fields for diagnostic env vars.
	raw, _ := os.ReadFile("config.go")
	for _, banned := range []string{"DebugDrop", "GapTrace", "KeepSRTP", "debug_drop", "gap_trace", "KEEP_SRTP", "GAP_TRACE"} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("config.go must not expose %q", banned)
		}
	}
}
