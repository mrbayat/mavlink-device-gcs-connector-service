package main

import "testing"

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
