package connector

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const maxNameBytes = 64

// ErrInvalidConfig is a connector settings file that cannot be applied.
var ErrInvalidConfig = errors.New("connector: invalid config")

type rawFile struct {
	Router     string `yaml:"router"`
	ServerName string `yaml:"server_name"`
	CAFile     string `yaml:"ca_file"`
	CertFile   string `yaml:"cert_file"`
	KeyFile    string `yaml:"key_file"`
	ID         string `yaml:"id"`
	Device     string `yaml:"device"`
	Listen     string `yaml:"listen"`
}

// File is a validated connector configuration.
type File struct {
	Path       string
	Router     string
	ServerName string
	CAFile     string
	CertFile   string
	KeyFile    string
	ID         string
	Device     string
	Listen     string
}

// Load reads and validates a connector YAML file.
func Load(path string) (*File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, err := parse(raw)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	f.Path = path
	f.CAFile = resolve(dir, f.CAFile)
	f.CertFile = resolve(dir, f.CertFile)
	f.KeyFile = resolve(dir, f.KeyFile)
	return f, nil
}

func parse(raw []byte) (*File, error) {
	var doc rawFile
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	if missing(doc.Router, doc.ServerName, doc.CAFile, doc.CertFile, doc.KeyFile, doc.ID, doc.Device, doc.Listen) {
		return nil, ErrInvalidConfig
	}
	if _, _, err := net.SplitHostPort(doc.Router); err != nil {
		return nil, ErrInvalidConfig
	}
	host, _, err := net.SplitHostPort(doc.Listen)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	if !loopbackHost(host) {
		return nil, ErrInvalidConfig
	}
	if !validName(doc.ID) || !validName(doc.Device) {
		return nil, ErrInvalidConfig
	}
	return &File{
		Router:     doc.Router,
		ServerName: doc.ServerName,
		CAFile:     doc.CAFile,
		CertFile:   doc.CertFile,
		KeyFile:    doc.KeyFile,
		ID:         doc.ID,
		Device:     doc.Device,
		Listen:     doc.Listen,
	}, nil
}

func missing(vals ...string) bool {
	for _, v := range vals {
		if v == "" {
			return true
		}
	}
	return false
}

func validName(s string) bool {
	n := len(s)
	return n >= 1 && n <= maxNameBytes && utf8.ValidString(s)
}

func loopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func resolve(dir, p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(dir, p)
}
