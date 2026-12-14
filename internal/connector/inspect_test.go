package connector

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type identity struct {
	dir                   string
	ca, cert, key, config string
	notAfter              time.Time
}

// newIdentity writes a CA, a client certificate with the given CN and a
// connector.yaml whose cert paths point at files that do not exist, the way
// a connection package looks before it is installed.
func newIdentity(t *testing.T, cn, id string, notBefore, notAfter time.Time) identity {
	t.Helper()
	dir := t.TempDir()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	id0 := identity{
		dir:      dir,
		ca:       filepath.Join(dir, "ca.pem"),
		cert:     filepath.Join(dir, "client.pem"),
		key:      filepath.Join(dir, "client.key"),
		config:   filepath.Join(dir, "connector.yaml"),
		notAfter: notAfter,
	}
	writePEM(t, id0.ca, "CERTIFICATE", caDER)
	writePEM(t, id0.cert, "CERTIFICATE", der)
	writePEM(t, id0.key, "PRIVATE KEY", keyDER)
	yaml := strings.Join([]string{
		"router: router.example:8086",
		"server_name: router.example",
		`ca_file: 'C:\ProgramData\mavlink-device-gcs-connector\1000\certs\ca.pem'`,
		`cert_file: 'C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.pem'`,
		`key_file: 'C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.key'`,
		"id: " + id,
		"device: device-a",
		"listen: 127.0.0.1:5760",
		"identifier:",
		"  gcs: 1000",
		"  dm_link: 2000",
		"",
	}, "\n")
	if err := os.WriteFile(id0.config, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return id0
}

func writePEM(t *testing.T, path, typ string, der []byte) {
	t.Helper()
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (i identity) opts() InspectOptions {
	return InspectOptions{VerifyIdentity: true, CAFile: i.ca, CertFile: i.cert, KeyFile: i.key}
}

func runInspect(t *testing.T, path string, opt InspectOptions, now time.Time) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := inspect(path, opt, &out, &errOut, now)
	return code, out.String(), errOut.String()
}

func valid(t *testing.T) identity {
	return newIdentity(t, "gcs-a", "gcs-a", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
}

func TestInspectPrintsFieldsWithoutTouchingCerts(t *testing.T) {
	id := valid(t)
	code, out, errOut := runInspect(t, id.config, InspectOptions{}, time.Now())
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	want := []string{
		"id=gcs-a",
		"device=device-a",
		"router=router.example:8086",
		"server_name=router.example",
		"listen=127.0.0.1:5760",
		`ca_file=C:\ProgramData\mavlink-device-gcs-connector\1000\certs\ca.pem`,
		`cert_file=C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.pem`,
		`key_file=C:\ProgramData\mavlink-device-gcs-connector\1000\certs\client.key`,
	}
	got := strings.Split(strings.TrimSpace(out), "\n")
	// On non-Windows hosts the Windows paths are not absolute and get joined
	// with the config directory; compare by suffix so the test is portable.
	if len(got) != len(want) {
		t.Fatalf("lines=%d want %d:\n%s", len(got), len(want), out)
	}
	for n, w := range want {
		k, v, _ := strings.Cut(w, "=")
		gk, gv, _ := strings.Cut(got[n], "=")
		if gk != k || !strings.HasSuffix(gv, v) {
			t.Fatalf("line %d: got %q want key %q suffix %q", n, got[n], k, v)
		}
	}
	if strings.Contains(out, "INSPECT: PASS") {
		t.Fatal("PASS must only be printed after identity verification")
	}
}

func TestInspectVerifiesPackageIdentity(t *testing.T) {
	id := valid(t)
	code, out, errOut := runInspect(t, id.config, id.opts(), time.Now())
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{"OK keypair", "OK client cert CN matches id", "OK ca cert", "INSPECT: PASS"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestInspectWithoutOverridesUsesConfigPaths(t *testing.T) {
	id := valid(t)
	// Config paths do not exist, so verification without overrides must fail.
	code, _, errOut := runInspect(t, id.config, InspectOptions{VerifyIdentity: true}, time.Now())
	if code == 0 || !strings.HasPrefix(errOut, "FAIL keypair:") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestInspectRejectsKeyOfAnotherCertificate(t *testing.T) {
	id := valid(t)
	other := valid(t)
	opt := id.opts()
	opt.KeyFile = other.key
	code, out, errOut := runInspect(t, id.config, opt, time.Now())
	if code == 0 || !strings.HasPrefix(errOut, "FAIL keypair:") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, "INSPECT: PASS") {
		t.Fatal("PASS printed for mismatched key")
	}
}

func TestInspectRejectsCNThatIsNotTheID(t *testing.T) {
	id := newIdentity(t, "someone-else", "gcs-a", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	code, _, errOut := runInspect(t, id.config, id.opts(), time.Now())
	if code == 0 || !strings.HasPrefix(errOut, "FAIL cn:") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestInspectRejectsExpiredAndNotYetValidCertificates(t *testing.T) {
	id := valid(t)
	if code, _, errOut := runInspect(t, id.config, id.opts(), id.notAfter.Add(time.Minute)); code == 0 || !strings.HasPrefix(errOut, "FAIL client cert: expired") {
		t.Fatalf("expired: code=%d stderr=%q", code, errOut)
	}
	if code, _, errOut := runInspect(t, id.config, id.opts(), time.Now().Add(-2*time.Hour)); code == 0 || !strings.HasPrefix(errOut, "FAIL client cert: not valid before") {
		t.Fatalf("not yet valid: code=%d stderr=%q", code, errOut)
	}
}

func TestInspectRejectsExpiredCA(t *testing.T) {
	id := newIdentity(t, "gcs-a", "gcs-a", time.Now().Add(-time.Hour), time.Now().Add(72*time.Hour))
	// The test CA is valid for 24h; the client for 72h.
	code, _, errOut := runInspect(t, id.config, id.opts(), time.Now().Add(48*time.Hour))
	if code == 0 || !strings.HasPrefix(errOut, "FAIL ca cert: expired") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestInspectRejectsInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "connector.yaml")
	if err := os.WriteFile(path, []byte("router: nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInspect(t, path, InspectOptions{}, time.Now())
	if code == 0 || !strings.HasPrefix(errOut, "FAIL config:") || out != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if code, _, errOut := runInspect(t, filepath.Join(dir, "missing.yaml"), InspectOptions{}, time.Now()); code == 0 || !strings.HasPrefix(errOut, "FAIL config:") {
		t.Fatalf("missing file: code=%d stderr=%q", code, errOut)
	}
}

func TestInspectRejectsMultilineValues(t *testing.T) {
	id := valid(t)
	raw, err := os.ReadFile(id.config)
	if err != nil {
		t.Fatal(err)
	}
	patched := strings.Replace(string(raw), "device: device-a", "device: \"a\\nid=evil\"", 1)
	if err := os.WriteFile(id.config, []byte(patched), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInspect(t, id.config, InspectOptions{}, time.Now())
	if code == 0 || !strings.Contains(errOut, "single line") || out != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}
