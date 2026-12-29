package socket

import (
	"encoding/json"
	"strings"
	"testing"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

func TestPublicSocketTuple(t *testing.T) {
	for _, packet := range []string{
		`{"type":"Connect","data":{}}`, `["Connect",{}]`, `["v1:socket.connect",null]`,
		`["v1:media.candidates",[]]`, `["v2:room.join",{}]`, `["v1:session.place",{}]`,
		`["v1:socket.connect",{},{}]`, `["v1:session.attach",{"stream":-1}]`,
		`["v1:session.attach",{"stream":null}]`, `["v1:session.attach",{"stream":65536}]`,
		`["v1:room.join",{"messageId":null}]`, `["v1:socket.connect",{"messageId":5}]`,
		strings.Repeat(" ", 65537),
	} {
		if _, _, err := unpack([]byte(packet)); err != invalid {
			t.Fatal("accepted", packet)
		}
	}
	stream, raw, err := unpack([]byte(`["v1:media.candidates",{"stream":2,"candidates":[{"candidate":"first"},{"candidate":"second","sdpMLineIndex":0}]}]`))
	var msg c.MediaCandidates
	if err != nil || stream != 2 || json.Unmarshal(raw, &msg) != nil || msg.Type != c.MessageTypeMediaCandidates || len(msg.Data.Candidates) != 2 || msg.Data.Candidates[1].Candidate != "second" {
		t.Fatal("incorrect candidate batch")
	}
	if msg.MessageID == "" || msg.CorrelationID != c.CorrelationID(msg.MessageID) {
		t.Fatal("missing service metadata")
	}
}
