// Package logfile is a size-capped append-only log file for processes that
// have no usable stderr (Windows services).
package logfile

import (
	"os"
	"path/filepath"
	"sync"
)

// DefaultMaxBytes is the size at which the file is rotated to "<path>.1".
const DefaultMaxBytes int64 = 5 << 20

// Writer appends to one file and keeps at most one previous generation.
type Writer struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// Open appends to path, creating its directory and the file when missing.
func Open(path string, maxBytes int64) (*Writer, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	w := &Writer{path: path, max: maxBytes}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.f, w.size = f, st.Size()
	return nil
}

// Write appends p. A write that would pass the cap rotates first. If rotation
// fails the line is still written to the current file: losing the cap is
// better than losing the log.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(p)) > w.max {
		w.rotate()
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// rotate must close before renaming: Windows cannot rename an open file.
func (w *Writer) rotate() {
	old := w.f
	_ = old.Close()
	if err := os.Rename(w.path, w.path+".1"); err != nil {
		if f, openErr := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640); openErr == nil {
			w.f = f
		}
		return
	}
	if err := w.open(); err != nil {
		// Path became unusable; keep the handle state consistent for Write.
		w.f = nil
	}
}

// Close closes the file. Further writes fail with os.ErrClosed.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
