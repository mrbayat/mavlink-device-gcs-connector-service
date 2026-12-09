package video

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestValidatePath(t *testing.T) {
	if err := ValidatePath("dm/pi01/cam0"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "foo/bar", "dm//cam0", "publish:dm/a/cam0"} {
		if err := ValidatePath(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "video.yaml")
	content := []byte(`
video:
  auth:
    mode: none
  whep_base_url: "http://192.168.1.120:8889"
  path: "dm/pi01/cam0"
`)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.OutputHost != "127.0.0.1" || f.OutputPort != 5600 || f.PayloadType != 96 {
		t.Fatalf("%+v", f)
	}
	if f.NoMediaTimeout != 3*time.Second || f.WHEPURL() != "http://192.168.1.120:8889/dm/pi01/cam0/whep" {
		t.Fatalf("%+v", f)
	}
	if !f.OutputIsLoopback() {
		t.Fatal("expected loopback")
	}
	if f.Auth.Mode != AuthModeNone {
		t.Fatalf("auth.mode=%s", f.Auth.Mode)
	}
	if f.ReorderWindow != defaultReorderWindow || f.ReorderMaxPackets != defaultReorderMaxPackets {
		t.Fatalf("reorder defaults window=%s max=%d", f.ReorderWindow, f.ReorderMaxPackets)
	}
}

func TestInstallVideoYAMLWindowsPathsSingleQuoted(t *testing.T) {
	// Same shape as packaging/install-video.ps1 (single-quoted Windows paths).
	// Unmarshal only: token mode would also require the files to exist on disk.
	content := []byte(`
video:
  enabled: true
  whep_base_url: "https://mavlink.router.oracium.ir:8889"
  path: "dm/gcs-staging/cam0"
  auth:
    mode: token
    token_url: "https://mavlink.router.oracium.ir:8443/v1/token"
    server_name: "mavlink.router.oracium.ir"
    ca_file: 'C:\ProgramData\mavlink-device-gcs-connector\1000\certs\ca.pem'
    cert_file: 'C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.pem'
    key_file: 'C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.key'
    timeout: 5s
  output:
    host: "127.0.0.1"
    port: 5600
    payload_type: 96
    reorder_window: 300ms
    reorder_max_packets: 512
`)
	var doc rawFile
	if err := yaml.Unmarshal(content, &doc); err != nil {
		t.Fatal(err)
	}
	want := `C:\ProgramData\mavlink-device-gcs-connector\1000\certs\ca.pem`
	if doc.Video.Auth.CAFile != want {
		t.Fatalf("ca_file=%q", doc.Video.Auth.CAFile)
	}
	if doc.Video.Auth.CertFile != `C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.pem` {
		t.Fatalf("cert_file=%q", doc.Video.Auth.CertFile)
	}
	if doc.Video.Output.ReorderWindow != "300ms" {
		t.Fatalf("reorder_window=%q", doc.Video.Output.ReorderWindow)
	}
	if doc.Video.Auth.KeyFile != `C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.key` {
		t.Fatalf("key_file=%q", doc.Video.Auth.KeyFile)
	}
}

func TestLoadReorderWindowZero(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "video.yaml")
	content := []byte(`
video:
  auth:
    mode: none
  whep_base_url: "http://127.0.0.1:8889"
  path: "dm/pi01/cam0"
  output:
    reorder_window: 0s
    reorder_max_packets: 256
`)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.ReorderWindow != 0 || f.ReorderMaxPackets != 256 {
		t.Fatalf("%+v", f)
	}
}

func TestAuthDefaultRequiresTokenURL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "video.yaml")
	_ = os.WriteFile(path, []byte(`
video:
  whep_base_url: "http://127.0.0.1:8889"
  path: "dm/pi01/cam0"
`), 0o644)
	if _, err := Load(path); err == nil {
		t.Fatal("default token mode without token_url must fail")
	}
}

func TestLoadRejectsBadURL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v.yaml")
	_ = os.WriteFile(path, []byte("video:\n  whep_base_url: not-a-url\n  path: dm/a/cam0\n"), 0o644)
	if _, err := Load(path); err == nil {
		t.Fatal("expected error")
	}
}
