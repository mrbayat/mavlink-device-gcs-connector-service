package main

import (
	"flag"
	"fmt"
	"os"

	"mavlink-device-gcs-connector-service/internal/connector"
)

func main() {
	config := flag.String("config", "", "connector YAML file")
	flag.Parse()
	if *config == "" {
		fmt.Fprintln(os.Stderr, "gcs-connector: --config is required")
		os.Exit(2)
	}
	os.Exit(connector.Run(*config, os.Stderr))
}
