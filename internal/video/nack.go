package video

import (
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
)

// Default pion nack.GeneratorInterval is 100ms. With reorder_window 100ms that
// leaves no time for NACK → MediaMTX retransmit → recovery. 20ms allows a
// retransmission to land inside the window on LAN (<5ms RTT) and typical
// internet paths (~20–60ms RTT).
const nackGeneratorInterval = 20 * time.Millisecond

type nackCounterFactory struct {
	count *atomic.Uint64
}

func (f *nackCounterFactory) NewInterceptor(_ string) (interceptor.Interceptor, error) {
	return &nackCounter{count: f.count}, nil
}

type nackCounter struct {
	interceptor.NoOp
	count *atomic.Uint64
}

func (c *nackCounter) BindRTCPWriter(writer interceptor.RTCPWriter) interceptor.RTCPWriter {
	return interceptor.RTCPWriterFunc(func(pkts []rtcp.Packet, attr interceptor.Attributes) (int, error) {
		for _, p := range pkts {
			if _, ok := p.(*rtcp.TransportLayerNack); ok {
				c.count.Add(1)
			}
		}
		return writer.Write(pkts, attr)
	})
}

func registerVideoInterceptors(m *webrtc.MediaEngine, i *interceptor.Registry, nackSent *atomic.Uint64, drop *debugDropFactory) error {
	// Drop first so BindRemoteStream sits closest to the network: the NACK generator
	// never sees dropped packets and will request them. (Last-registered would be
	// outermost toward TrackRemote and would drop *after* the generator recorded them.)
	if drop != nil {
		i.Add(drop)
	}
	// Counter before ConfigureNack so BindRTCPWriter sits under the generator's writer.
	i.Add(&nackCounterFactory{count: nackSent})
	if err := webrtc.ConfigureNackWithOptions(m, i,
		[]nack.GeneratorOption{nack.GeneratorInterval(nackGeneratorInterval)},
	); err != nil {
		return err
	}
	if err := webrtc.ConfigureRTCPReports(i); err != nil {
		return err
	}
	if err := webrtc.ConfigureSimulcastExtensionHeaders(m); err != nil {
		return err
	}
	if err := webrtc.ConfigureStatsInterceptor(i); err != nil {
		return err
	}
	return webrtc.ConfigureTWCCSender(m, i)
}
