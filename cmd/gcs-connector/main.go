package main

import (
	"flag"
	"fmt"
	"os"

	"mavlink-device-gcs-connector-service/internal/connector"
	"mavlink-device-gcs-connector-service/internal/video"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

// run is separated for unit tests.
// Existing MAVLink invocation: gcs-connector --config PATH
// Video: gcs-connector video --config PATH | gcs-connector video --check --config PATH
func run(args []string) int {
	if ParseMode(args) == "video" {
		return runVideo(args[1:])
	}
	return runConnector(args)
}

func runConnector(args []string) int {
	fs := flag.NewFlagSet("gcs-connector", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	config := fs.String("config", "", "connector YAML file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *config == "" {
		fmt.Fprintln(os.Stderr, "gcs-connector: --config is required")
		return 2
	}
	return connector.Run(*config, os.Stderr)
}

func runVideo(args []string) int {
	fs := flag.NewFlagSet("gcs-connector video", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	config := fs.String("config", video.DefaultConfigPath(), "connector-video YAML file")
	check := fs.Bool("check", false, "validate config and WHEP reachability")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *check {
		return video.Check(*config, os.Stdout, os.Stderr)
	}
	return video.Run(*config, os.Stderr)
}

// ParseMode returns "connector" or "video" for the given argv (without program name).
func ParseMode(args []string) string {
	if len(args) > 0 && args[0] == "video" {
		return "video"
	}
	return "connector"
}
