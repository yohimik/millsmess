//go:build mme_dev && stare

package integration_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Exercise the deployed Compose game with deterministic eye samples. The
// adapter's separate relay test covers Opus and VP8 on the same transport.
func TestStaringContest(t *testing.T) {
	for _, region := range []struct{ name, env, port string }{{"us", "STARE_US_PORT", "8180"}, {"eu", "STARE_EU_PORT", "8181"}} {
		t.Run(region.name, func(t *testing.T) {
			port := os.Getenv(region.env)
			if port == "" {
				port = region.port
			}
			server := "http://127.0.0.1:" + port
			var room string
			var channels []*webrtc.DataChannel
			var first client
			var state *webrtc.DataChannel
			received := make(chan []byte, 128)
			next := func() []byte {
				t.Helper()
				select {
				case packet := <-received:
					return packet
				case <-time.After(2 * time.Second):
					t.Fatal("missing state")
					return nil
				}
			}
			for i := range 2 {
				p := guest(t, server)
				created := p.query("CreateRoom", object{"gameId": "stare", "regionId": region.name, "idempotencyKey": id(), "settings": object{"maxPlayers": 2, "maxSpectators": 0, "visibility": "public"}})
				if i == 0 {
					first = p
					room = created["roomId"].(string)
				} else if created["roomId"] != room {
					t.Fatal("not paired")
				}
				result := p.query("JoinRoom", object{"roomId": room, "role": "player", "simulationEncodings": []string{"binary"}, "idempotencyKey": id()})
				p.command(1, "Attach", object{"protocol": 1, "supported": []int{1}, "schemaHash": result["schemaHash"], "clientBuild": "test", "simulationEncodings": []string{"binary"}, "nextInputSequence": "1", "ticket": result["ticket"]})
				var ack c.AttachAck
				p.read(1, &ack)
				if ack.Type != "AttachAck" || ack.Data.TickRate != 60 || ack.Data.SimulationEncoding != "binary" || ack.Data.Lanes[0].Transport != "webrtc-datachannel" {
					t.Fatal("attach")
				}
				pc := videoPeer(t)
				updates, err := pc.CreateDataChannel("state", nil)
				check(t, err)
				updates.OnOpen(func() { _ = updates.Send([]byte{0xff}) })
				if i == 0 {
					state = updates
					updates.OnMessage(func(msg webrtc.DataChannelMessage) { received <- msg.Data })
				}
				ordered := false
				retries := uint16(0)
				dc, err := pc.CreateDataChannel("input", &webrtc.DataChannelInit{Ordered: &ordered, MaxRetransmits: &retries})
				check(t, err)
				ready := make(chan struct{})
				dc.OnOpen(func() { close(ready) })
				channels = append(channels, dc)
				offerJSON, err := json.Marshal(offer{SDP: localOffer(t, pc)})
				check(t, err)
				p.command(2, "WebRTCSignal", object{"ticket": result["ticket"], "action": "description", "description": string(offerJSON)})
				for {
					_, raw, err := p.Read(p.ctx)
					check(t, err)
					if binary.BigEndian.Uint16(raw) == 1 {
						t.Fatal("unexpected gameplay via Socket")
					}
					var signal c.WebRTCSignal
					check(t, json.Unmarshal(raw[2:], &signal))
					if signal.Data.Description == nil {
						t.Fatal("missing answer")
					}
					var answer webrtc.SessionDescription
					check(t, json.Unmarshal([]byte(*signal.Data.Description), &answer))
					check(t, pc.SetRemoteDescription(answer))
					break
				}
				select {
				case <-ready:
				case <-time.After(4 * time.Second):
					t.Fatal("input not connected")
				}
			}
			if b := next(); len(b) != 8 || b[0] != 255 || b[1] != 48 {
				t.Fatal("first snapshot", b)
			}
			check(t, state.Send([]byte{255}))
			for {
				b := next()
				if b[0] == 255 {
					if len(b) != 8 || b[2] != 48 {
						t.Fatal("incorrect resync", b)
					}
					break
				}
				if len(b) != 2 || b[0] != 1 {
					t.Fatal("unexpected roster patch", b)
				}
			}
			select {
			case b := <-received:
				t.Fatal("idle packet", b)
			case <-time.After(300 * time.Millisecond):
			}
			for seq := uint32(1); seq <= 40; seq++ {
				for i, dc := range channels {
					eyes := uint32(0x50145014)
					if seq == 3 || seq == 6 || seq == 9 {
						eyes = 0x50035003
					} else if seq == 40 && i == 0 {
						eyes = 0x50035014
					}
					check(t, dc.Send(binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, seq), eyes)))
				}
				time.Sleep(35 * time.Millisecond)
			}
			view := [7]byte{48, 48}
			started := false
			for {
				b := next()
				if len(b)%2 != 0 || b[0] == 255 {
					t.Fatal("unexpected full or malformed update", b)
				}
				for j := 0; j < len(b); j += 2 {
					if int(b[j]) >= len(view) || view[b[j]] == b[j+1] {
						t.Fatal("redundant field", b, view)
					}
					view[b[j]] = b[j+1]
				}
				if view[2] == 1 {
					started = true
				}
				if view[2]&127 >= 2 {
					break
				}
			}
			if !started || view[2] != 130 || binary.BigEndian.Uint32(view[3:]) == 0 {
				t.Fatal("wrong outcome", view)
			}
			quiet, cancel := context.WithTimeout(first.ctx, 150*time.Millisecond)
			defer cancel()
			if _, raw, err := first.Read(quiet); err == nil || quiet.Err() == nil {
				t.Fatalf("expected quiet Socket after signaling, got %d bytes: %v", len(raw), err)
			}
		})
	}
}
