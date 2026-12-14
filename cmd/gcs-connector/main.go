package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"mavlink-device-gcs-connector-service/internal/connector"
	"mavlink-device-gcs-connector-service/internal/logfile"
	"mavlink-device-gcs-connector-service/internal/video"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is separated for unit tests.
// MAVLink:  gcs-connector --config PATH [--log FILE]
// Video:    gcs-connector video --config PATH [--log FILE]
//
//	gcs-connector video --check --config PATH
//
// Inspect:  gcs-connector inspect --config PATH [--certs [--ca F --cert F --key F]]
func run(args []string, stdout, stderr io.Writer) int {
	switch ParseMode(args) {
	case "video":
		return runVideo(args[1:], stdout, stderr)
	case "inspect":
		return runInspect(args[1:], stdout, stderr)
	}
	return runConnector(args, stderr)
}

func runConnector(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("gcs-connector", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", "", "connector YAML file")
	logPath := fs.String("log", "", "append events to this file instead of stderr (Windows service)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *config == "" {
		fmt.Fprintln(stderr, "gcs-connector: --config is required")
		return 2
	}
	out, closeLog, err := eventWriter(*logPath, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "gcs-connector: log file: %v\n", err)
		return 1
	}
	defer closeLog()
	return connector.Run(*config, out)
}

func runVideo(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gcs-connector video", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", video.DefaultConfigPath(), "connector-video YAML file")
	check := fs.Bool("check", false, "validate config and WHEP reachability")
	logPath := fs.String("log", "", "append events to this file instead of stderr (Windows service)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *check {
		return video.Check(*config, stdout, stderr)
	}
	out, closeLog, err := eventWriter(*logPath, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "gcs-connector video: log file: %v\n", err)
		return 1
	}
	defer closeLog()
	return video.Run(*config, out)
}

func runInspect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gcs-connector inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", "", "connector YAML file")
	certs := fs.Bool("certs", false, "also verify the key pair, certificate dates and CN against id")
	ca := fs.String("ca", "", "verify this CA file instead of ca_file from the config")
	cert := fs.String("cert", "", "verify this certificate instead of cert_file from the config")
	key := fs.String("key", "", "verify this key instead of key_file from the config")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *config == "" {
		fmt.Fprintln(stderr, "gcs-connector inspect: --config is required")
		return 2
	}
	if !*certs && (*ca != "" || *cert != "" || *key != "") {
		fmt.Fprintln(stderr, "gcs-connector inspect: --ca/--cert/--key need --certs")
		return 2
	}
	return connector.Inspect(*config, connector.InspectOptions{
		VerifyIdentity: *certs,
		CAFile:         *ca,
		CertFile:       *cert,
		KeyFile:        *key,
	}, stdout, stderr)
}

// eventWriter returns where run-time events go. Without a path that is stderr,
// exactly as before; a Windows service has no stderr, so it passes --log.
func eventWriter(path string, stderr io.Writer) (io.Writer, func(), error) {
	if path == "" {
		return stderr, func() {}, nil
	}
	w, err := logfile.Open(path, logfile.DefaultMaxBytes)
	if err != nil {
		return nil, nil, err
	}
	return w, func() { _ = w.Close() }, nil
}

// ParseMode returns "connector", "video" or "inspect" for the given argv
// (without program name). Anything that is not a known subcommand is the
// MAVLink connector, so existing invocations keep their meaning.
func ParseMode(args []string) string {
	if len(args) > 0 {
		switch args[0] {
		case "video", "inspect":
			return args[0]
		}
	}
	return "connector"
}
