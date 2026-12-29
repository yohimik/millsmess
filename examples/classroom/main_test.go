package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohimik/millsmess/pkg/session"
)

func TestProfile(t *testing.T) {
	args := os.Args
	defer func() { os.Args = args }()
	file := filepath.Join(t.TempDir(), "profile.json")
	os.Args = []string{"classroom", "-export-profile", file}
	main()
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("profile.json")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("refresh profile.json with dispat run generate --package classroom --since all")
	}
}

type delivery struct {
	players map[string][][]byte
	teams   map[session.TeamID][][]byte
	blocked bool
}

func capture() *delivery {
	return &delivery{players: map[string][][]byte{}, teams: map[session.TeamID][][]byte{}}
}
func (d *delivery) Player(id string, ordered bool, data []byte) bool {
	if !ordered || d.blocked {
		return false
	}
	d.players[id] = append(d.players[id], data)
	return true
}
func (d *delivery) Team(id session.TeamID, ordered bool, data []byte) int {
	if ordered {
		return 0
	}
	d.teams[id] = append(d.teams[id], data)
	return 1
}
func (d *delivery) state(t *testing.T, id string) roster {
	t.Helper()
	var raw []byte
	for _, p := range d.players[id] {
		if len(p) > 1101 {
			t.Fatal("oversized roster chunk")
		}
		if p[0] == 3 {
			continue
		}
		if p[0]&4 != 0 {
			raw = nil
		}
		raw = append(raw, p[1:]...)
	}
	var r roster
	if json.Unmarshal(raw, &r) != nil || r.Self != id {
		t.Fatal("invalid private roster", id)
	}
	return r
}

func (c *classroom) do(seat int, cmd command) {
	data, _ := json.Marshal(cmd)
	c.Packet(seat, true, data)
}
func lesson(n int) *classroom {
	c := new(classroom)
	c.Init()
	for seat := range n {
		id := fmt.Sprint("p", seat)
		c.OnJoin(session.Player{ID: id, Seat: seat})
		c.do(seat, command{Op: "join", Name: " " + id + " "})
	}
	return c
}

func TestModerationAndVisibility(t *testing.T) {
	c := lesson(3)
	c.OnJoin(session.Player{ID: "unnamed", Seat: 5})
	c.OnInput(1, 1, 1, nil)
	c.Tick(1)
	c.Commit(session.View{Players: []session.Player{{ID: "p1", Seat: 1, Camera: "camera"}}})
	d := capture()
	c.Flush(d)
	r := d.state(t, "p0")
	if r.Teacher != "p0" || !r.People[0].Draw || r.People[1].Draw || len(r.People) != 3 || len(d.players["unnamed"]) != 0 {
		t.Fatal(r)
	}
	before := c.revision
	for _, raw := range [][]byte{nil, {1}, {'{'}, {3}} {
		c.Packet(1, true, raw)
	}
	c.Packet(1, false, []byte("{}"))
	c.do(5, command{Op: "mic", Value: true})
	c.do(1, command{Op: "mic"})
	c.do(1, command{Op: "video"})
	c.do(1, command{Op: "join", Name: "teacher"})
	c.do(1, command{Op: "page", Page: 4})
	c.do(1, command{Op: "draw", Target: "p1", Value: true})
	c.do(1, command{Op: "move", Target: "p0", Room: 1})
	for _, cmd := range []command{{Op: "room"}, {Op: "room", Name: strings.Repeat("x", 41)}, {Op: "room", Name: "main ROOM"}, {Op: "move", Target: "p1", Room: 4}, {Op: "draw", Target: "p0"}, {Op: "invalid", Target: "p1"}, {Op: "invalid"}} {
		c.do(0, cmd)
	}
	if c.revision != before || c.Team(5) != "" {
		t.Fatal("invalid request changed state")
	}
	for _, op := range []string{"mic", "video"} {
		c.do(1, command{Op: op, Value: true})
		if !c.AllowMedia(0, 1, op == "video") {
			t.Fatal("publisher not visible")
		}
		c.do(0, command{Op: op + "Lock", Target: "p1", Value: true})
		c.do(1, command{Op: op, Value: true})
		if c.AllowMedia(0, 1, op == "video") {
			t.Fatal("student bypassed lock")
		}
		c.do(0, command{Op: op + "Lock", Target: "p1"})
		if c.AllowMedia(0, 1, op == "video") {
			t.Fatal("unlock enabled device")
		}
		c.do(1, command{Op: op, Value: true})
	}
	c.do(0, command{Op: "room", Name: "Blue"})
	c.do(0, command{Op: "move", Target: "p1", Room: 1})
	if c.AllowMedia(0, 1, false) || c.AllowMedia(0, 1, true) || c.Team(1) != "Blue" {
		t.Fatal("media leaked after move")
	}
	c.Flush(d)
	teacher := d.state(t, "p0")
	student := d.state(t, "p1")
	if teacher.People[1].Camera != "" || len(student.People) != 1 || len(student.Rooms) != 1 || student.Rooms[0] != "Blue" || len(d.state(t, "p2").People) != 2 {
		t.Fatal("unexpected roster projection")
	}
	beforeMain := len(d.players["p2"])
	c.do(1, command{Op: "mic"})
	c.Flush(d)
	if len(d.players["p2"]) != beforeMain {
		t.Fatal("unrelated room received an update")
	}
	c.do(1, command{Op: "mic", Value: true})
	c.do(0, command{Op: "move", Target: "p0", Room: 1})
	c.Flush(d)
	if !c.AllowMedia(0, 1, true) || !c.AllowMedia(0, 1, false) {
		t.Fatal("teacher unable to visit")
	}
	c.OnLeave(0)
	c.Flush(d)
	if !d.state(t, "p1").Ended || c.Team(1) != "" || c.AllowMedia(2, 1, true) {
		t.Fatal("teacher departure")
	}
	c.End()
}

