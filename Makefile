.PHONY: binary-windows zip-windows probe probe-all test-probe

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
