//go:build !tinygo

// Classroom is an open-capacity session. Only Engine supplies seat identities.
package main

import (
	"encoding/binary"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/services/engine"
)

func main() {
	engine.Main(engine.Register(session.Profile{
		GameID: "classroom", GameBuild: "v1", SchemaHash: "01e4724d886c40fd9ea1fd29231970aa",
		SimulationEncoding: "binary", SessionTransport: true, MaxPlayers: 0, TickRate: 30,
	}, func() session.Session { return &classroom{} }))
}

const pageSize = 10
const lineBytes = 12

type person struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Room      int    `json:"room"`
	Camera    string `json:"camera,omitempty"`
	Mic       bool   `json:"mic"`
	Video     bool   `json:"video"`
	MicLock   bool   `json:"micLock"`
	VideoLock bool   `json:"videoLock"`
	Draw      bool   `json:"draw"`
}
type member struct {
	person
	page     int
	watching map[string]bool
	revision uint64
	pending  []byte
	first    bool
	cursor   session.Cursor
}
type board struct {
	revision uint64
	name     string
	state    session.Collection
}
type classroom struct {
	members  map[int]*member
	byID     map[string]*member
	order    []*member
	boards   []*board
	teacher  string
	ended    bool
	revision uint64
	serial   uint32
}

func (c *classroom) Init() {
	c.members = make(map[int]*member)
	c.byID = make(map[string]*member)
	c.addBoard("Main room")
}
func (c *classroom) addBoard(name string) {
	c.serial++
	c.boards = append(c.boards, &board{name: name, state: session.Collection{Version: c.serial, Size: lineBytes, Reduce: stroke}})
}
func (c *classroom) OnJoin(p session.Player) {
	if c.teacher == "" {
		c.teacher = p.ID
	}
	m := &member{person: person{ID: p.ID, Draw: p.ID == c.teacher}}
	c.members[p.Seat] = m
	c.byID[p.ID] = m
	c.order = append(c.order, m)
}

// A change invalidates only this team and the teacher’s administrative view.
func (c *classroom) changed(room int) {
	c.revision++
	c.boards[room].revision = c.revision
}

func (c *classroom) OnLeave(seat int) {
	m := c.members[seat]
	if m.ID == c.teacher {
		c.ended = true
	}
	delete(c.byID, m.ID)
	delete(c.members, seat)
	c.order = slices.DeleteFunc(c.order, func(p *member) bool { return p == m })
	c.changed(m.Room)
}
func (*classroom) OnInput(int, int64, int64, []byte) {}
func (*classroom) Tick(int64)                        {}
func (c *classroom) End()                            { *c = classroom{} }
func (c *classroom) Commit(view session.View) []byte {
	for _, p := range view.Players {
		m := c.members[p.Seat]
		if m.Camera != p.Camera {
			m.Camera = p.Camera
			c.changed(m.Room)
		}
	}
	return nil // No public simulation snapshot. Flush sends only a seat's view.
}

type command struct {
	Op     string
	Target string
	Name   string
	Room   int
	Page   int
	Value  bool
}

func (c *classroom) Packet(seat int, ordered bool, data []byte) {
	m := c.members[seat]
	if m == nil || c.ended || len(data) == 0 {
		return
	}
	if !ordered {
		if m.Name != "" && m.Draw {
			c.boards[m.Room].state.Apply(&m.cursor, data)
		}
		return
	}
	if data[0] != '{' {
		return
	}
	var cmd command
	if json.Unmarshal(data, &cmd) != nil {
		return
	}
	name := strings.TrimSpace(cmd.Name)
	if utf8.RuneCountInString(name) > 40 {
		return
	}
	if cmd.Op == "join" && m.Name == "" && name != "" {
		m.Name = name
		c.changed(m.Room)
		return
	}
	if m.Name == "" {
		return
	}
	changedRoom := m.Room
	switch cmd.Op {
	case "mic":
		if m.Mic == (cmd.Value && !m.MicLock) {
			return
		}
		m.Mic = cmd.Value && !m.MicLock
	case "video":
		if m.Video == (cmd.Value && !m.VideoLock) {
			return
		}
		m.Video = cmd.Value && !m.VideoLock
	case "page":
		if cmd.Page < 0 || cmd.Page > len(c.order)/pageSize {
			return
		}
		m.page = cmd.Page
		m.pending = nil
		m.revision = 0
		clear(m.watching)
		return
	default:
		if m.ID != c.teacher {
			return
		}
		switch cmd.Op {
		case "room":
			if name == "" {
				return
			}
			for _, b := range c.boards {
				if strings.EqualFold(name, b.name) {
					return
				}
			}
			c.addBoard(name)
			c.revision++
			return
		case "clear":
			c.serial++
			b := c.boards[m.Room]
			b.state.Reset(c.serial)
		default:
			target := c.byID[cmd.Target]
			if target == nil {
				return
			}
			changedRoom = target.Room
			if cmd.Op == "move" {
				if cmd.Room < 0 || cmd.Room >= len(c.boards) || target.Room == cmd.Room {
					return
				}
				c.changed(target.Room)
				target.Room = cmd.Room
				changedRoom = cmd.Room
				target.page = 0
				target.cursor = session.Cursor{}
				clear(target.watching)
				// Never forward a pending roster or board from the previous room.
				target.pending = nil
			} else if target.ID != c.teacher {
				switch cmd.Op {
				case "micLock":
					target.MicLock = cmd.Value
					if cmd.Value {
						target.Mic = false
					}
				case "videoLock":
					target.VideoLock = cmd.Value
					if cmd.Value {
						target.Video = false
					}
				case "draw":
					if target.Draw == cmd.Value {
						return
					}
					target.Draw = cmd.Value
					if !target.Draw {
						target.cursor = session.Cursor{}
					}
				default:
					return
				}
			} else {
				return
			}
		}
	}
	c.changed(changedRoom)
}