func TestPrivateVideoPagesAndLargeRoster(t *testing.T) {
	c := lesson(602)
	for i := 1; i < 602; i++ {
		c.do(i, command{Op: "video", Value: true})
		c.do(i, command{Op: "mic", Value: true})
	}
	m := c.members[0]
	d := capture()
	send := func(data []byte) bool { return d.Player(m.ID, true, data) }
	for _, page := range []int{0, 26, 60} {
		c.do(0, command{Op: "page", Page: page})
		for i := 0; i < 32; i++ {
			c.syncMember(m, send)
		}
		r := d.state(t, m.ID)
		if len(r.People) != 602 || r.Page != page {
			t.Fatal("missing people or page")
		}
		for i := 1; i < 602; i++ {
			if c.AllowMedia(0, i, true) != ((i-1)/10 == page) || !c.AllowMedia(0, i, false) {
				t.Fatal("page", page, "sender", i)
			}
		}
	}
	c.do(0, command{Op: "room", Name: "private"})
	c.syncMember(m, send)
	if len(m.pending) == 0 {
		t.Fatal("expected split roster")
	}
	c.do(0, command{Op: "move", Target: "p0", Room: 1})
	for range 32 {
		c.syncMember(m, send)
	}
	if d.state(t, m.ID).People[0].Room != 1 {
		t.Fatal("old roster delivered after move")
	}
}

func mark(epoch, seq uint32) []byte {
	data := make([]byte, 9+lineBytes)
	data[0] = 4
	data[12] = 7
	binary.BigEndian.PutUint32(data[1:], epoch)
	binary.BigEndian.PutUint32(data[5:], seq)
	return data
}

func TestTeamInkAndPrivateRepair(t *testing.T) {
	c := lesson(3)
	c.do(0, command{Op: "room", Name: "Red"})
	c.do(0, command{Op: "move", Target: "p1", Room: 1})
	c.Packet(1, false, mark(2, 1))
	c.do(0, command{Op: "draw", Target: "p1", Value: true})
	c.Packet(1, false, mark(1, 1))
	if c.boards[1].state.Len()+c.boards[0].state.Len() != 0 {
		t.Fatal("forbidden ink")
	}
	c.Packet(1, false, mark(2, 2))
	c.Packet(1, false, mark(2, 1))
	d := capture()
	d.blocked = true
	c.Flush(d)
	if len(d.teams["Red"]) != 1 || len(d.teams) != 1 || len(d.players) != 0 {
		t.Fatal("wrong preview audience")
	}
	d.blocked = false
	c.Packet(1, false, mark(2, 1))
	c.Packet(1, false, mark(2, 2))
	c.Packet(1, false, mark(2, 2))
	c.Flush(d)
	if c.boards[1].state.Len() != 2 || len(d.players["p0"]) != 1 || len(d.players["p1"]) != 2 || d.players["p1"][1][0] != 3 {
		t.Fatal("missing or duplicate ink")
	}
	c.do(0, command{Op: "move", Target: "p2", Room: 1})
	c.Flush(d)
	if d.players["p2"][2][0] != 3 {
		t.Fatal("no catch-up")
	}
	c.Packet(1, false, mark(2, 3))
	c.Packet(1, false, mark(2, 4))
	c.do(0, command{Op: "draw", Target: "p1"})
	c.Packet(1, false, mark(2, 5))
	if c.boards[1].state.Len() != 4 {
		t.Fatal("stale packets or grant")
	}
	c.do(0, command{Op: "move", Target: "p0", Room: 1})
	c.do(0, command{Op: "clear"})
	c.Packet(0, false, mark(2, 1))
	if c.boards[1].state.Len() > 0 || c.boards[1].state.Version == 2 {
		t.Fatal("late ink after clear")
	}
}

func TestMarkerProjection(t *testing.T) {
	raw := mark(1, 1)[9:]
	binary.BigEndian.PutUint32(raw[8:], 0xffffffff)
	var pixel [lineBytes]byte
	if !stroke(raw, pixel[:]) || binary.BigEndian.Uint32(pixel[8:]) != 1600<<16|1000 {
		t.Fatal(pixel)
	}
	raw[3] = 0
	if stroke(raw, pixel[:]) {
		t.Fatal("zero width")
	}
}

func TestRecordingScope(t *testing.T) {
	c := &classroom{members: map[int]*member{1: {person: person{Name: "teacher", Video: true, Mic: true}}}}
	m := c.members[1]
	if !c.AllowRecording(1, true) || !c.AllowRecording(1, false) || c.AllowRecording(2, false) {
		t.Fatal("active source")
	}
	m.VideoLock, m.MicLock = true, true
	if c.AllowRecording(1, true) || c.AllowRecording(1, false) {
		t.Fatal("locked source")
	}
	m.VideoLock, m.MicLock = false, false
	m.Room = 1
	if c.AllowRecording(1, false) {
		t.Fatal("breakout")
	}
	m.Room = 0
	c.ended = true
	if c.AllowRecording(1, true) {
		t.Fatal("ended")
	}
}
