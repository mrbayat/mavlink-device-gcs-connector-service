package connector

import (
	"bytes"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestListenLANAddressesOK(t *testing.T) {
	for _, listen := range []string{"0.0.0.0:5760", "192.168.1.10:5760"} {
		f, err := parse([]byte(validYAML(t, map[string]string{"listen": listen})))
		if err != nil {
			t.Fatalf("listen %s: %v", listen, err)
		}
		if f.Listen != listen {
			t.Fatalf("listen = %s", f.Listen)
		}
	}
}

func TestMissingFieldsRejected(t *testing.T) {
	mustReject(t, `
router: 127.0.0.1:5761
server_name: router.local
ca_file: ca.pem
cert_file: client.pem
key_file: client.key
id: gcs-a
listen: 127.0.0.1:5760
`)
}

func TestEmptyIDRejected(t *testing.T) {
	mustReject(t, validYAML(t, map[string]string{"id": ""}))
}

func TestIDTooLongRejected(t *testing.T) {
	mustReject(t, validYAML(t, map[string]string{"id": strings.Repeat("a", 65)}))
}

func TestDeviceTooLongRejected(t *testing.T) {
	mustReject(t, validYAML(t, map[string]string{"device": strings.Repeat("b", 65)}))
}

func TestIDInvalidUTF8Rejected(t *testing.T) {
	raw := []byte(validYAML(t, nil))
	raw = bytes.Replace(raw, []byte("id: gcs-a"), []byte("id: \xff"), 1)
	_, err := parse(raw)
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v", err)
	}
}

func TestRouterNotHostPortRejected(t *testing.T) {
	mustReject(t, validYAML(t, map[string]string{"router": "not-a-host"}))
}

func TestListenLoopbackOK(t *testing.T) {
	for _, listen := range []string{"127.0.0.1:5760", "localhost:5760", "[::1]:5760"} {
		f, err := parse([]byte(validYAML(t, map[string]string{"listen": listen})))
		if err != nil {
			t.Fatalf("listen %s: %v", listen, err)
		}
		if f.Listen != listen {
			t.Fatalf("listen = %s", f.Listen)
		}
	}
}

func TestExampleConfigShape(t *testing.T) {
	f, err := Load(filepath.Join("..", "..", "configs", "connector.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Router == "" || f.ID != "gcs-a" || f.Device != "device-a" || f.Listen == "" {
		t.Fatalf("example = %+v", f)
	}
}

func TestRelativeCertPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "connector.yaml")
	if err := os.WriteFile(path, []byte(validYAML(t, nil)), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.CAFile != filepath.Join(dir, "ca.pem") || f.CertFile != filepath.Join(dir, "client.pem") || f.KeyFile != filepath.Join(dir, "client.key") {
		t.Fatalf("paths = %+v", f)
	}
}

func TestBrokenYAML(t *testing.T) {
	mustReject(t, "not: [ yaml")
}

func TestRunInvalidDoesNotListen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	raw := `
router: 127.0.0.1:5761
server_name: router.local
ca_file: ca.pem
cert_file: client.pem
key_file: client.key
id: gcs-a
listen: 127.0.0.1:18761
`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run(path, ioDiscard()); code != 1 {
		t.Fatalf("code = %d", code)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:18761")
	if err != nil {
		t.Fatalf("listen taken: %v", err)
	}
	_ = ln.Close()
}

func TestLoadTLSLeavesVerifyOn(t *testing.T) {
	e := setupEnv(t, idRec{"gcs-a", "gcs"})
	cfg, err := LoadTLS(&File{
		CAFile:     e.caFile,
		CertFile:   filepath.Join(e.dir, "gcs-a", "client.pem"),
		KeyFile:    filepath.Join(e.dir, "gcs-a", "client.key"),
		ServerName: serverDNS,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InsecureSkipVerify || cfg.MinVersion < tls.VersionTLS12 || cfg.ServerName != serverDNS {
		t.Fatalf("tls = %+v", cfg)
	}
}

func validYAML(t *testing.T, override map[string]string) string {
	t.Helper()
	vals := map[string]string{
		"router":      "127.0.0.1:5761",
		"server_name": "router.local",
		"ca_file":     "ca.pem",
		"cert_file":   "client.pem",
		"key_file":    "client.key",
		"id":          "gcs-a",
		"device":      "device-a",
		"listen":      "127.0.0.1:5760",
	}
	for k, v := range override {
		vals[k] = v
	}
	var b strings.Builder
	for _, k := range []string{"router", "server_name", "ca_file", "cert_file", "key_file", "id", "device", "listen"} {
		if vals[k] == "" {
			continue
		}
		b.WriteString(k)
		b.WriteString(": ")
		v := vals[k]
		if strings.ContainsAny(v, "[]") {
			v = strconv.Quote(v)
		}
		b.WriteString(v)
		b.WriteByte('\n')
	}
	return b.String()
}

func mustReject(t *testing.T, raw string) {
	t.Helper()
	_, err := parse([]byte(raw))
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v", err)
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func ioDiscard() *discard { return &discard{} }