// The recorder observes the main room only. A move or moderation change
// takes effect on the next packet, independently of the teacher’s video page.
func (c *classroom) AllowRecording(source int, video bool) bool {
	m := c.members[source]
	if c.ended || m == nil || m.Room != 0 || m.Name == "" {
		return false
	}
	if video {
		return m.Video && !m.VideoLock
	}
	return m.Mic && !m.MicLock
}

// Check every outgoing RTP packet, even for an already negotiated receiver.
// A student cannot lift a lock by publishing again or requesting another page.
func (c *classroom) AllowMedia(receiver, source int, video bool) bool {
	a, b := c.members[receiver], c.members[source]
	if c.ended || a == nil || b == nil || a == b || a.Room != b.Room || a.Name == "" || b.Name == "" {
		return false
	}
	if video {
		return b.Video && !b.VideoLock && a.watching[b.ID]
	}
	return b.Mic && !b.MicLock
}

func stroke(input, record []byte) bool {
	style := binary.BigEndian.Uint32(input)
	from := step(style, binary.BigEndian.Uint32(input[4:]))
	if from == ^uint32(0) {
		return false
	}
	binary.BigEndian.PutUint32(record, style)
	binary.BigEndian.PutUint32(record[4:], from)
	binary.BigEndian.PutUint32(record[8:], step(style, binary.BigEndian.Uint32(input[8:])))
	return true
}

type roster struct {
	Self    string   `json:"self"`
	Teacher string   `json:"teacher"`
	People  []person `json:"people"`
	Rooms   []string `json:"rooms"`
	Page    int      `json:"page"`
	Board   uint32   `json:"board"`
	Ended   bool     `json:"ended"`
}

func (c *classroom) roster(m *member) []byte {
	state := roster{Self: m.ID, Teacher: c.teacher, Board: c.boards[m.Room].state.Version, Ended: c.ended}
	if m.ID == c.teacher {
		for _, b := range c.boards {
			state.Rooms = append(state.Rooms, b.name)
		}
	} else {
		state.Rooms = []string{c.boards[m.Room].name}
	}
	var peers []string
	for _, target := range c.order {
		if target.Name == "" {
			continue
		}
		p := target.person
		if p.Room != m.Room {
			if m.ID != c.teacher {
				continue
			}
			p.Camera = ""
		} else if m != target {
			peers = append(peers, p.ID)
		}
		if m.ID != c.teacher {
			p.Room = 0
		}
		state.People = append(state.People, p)
	}
	m.page = min(m.page, max(0, len(peers)-1)/pageSize)
	state.Page = m.page
	m.watching = make(map[string]bool)
	for _, id := range peers[m.page*pageSize : min(len(peers), (m.page+1)*pageSize)] {
		m.watching[id] = true
	}
	data, _ := json.Marshal(state)
	return data
}

func (c *classroom) Team(seat int) session.TeamID {
	if m := c.members[seat]; m != nil && m.Name != "" && !c.ended {
		return session.TeamID(c.boards[m.Room].name)
	}
	return ""
}

func (c *classroom) Flush(out session.PrivateEvents) {
	for _, b := range c.boards {
		b.state.Publish(out, session.TeamID(b.name))
	}
	for _, m := range c.order {
		c.syncMember(m, func(data []byte) bool { return out.Player(m.ID, true, data) })
	}
}

func (c *classroom) syncMember(m *member, ordered func([]byte) bool) {
	if m.Name == "" {
		return
	}
	b := c.boards[m.Room]
	revision := b.revision
	if m.ID == c.teacher || c.ended {
		revision = c.revision
	}
	if len(m.pending) == 0 && m.revision != revision {
		m.pending = c.roster(m)
		m.first = true
		m.revision = revision
	}
	// Chunk large rosters, retrying from the last successful send on backpressure.
	for i := 0; i < 5 && len(m.pending) > 0; i++ {
		n := min(1100, len(m.pending))
		kind := byte(1)
		if n == len(m.pending) {
			kind = 2
		}
		if m.first {
			kind += 4
		}
		if !ordered(append([]byte{kind}, m.pending[:n]...)) {
			return
		}
		m.first = false
		m.pending = m.pending[n:]
	}
	if len(m.pending) > 0 || m.revision != revision || c.ended {
		return
	}
	m.pending = nil
	b.state.Sync(&m.cursor, ordered)
}
