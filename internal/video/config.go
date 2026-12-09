package video

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ErrInvalidConfig is a video settings file that cannot be applied.
var ErrInvalidConfig = errors.New("video: invalid config")

var pathRE = regexp.MustCompile(`^dm/[A-Za-z0-9_-]{1,64}/cam[0-9]{1,2}$`)

type rawFile struct {
	Video rawVideo `yaml:"video"`
}

type rawVideo struct {
	Enabled          *bool     `yaml:"enabled"`
	WHEPBaseURL      string    `yaml:"whep_base_url"`
	Path             string    `yaml:"path"`
	Auth             rawAuth   `yaml:"auth"`
	Output           rawOutput `yaml:"output"`
	NoMediaTimeout   string    `yaml:"no_media_timeout"`
	StatusInterval   string    `yaml:"status_interval"`
	ICEGatherTimeout string    `yaml:"ice_gather_timeout"`
}

type rawOutput struct {
	Host              string `yaml:"host"`
	Port              int    `yaml:"port"`
	PayloadType       int    `yaml:"payload_type"`
	ReorderWindow     string `yaml:"reorder_window"`
	ReorderMaxPackets int    `yaml:"reorder_max_packets"`
}

// File is validated connector-video configuration.
type File struct {
	Path             string
	Enabled          bool
	WHEPBaseURL      string
	StreamPath       string
	OutputHost        string
	OutputPort        int
	PayloadType       uint8
	ReorderWindow     time.Duration
	ReorderMaxPackets int
	NoMediaTimeout    time.Duration
	StatusInterval    time.Duration
	ICEGatherTimeout  time.Duration
	Auth              AuthConfig
}

// Load reads and validates a connector-video YAML file.
func Load(path string) (*File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, err := parse(raw)
	if err != nil {
		return nil, err
	}
	f.Path = path
	return f, nil
}

func parse(raw []byte) (*File, error) {
	var doc rawFile
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	return validate(doc.Video)
}

func validate(in rawVideo) (*File, error) {
	f := &File{
		Enabled:           true,
		OutputHost:        "127.0.0.1",
		OutputPort:        5600,
		PayloadType:       96,
		ReorderWindow:     defaultReorderWindow,
		ReorderMaxPackets: defaultReorderMaxPackets,
		NoMediaTimeout:    3 * time.Second,
		StatusInterval:    10 * time.Second,
		ICEGatherTimeout:  5 * time.Second,
	}
	if in.Enabled != nil {
		f.Enabled = *in.Enabled
	}
	f.WHEPBaseURL = strings.TrimRight(strings.TrimSpace(in.WHEPBaseURL), "/")
	f.StreamPath = strings.Trim(strings.TrimSpace(in.Path), "/")
	if h := strings.TrimSpace(in.Output.Host); h != "" {
		f.OutputHost = h
	}
	if in.Output.Port > 0 {
		f.OutputPort = in.Output.Port
	}
	if in.Output.PayloadType > 0 {
		if in.Output.PayloadType > 127 {
			return nil, fmt.Errorf("%w: output.payload_type out of range", ErrInvalidConfig)
		}
		f.PayloadType = uint8(in.Output.PayloadType)
	}
	if in.Output.ReorderMaxPackets > 0 {
		f.ReorderMaxPackets = in.Output.ReorderMaxPackets
	}
	if in.Output.ReorderWindow != "" {
		d, err := time.ParseDuration(in.Output.ReorderWindow)
		if err != nil || d < 0 || d > maxReorderWindow {
			return nil, fmt.Errorf("%w: output.reorder_window must be 0–%s", ErrInvalidConfig, maxReorderWindow)
		}
		f.ReorderWindow = d
	}

	var err error
	if f.NoMediaTimeout, err = optionalPositiveDuration(in.NoMediaTimeout, "no_media_timeout", f.NoMediaTimeout); err != nil {
		return nil, err
	}
	if f.StatusInterval, err = optionalPositiveDuration(in.StatusInterval, "status_interval", f.StatusInterval); err != nil {
		return nil, err
	}
	if f.ICEGatherTimeout, err = optionalPositiveDuration(in.ICEGatherTimeout, "ice_gather_timeout", f.ICEGatherTimeout); err != nil {
		return nil, err
	}

	if f.WHEPBaseURL == "" {
		return nil, fmt.Errorf("%w: whep_base_url required", ErrInvalidConfig)
	}
	u, err := url.Parse(f.WHEPBaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: whep_base_url must be http(s)://host[:port]", ErrInvalidConfig)
	}
	if err := ValidatePath(f.StreamPath); err != nil {
		return nil, err
	}
	if f.OutputPort <= 0 || f.OutputPort > 65535 {
		return nil, fmt.Errorf("%w: output.port", ErrInvalidConfig)
	}
	auth, err := resolveAuth(in.Auth)
	if err != nil {
		return nil, err
	}
	f.Auth = auth
	return f, nil
}

func optionalPositiveDuration(raw, name string, def time.Duration) (time.Duration, error) {
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %s", ErrInvalidConfig, name)
	}
	return d, nil
}

// ValidatePath checks ARCHITECTURE path naming.
func ValidatePath(path string) error {
	if !pathRE.MatchString(path) {
		return fmt.Errorf("%w: path must match dm/<id>/camN", ErrInvalidConfig)
	}
	return nil
}

// WHEPURL is POST target for the stream.
func (f *File) WHEPURL() string {
	return f.WHEPBaseURL + "/" + f.StreamPath + "/whep"
}

// OutputAddr is host:port for UDP RTP.
func (f *File) OutputAddr() string {
	return net.JoinHostPort(f.OutputHost, fmt.Sprintf("%d", f.OutputPort))
}

// OutputIsLoopback reports whether the configured host is loopback.
func (f *File) OutputIsLoopback() bool {
	if ip := net.ParseIP(f.OutputHost); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(f.OutputHost, "localhost")
}
