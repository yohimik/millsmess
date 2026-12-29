//go:build mme_dev && classroom

package integration_test

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

type pupil struct {
	control, ink   *webrtc.DataChannel
	reliable, live chan []byte
}

func connectPupil(t *testing.T, p client, room any, name string) pupil {
	t.Helper()
	result := p.query(c.MessageTypeJoinRoom, object{"roomId": room, "role": "player", "simulationEncodings": []string{"binary"}, "idempotencyKey": id()})
	p.command(1, c.MessageTypeAttach, object{"protocol": 1, "supported": []int{1}, "schemaHash": result["schemaHash"], "clientBuild": "test", "transport": "webrtc-unordered", "simulationEncodings": []string{"binary"}, "nextInputSequence": "1", "ticket": result["ticket"]})
	var ack c.AttachAck
	p.read(1, &ack)
	if ack.Type != c.MessageTypeAttachAck || len(ack.Data.Roster) != 1 {
		t.Fatal("private attach", ack.Type)
	}
	pc := videoPeer(t)
	control, err := pc.CreateDataChannel("webrtc-ordered", nil)
	check(t, err)
	ordered, retries := false, uint16(0)
	ink, err := pc.CreateDataChannel("webrtc-unordered", &webrtc.DataChannelInit{Ordered: &ordered, MaxRetransmits: &retries})
	check(t, err)
	peer := pupil{control, ink, make(chan []byte, 16), make(chan []byte, 16)}
	control.OnMessage(func(m webrtc.DataChannelMessage) { peer.reliable <- m.Data })
	ink.OnMessage(func(m webrtc.DataChannelMessage) { peer.live <- m.Data })
	ready := make(chan struct{}, 2)
	control.OnOpen(func() { ready <- struct{}{} })
	ink.OnOpen(func() { ready <- struct{}{} })
	p.command(65535, c.MessageTypeMediaDescription, object{"ticket": result["ticket"], "description": object{"type": "offer", "sdp": localOffer(t, pc)}})
	stream, event, body := p.packet()
	if stream != 65535 || event != c.MessageTypeMediaDescription || body["error"] != nil {
		t.Fatal("signaling", event, body["error"])
	}
	check(t, pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: body["description"].(object)["sdp"].(string)}))
	for range 2 {
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			t.Fatal("data channel timeout")
		}
	}
	check(t, ink.Send([]byte{0}))
	peer.send(t, object{"op": "join", "name": name})
	return peer
}
func (p pupil) send(t *testing.T, cmd object) {
	t.Helper()
	packet, err := json.Marshal(cmd)
	check(t, err)
	check(t, p.control.Send(packet))
}
func lessonPacket(t *testing.T, in <-chan []byte) []byte {
	t.Helper()
	select {
	case b := <-in:
		return b
	case <-time.After(5 * time.Second):
		t.Fatal("missing classroom update")
	}
	return nil
}
func (p pupil) roster(t *testing.T) object {
	t.Helper()
	frame := lessonPacket(t, p.reliable)
	if frame[0] != 6 {
		t.Fatal("expected a short private roster", frame[0])
	}
	var state object
	check(t, json.Unmarshal(frame[1:], &state))
	return state
}

func TestClassroom(t *testing.T) {
	address := func(key, port string) string {
		if v := os.Getenv(key); v != "" {
			port = v
		}
		return "http://127.0.0.1:" + port
	}
	for region, url := range map[string]string{"us": address("MME_US_PORT", "8280"), "eu": address("MME_EU_PORT", "8281")} {
		t.Run(region, func(t *testing.T) {
			notary := address("MME_NOTARY_PORT", "8282")
			host := guest(t, url, notary)
			room := host.query(c.MessageTypeCreateRoom, object{"gameId": "classroom", "regionId": region, "idempotencyKey": id(), "settings": object{"maxPlayers": 0, "maxSpectators": 0, "visibility": "unlisted"}})["roomId"]
			host.query(c.MessageTypeStartSession, object{"roomId": room, "idempotencyKey": id()})
			teacher := connectPupil(t, host, room, "Teacher")
			first := teacher.roster(t)
			if first["teacher"] != first["self"] {
				t.Fatal(first)
			}
			student := connectPupil(t, guest(t, url, notary), room, "Student")
			state := student.roster(t)
			if state["self"] == state["teacher"] || len(state["people"].([]any)) != 2 {
				t.Fatal(state)
			}
			line := make([]byte, 21)
			line[0], line[12] = 4, 6
			binary.BigEndian.PutUint32(line[1:], uint32(state["board"].(float64)))
			binary.BigEndian.PutUint32(line[5:], 1)
			check(t, teacher.ink.Send(line))
			if lessonPacket(t, student.live)[0] != 3 || lessonPacket(t, student.reliable)[0] != 3 {
				t.Fatal("team or private ink failed")
			}
			teacher.send(t, object{"op": "room", "name": "Blue"})
			teacher.send(t, object{"op": "move", "target": state["self"], "room": 1})
			moved := student.roster(t)
			if len(moved["people"].([]any)) != 1 || moved["board"] == state["board"] {
				t.Fatal("failed to isolate", moved)
			}
		})
	}
}
