.PHONY: binary-windows zip-windows

binary-windows:
	./packaging/build-binary-windows.sh

zip-windows:
	./packaging/build-zip.sh
