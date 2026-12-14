package connector

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// InspectOptions selects what Inspect verifies beyond parsing the file.
type InspectOptions struct {
	// VerifyIdentity loads the key pair and CA and checks them against the config.
	VerifyIdentity bool
	// CAFile, CertFile and KeyFile, when set, are verified instead of the paths
	// in the config. Installers use this to check a package before its files
	// are copied to the paths the config names.
	CAFile, CertFile, KeyFile string
}

// Inspect prints the validated settings as key=value lines on stdout and,
// when asked, verifies the mTLS identity. It is the single parser installers
// rely on, so they never interpret the YAML themselves.
// Failures are "FAIL <what>: <why>" lines on stderr and a non-zero result.
func Inspect(path string, opt InspectOptions, stdout, stderr io.Writer) int {
	return inspect(path, opt, stdout, stderr, time.Now())
}

func inspect(path string, opt InspectOptions, stdout, stderr io.Writer, now time.Time) int {
	f, err := Load(path)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL config: %v\n", err)
		return 1
	}
	fields := []struct{ key, val string }{
		{"id", f.ID},
		{"device", f.Device},
		{"router", f.Router},
		{"server_name", f.ServerName},
		{"listen", f.Listen},
		{"ca_file", f.CAFile},
		{"cert_file", f.CertFile},
		{"key_file", f.KeyFile},
	}
	for _, kv := range fields {
		if strings.ContainsAny(kv.val, "\r\n") {
			fmt.Fprintf(stderr, "FAIL config: %s must be a single line\n", kv.key)
			return 1
		}
	}
	for _, kv := range fields {
		fmt.Fprintf(stdout, "%s=%s\n", kv.key, kv.val)
	}
	if !opt.VerifyIdentity {
		return 0
	}

	check := *f
	if opt.CAFile != "" {
		check.CAFile = opt.CAFile
	}
	if opt.CertFile != "" {
		check.CertFile = opt.CertFile
	}
	if opt.KeyFile != "" {
		check.KeyFile = opt.KeyFile
	}
	tlsCfg, err := LoadTLS(&check)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL keypair: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "OK keypair\n")

	leaf, err := x509.ParseCertificate(tlsCfg.Certificates[0].Certificate[0])
	if err != nil {
		fmt.Fprintf(stderr, "FAIL client cert: %v\n", err)
		return 1
	}
	if err := validAt(leaf, now); err != nil {
		fmt.Fprintf(stderr, "FAIL client cert: %v\n", err)
		return 1
	}
	if leaf.Subject.CommonName != f.ID {
		fmt.Fprintf(stderr, "FAIL cn: client certificate CN %q does not match id %q\n", leaf.Subject.CommonName, f.ID)
		return 1
	}
	fmt.Fprintf(stdout, "OK client cert CN matches id, valid until %s\n", leaf.NotAfter.UTC().Format(time.RFC3339))

	cas, err := readCertificates(check.CAFile)
	if err != nil {
		fmt.Fprintf(stderr, "FAIL ca cert: %v\n", err)
		return 1
	}
	for _, ca := range cas {
		if err := validAt(ca, now); err != nil {
			fmt.Fprintf(stderr, "FAIL ca cert: %v\n", err)
			return 1
		}
	}
	fmt.Fprintf(stdout, "OK ca cert\n")
	fmt.Fprintf(stdout, "INSPECT: PASS\n")
	return 0
}

func validAt(c *x509.Certificate, now time.Time) error {
	if now.Before(c.NotBefore) {
		return fmt.Errorf("not valid before %s", c.NotBefore.UTC().Format(time.RFC3339))
	}
	if now.After(c.NotAfter) {
		return fmt.Errorf("expired at %s", c.NotAfter.UTC().Format(time.RFC3339))
	}
	return nil
}

func readCertificates(path string) ([]*x509.Certificate, error) {
	rest, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []*x509.Certificate
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no certificate in %s", path)
	}
	return out, nil
}
