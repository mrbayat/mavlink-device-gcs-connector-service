package connector

import "fmt"

// Stats is a concurrent-safe snapshot of connector counters.
type Stats struct {
	ToDevice   uint64
	ToLocal    uint64
	Dropped    uint64
	Sessions   uint64
	Reconnects uint64
}

// Stats returns frames, drops, SESSION_OK count, and reconnects.
func (c *Connector) Stats() Stats {
	return Stats{
		ToDevice:   c.toDevice.Load(),
		ToLocal:    c.toLocal.Load(),
		Dropped:    c.dropped.Load(),
		Sessions:   c.sessions.Load(),
		Reconnects: c.reconnects.Load(),
	}
}

// FormatStatus renders the operator status line.
func FormatStatus(s Stats) string {
	return fmt.Sprintf("event=status service=connector to_device=%d to_local=%d dropped=%d sessions=%d reconnects=%d\n",
		s.ToDevice, s.ToLocal, s.Dropped, s.Sessions, s.Reconnects)
}

func (c *Connector) addToDevice()  { c.toDevice.Add(1) }
func (c *Connector) addToLocal()   { c.toLocal.Add(1) }
func (c *Connector) addDrop()      { c.dropped.Add(1) }
func (c *Connector) addSessionOK() { c.sessions.Add(1) }
func (c *Connector) addReconnect() { c.reconnects.Add(1) }
