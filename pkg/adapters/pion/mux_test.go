package pion

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestSinglePort(t *testing.T) {
	if _, _, err := Listen(":0", "bad"); err == nil {
		t.Fatal("IP")
	}
	if _, _, err := Listen("bad", ""); err == nil {
		t.Fatal("address")
	}
	u, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	if _, _, err := Listen(u.LocalAddr().String(), ""); err == nil {
		t.Fatal("occupied port")
	}
	_, mux, err := Listen(":0", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	mux.Close()
	r, mux, err := Listen(":0", "")
	if err != nil {
		t.Fatal(err)
	}
	defer mux.Close()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	ordered := false
	retries := uint16(0)
	dc, err := pc.CreateDataChannel("input", &webrtc.DataChannelInit{Ordered: &ordered, MaxRetransmits: &retries})
	if err != nil {
		t.Fatal(err)
	}
	state, err := pc.CreateDataChannel("state", nil)
	if err != nil {
		t.Fatal(err)
	}
	answerState := make(chan byte, 1)
	state.OnOpen(func() { _ = state.Send([]byte{0xff}) })
	state.OnMessage(func(m webrtc.DataChannelMessage) { answerState <- m.Data[1] })
	_, err = pc.CreateDataChannel("ignored", nil)
	if err != nil {
		t.Fatal(err)
	}
	dc.OnOpen(func() { _ = dc.SendText("ignore"); _ = dc.Send([]byte{1, 2, 3, 4, 5}) })
	sdp, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(sdp); err != nil {
		t.Fatal(err)
	}
	<-done
	received := make(chan byte, 2)
	pub, answer, err := r.Publish(t.Context(), pc.LocalDescription().SDP, func(b []byte) { received <- b[4] })
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()
	var remote webrtc.SessionDescription
	if err = json.Unmarshal([]byte(answer), &remote); err != nil {
		t.Fatal(err)
	}
	ports := map[string]bool{}
	protocols := map[string]bool{}
	for line := range strings.Lines(remote.SDP) {
		if strings.HasPrefix(line, "a=candidate:") {
			fields := strings.Fields(line)
			ports[fields[5]] = true
			protocols[strings.ToLower(fields[2])] = true
		}
	}
	if len(ports) != 1 || !protocols["udp"] || !protocols["tcp"] {
		t.Fatal(ports, protocols)
	}
	if err = pc.SetRemoteDescription(remote); err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-received:
		if v != 5 {
			t.Fatal(v)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("data channel")
	}
	deadline := time.Now().Add(2 * time.Second)
	for pub.StateRevision() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if pub.StateRevision() != 1 || !pub.SendState([]byte{0xff, 19}) {
		t.Fatal("baseline request")
	}
	select {
	case b := <-answerState:
		if b != 19 {
			t.Fatal(b)
		}
	case <-time.After(time.Second):
		t.Fatal("missing state")
	}
}
