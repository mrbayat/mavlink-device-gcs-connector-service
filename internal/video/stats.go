package video

import (
	"fmt"

	"github.com/pion/webrtc/v4"
)

func peerMediaStats(pc *webrtc.PeerConnection) (nacks uint32, pair string) {
	if pc == nil {
		return 0, ""
	}
	var nack uint32
	cands := map[string]webrtc.ICECandidateStats{}
	var pairs []webrtc.ICECandidatePairStats
	selected := ""
	for _, st := range pc.GetStats() {
		switch v := st.(type) {
		case webrtc.InboundRTPStreamStats:
			nack += v.NACKCount
		case webrtc.ICECandidateStats:
			cands[v.ID] = v
		case webrtc.ICECandidatePairStats:
			pairs = append(pairs, v)
		case webrtc.TransportStats:
			if v.SelectedCandidatePairID != "" {
				selected = v.SelectedCandidatePairID
			}
		}
	}
	chosen := -1
	for i := range pairs {
		if selected != "" && pairs[i].ID == selected {
			chosen = i
			break
		}
	}
	if chosen < 0 {
		for i := range pairs {
			if pairs[i].Nominated && pairs[i].State == webrtc.StatsICECandidatePairStateSucceeded {
				chosen = i
				break
			}
		}
	}
	if chosen < 0 {
		return nack, ""
	}
	local := cands[pairs[chosen].LocalCandidateID]
	remote := cands[pairs[chosen].RemoteCandidateID]
	return nack, fmt.Sprintf("local=%s/%s:%d remote=%s/%s:%d",
		local.CandidateType, local.IP, local.Port,
		remote.CandidateType, remote.IP, remote.Port)
}
