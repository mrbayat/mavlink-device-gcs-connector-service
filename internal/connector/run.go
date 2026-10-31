package connector

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const statusPeriod = 10 * time.Second

// Run loads path and runs until stop (console signal or Windows Service Stop).
// An unusable initial file does not listen or dial.
func Run(path string, stderr io.Writer) int {
	f, err := Load(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	tlsCfg, err := LoadTLS(f)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	c := New(*f, tlsCfg, WithLog(stderr))
	if err := c.Start(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer c.Close()
	return awaitStop(stderr, c)
}

func runUntilSignal(stderr io.Writer, c *Connector) int {
	done := make(chan struct{})
	defer close(done)
	go watchStatus(done, stderr, func() string { return FormatStatus(c.Stats()) })

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	return 0
}

// LoadTLS builds the outbound mTLS config from a validated file.
func LoadTLS(f *File) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(f.CertFile, f.KeyFile)
	if err != nil {
		return nil, err
	}
	pem, err := os.ReadFile(f.CAFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, ErrInvalidConfig
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		RootCAs:      pool,
		ServerName:   f.ServerName,
	}, nil
}
