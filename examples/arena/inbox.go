package main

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
	return e.handoff.Place(ctx, string(m.Data.SessionID), string(m.Data.RoomID), string(m.MessageID))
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
	rGame := w.arena.rooms[code]
	if rGame == nil {
		rGame = &room{code: code, owner: p.Player, limit: seats}
		for i := range rGame.stars {
			rGame.stars[i] = star(i)
		}
		w.arena.rooms[code] = rGame
		reserveSession(w, rGame, m.Data.SessionID)
	}
	p.room = rGame
	rGame.mu.Lock()
	err = w.SyncRoomMember(context.WithValue(ctx, peerKey{}, p), &m)
	rGame.mu.Unlock()
	w.mu.Unlock()
	if err == nil {
		w.servePeer(ctx, conn, p)
	}
}
