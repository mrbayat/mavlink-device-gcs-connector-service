package video

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
}

func TestLoadRejectsBadURL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v.yaml")
	_ = os.WriteFile(path, []byte("video:\n  whep_base_url: not-a-url\n  path: dm/a/cam0\n"), 0o644)
	if _, err := Load(path); err == nil {
		t.Fatal("expected error")
	}
}
