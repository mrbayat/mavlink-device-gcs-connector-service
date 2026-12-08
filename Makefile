.PHONY: binary-windows zip-windows probe probe-all test-probe test vet build build-all

binary-windows:
	./packaging/build-binary-windows.sh

zip-windows:
	./packaging/build-zip.sh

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
