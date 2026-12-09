.PHONY: binary-windows zip-windows probe probe-all test-probe test vet build build-all \
	dist-video-gcs check-ascii test-install-video

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.0.0-dev)

binary-windows:
	./packaging/build-binary-windows.sh

zip-windows:
	./packaging/build-zip.sh

check-ascii:
	./packaging/check-ascii.sh

test-install-video: check-ascii
	python3 packaging/install-video-test.py

# Staging pack: windows/amd64 video exe + install.ps1 + docs + mavlink-probe.
dist-video-gcs: test-install-video
	mkdir -p dist/video-gcs-$(VERSION)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
		-o dist/video-gcs-$(VERSION)/mavlink-device-gcs-connector-video.exe ./cmd/gcs-connector
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
		-o dist/video-gcs-$(VERSION)/mavlink-probe.exe ./cmd/mavlink-probe
	cp packaging/install-video.ps1 packaging/MISSION-PLANNER-VIDEO.md packaging/connector-video.yaml.example \
		dist/video-gcs-$(VERSION)/
	printf '%s\n' \
		'# GCS connector video staging pack' \
		'' \
		'On a PC with the MAVLink connector already installed (elevated Admin PowerShell):' \
		'' \
		'  .\\install-video.ps1 -Check' \
		'  .\\install-video.ps1' \
		'' \
		'Defaults: reorder_window 300ms. Desktop shortcut requires UAC (Run as administrator).' \
		'No Windows service (Phase 10).' \
		> dist/video-gcs-$(VERSION)/README.md
	cd dist && zip -r video-gcs-$(VERSION).zip video-gcs-$(VERSION)
	@echo "wrote dist/video-gcs-$(VERSION).zip"

probe:
	CGO_ENABLED=0 go build -o dist/mavlink-probe ./cmd/mavlink-probe

probe-all:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o dist/mavlink-probe-darwin-arm64 ./cmd/mavlink-probe
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o dist/mavlink-probe-darwin-amd64 ./cmd/mavlink-probe
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o dist/mavlink-probe-linux-amd64 ./cmd/mavlink-probe
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o dist/mavlink-probe-linux-arm64 ./cmd/mavlink-probe
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/mavlink-probe-windows-amd64.exe ./cmd/mavlink-probe

test-probe:
	go test ./internal/probe/ -count=1

test:
	go test ./... -count=1

vet:
	go vet ./...

build:
	CGO_ENABLED=0 go build -o dist/gcs-connector ./cmd/gcs-connector

build-all:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/gcs-connector-windows-amd64.exe ./cmd/gcs-connector
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o dist/gcs-connector-darwin-arm64 ./cmd/gcs-connector
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o dist/gcs-connector-darwin-amd64 ./cmd/gcs-connector
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o dist/gcs-connector-linux-amd64 ./cmd/gcs-connector
