//go:build mme_dev && stare

package integration_test

import (
	"encoding/base64"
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
			for i := range 2 {
				p := guest(t, server)
				created := p.query("CreateRoom", object{"gameId": "stare", "regionId": region.name, "idempotencyKey": id(), "settings": object{"maxPlayers": 2, "maxSpectators": 0, "visibility": "public"}})
				if i == 0 {
					first = p
					room = created["roomId"].(string)
				} else if created["roomId"] != room {
					t.Fatal("not paired")
				}
				result := p.query("JoinRoom", object{"roomId": room, "role": "player", "simulationEncodings": []string{"json"}, "idempotencyKey": id()})
				p.command(1, "Attach", object{"protocol": 1, "supported": []int{1}, "schemaHash": result["schemaHash"], "clientBuild": "test", "simulationEncodings": []string{"json"}, "nextInputSequence": "1", "ticket": result["ticket"]})
				var ack c.AttachAck
				p.read(1, &ack)
				if ack.Type != "AttachAck" || ack.Data.TickRate != 60 {
					t.Fatal("attach")
				}
				pc := videoPeer(t)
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
						continue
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
			for seq := uint32(1); seq <= 27; seq++ {
				for i, dc := range channels {
					eyes := uint32(0x50145014)
					if seq == 3 || seq == 6 || seq == 9 || (seq == 27 && i == 0) {
						eyes = 0x50035003
					}
					check(t, dc.Send(binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, seq), eyes)))
				}
				time.Sleep(35 * time.Millisecond)
			}
			for {
				var update c.StateUpdate
				first.read(1, &update)
				data, err := base64.StdEncoding.DecodeString(string(update.Data.Payload))
				check(t, err)
				var s struct {
					Start, Finish  int64
					Reason, Winner string
					Players        []struct{ ID string }
				}
				check(t, json.Unmarshal(data, &s))
				if s.Reason == "" {
					continue
				}
				if s.Start == 0 || s.Finish <= s.Start || s.Reason != "blink" || s.Winner != s.Players[1].ID {
					t.Fatal(s)
				}
				break
			}
		})
	}
}
