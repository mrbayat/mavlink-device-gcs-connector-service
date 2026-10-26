package connector

import "testing"

func TestFormatStatus(t *testing.T) {
	got := FormatStatus(Stats{ToDevice: 1, ToLocal: 2, Dropped: 3, Sessions: 4, Reconnects: 5})
	want := "event=status service=connector to_device=1 to_local=2 dropped=3 sessions=4 reconnects=5\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
