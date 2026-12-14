package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseModeUnchangedForMAVLink(t *testing.T) {
	cases := [][]string{
		{"--config", "c.yaml"},
		{"--config=c.yaml"},
		{},
		{"--help"},
	}
	for _, args := range cases {
		if ParseMode(args) != "connector" {
			t.Fatalf("args=%v got %q", args, ParseMode(args))
		}
	}
}

func TestParseModeVideo(t *testing.T) {
	if ParseMode([]string{"video", "--config", "v.yaml"}) != "video" {
		t.Fatal("expected video")
	}
	if ParseMode([]string{"video", "--check"}) != "video" {
		t.Fatal("expected video")
	}
}

func TestParseModeInspect(t *testing.T) {
	if ParseMode([]string{"inspect", "--config", "c.yaml"}) != "inspect" {
		t.Fatal("expected inspect")
	}
}

func TestConnectorWithoutConfigIsUsageError(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut); code != 2 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errOut.String(), "--config is required") {
		t.Fatalf("stderr=%q", errOut.String())
	}
}

func TestInspectUsageErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"inspect"}, &out, &errOut); code != 2 {
		t.Fatalf("missing config: code=%d", code)
	}
	errOut.Reset()
	if code := run([]string{"inspect", "--config", "c.yaml", "--ca", "x"}, &out, &errOut); code != 2 {
		t.Fatalf("override without --certs: code=%d", code)
	}
	if !strings.Contains(errOut.String(), "need --certs") {
		t.Fatalf("stderr=%q", errOut.String())
	}
}

func TestInspectMissingFileFailsWithFAILLine(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"inspect", "--config", filepath.Join(t.TempDir(), "none.yaml")}, &out, &errOut)
	if code != 1 || !strings.HasPrefix(errOut.String(), "FAIL config:") || out.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
}

// A service started with --log must report an unusable config in that file,
// because nothing reads a service's stderr.
func TestLogFlagReceivesConnectorStartupError(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "logs", "connector.log")
	var out, errOut bytes.Buffer
	code := run([]string{"--config", filepath.Join(dir, "none.yaml"), "--log", logPath}, &out, &errOut)
	if code != 1 {
		t.Fatalf("code=%d", code)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("log file not written: %v", err)
	}
	if len(raw) == 0 || errOut.Len() != 0 {
		t.Fatalf("log=%q stderr=%q", raw, errOut.String())
	}
}

func TestLogFlagReceivesVideoStartupError(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "video.log")
	var out, errOut bytes.Buffer
	code := run([]string{"video", "--config", filepath.Join(dir, "none.yaml"), "--log", logPath}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code=%d", code)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil || !strings.HasPrefix(string(raw), "video config:") {
		t.Fatalf("log=%q err=%v", raw, err)
	}
}

func TestUnusableLogPathIsReportedOnStderr(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := run([]string{"--config", "c.yaml", "--log", filepath.Join(blocker, "x.log")}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "log file:") {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
}
