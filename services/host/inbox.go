package host

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/socket"
)

type regionalEngine struct{ *worker }

func (e *regionalEngine) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	if m.ExpiresAt <= now() || string(m.RegionID) != e.region || string(m.Data.EngineID) != e.id || m.Data.Mode != "allocate" {
		return engine.ErrRejected
	}
	p := m.Data.Profile
	if string(p.GameID) != e.profile.GameID || string(p.GameBuild) != e.profile.GameBuild || p.TickRate != int64(e.profile.TickRate) || p.SendRate != p.TickRate || p.SimulationEncoding != "json" || p.MaxPlayers < 1 || p.MaxPlayers > int64(e.profile.MaxPlayers) {
		return engine.ErrRejected
	}
	// A queue retry confirms the same allocation without recreating its state.
	code := string(m.Data.RoomID)
	e.mu.Lock()
	r := e.runtime.rooms[code]
	if r == nil {
		r = &room{code: code, limit: int(p.MaxPlayers), game: e.module.New(), pendingUntil: time.Now().Add(10 * time.Minute)}
		e.runtime.rooms[code] = r
		reserveSession(e.worker, r, m.Data.SessionID)
	}
	e.mu.Unlock()
	if r.session != m.Data.SessionID || r.limit != int(p.MaxPlayers) {
		return engine.ErrRejected
	}
	return e.handoff.Place(ctx, string(m.Data.SessionID), code, string(m.MessageID))
}

func (e *regionalEngine) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	d := m.Data
	if m.ExpiresAt <= now() || string(m.RegionID) != e.region || d.Action != "join" || d.Role == nil || *d.Role != "player" {
		return engine.ErrRejected
	}
	room, err := e.handoff.Room(ctx, string(d.SessionID))
	if err != nil {
		return err
	}
	if room != string(d.RoomID) {
		return engine.ErrRejected
	}
	raw, _ := json.Marshal(m)
	return e.handoff.Admit(ctx, e.region, string(d.ConnectionID), raw)
}

// Only the private Socket link supplies the connection ID and expected ticket.
// The client must still present that ticket in a valid Attach frame.
func (w *worker) link(ctx context.Context, r *http.Request, conn socket.Stream) {
	key := r.Header.Get("X-Mme-Connection")
	ticket := r.Header.Get("X-Mme-Ticket")
	if key == "" || ticket == "" {
		return
	}
	raw, err := w.handoff.Take(ctx, w.region, key)
	if err != nil {
		return
	}
	var m c.SyncRoomMember
	if json.Unmarshal(raw, &m) != nil || m.ExpiresAt <= now() {
		return
	}
	deadline, _ := time.Parse(time.RFC3339, string(m.ExpiresAt))
	p := &peer{connection: m.Data.ConnectionID, generation: m.Data.ControlGeneration, ticket: ticket, deadline: deadline, updates: make(chan []byte, 1)}
	p.Player = m.Data.PlayerID
	p.Expiry = time.Now().Add(7 * 24 * time.Hour)
	w.mu.Lock()
	code := string(m.Data.RoomID)
	rGame := w.runtime.rooms[code]
	if rGame == nil || rGame.session != m.Data.SessionID {
		w.mu.Unlock()
		return
	}
	p.room = rGame
	rGame.mu.Lock()
	err = w.SyncRoomMember(context.WithValue(ctx, peerKey{}, p), &m)
	if err == nil && rGame.owner == "" {
		rGame.owner = p.Player
	}
	rGame.mu.Unlock()
	w.mu.Unlock()
	if err == nil {
		w.servePeer(ctx, conn, p)
	}
}
