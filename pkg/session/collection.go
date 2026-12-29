package session

import "encoding/binary"

// Collection is game state made up of fixed-size records. The reducer is
// the same pure rule used for client prediction. Reset invalidates old inputs.
type Collection struct {
	Version   uint32
	Size      int
	Reduce    func(input, record []byte) bool
	records   []byte
	published int
}

// Cursor belongs to a single player. Its acknowledgements are always private.
type Cursor struct {
	version, through, ack uint32
	sent                  int
}

func (s *Collection) Reset(version uint32) {
	s.Version = version
	s.records = nil
	s.published = 0
}

func (s *Collection) Len() int { return len(s.records) / s.Size }

// Apply accepts a sliding window of unacknowledged inputs. Old or repeated
// windows cannot apply a record twice. A later window repairs a lost datagram.
func (s *Collection) Apply(c *Cursor, data []byte) {
	if len(data) < 9+s.Size || data[0] != 4 || binary.BigEndian.Uint32(data[1:]) != s.Version || (len(data)-9)%s.Size != 0 {
		return
	}
	if c.version != s.Version {
		*c = Cursor{version: s.Version}
	}
	first := binary.BigEndian.Uint32(data[5:])
	if first == 0 || first > c.through+1 {
		return
	}
	for raw := data[9:]; len(raw) > 0; raw = raw[s.Size:] {
		if first > c.through {
			start := len(s.records)
			s.records = append(s.records, make([]byte, s.Size)...)
			if !s.Reduce(raw[:s.Size], s.records[start:]) {
				s.records = s.records[:start]
			}
			c.through = first
		}
		first++
	}
}

func (s *Collection) frame(start, end int, ack uint32) []byte {
	frame := binary.BigEndian.AppendUint32([]byte{3}, s.Version)
	frame = binary.BigEndian.AppendUint32(frame, uint32(start/s.Size))
	frame = binary.BigEndian.AppendUint32(frame, ack)
	return append(frame, s.records[start:end]...)
}

// Publish sends only the newest changes to current teammates. The private
// stream below supplies exact ordered state and catch-up for late arrivals.
func (s *Collection) Publish(out PrivateEvents, team TeamID) {
	end := len(s.records)
	if s.published < end {
		out.Team(team, false, s.frame(max(s.published, end-1120/s.Size*s.Size), end, 0))
		s.published = end
	}
}

func (s *Collection) Sync(c *Cursor, send func([]byte) bool) {
	if c.version != s.Version {
		*c = Cursor{version: s.Version}
	}
	if c.sent == len(s.records) && c.ack == c.through {
		return
	}
	end := min(len(s.records), c.sent+1120/s.Size*s.Size)
	ack := c.ack
	if end == len(s.records) {
		ack = c.through
	}
	if send(s.frame(c.sent, end, ack)) {
		c.sent = end
		c.ack = ack
	}
}
