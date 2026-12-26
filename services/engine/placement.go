package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/pkg/sessionengine"
)

type node struct {
	EmptyHandlers
	id, region string
	profile    session.Profile
	runner     *sessionengine.Worker
	store      ports.Handoff
}

func (n *node) Attach(ctx context.Context, m *c.Attach) error { return n.runner.Attach(ctx, m) }

func (n *node) InputFrame(ctx context.Context, m *c.InputFrame) error {
	return n.runner.InputFrame(ctx, m)
}

func (n *node) WebRTCSignal(ctx context.Context, m *c.WebRTCSignal) error {
	return n.runner.WebRTCSignal(ctx, m)
}

func now() c.Timestamp { return c.Timestamp(time.Now().UTC().Format("2006-01-02T15:04:05.000Z")) }

func (e *node) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	if m.ExpiresAt <= now() || string(m.RegionID) != e.region || string(m.Data.EngineID) != e.id || m.Data.Mode != "allocate" {
		return ErrRejected
	}
	p := m.Data.Profile
	if string(p.GameID) != e.profile.GameID || string(p.GameBuild) != e.profile.GameBuild || p.TickRate != int64(e.profile.TickRate) || p.SendRate != p.TickRate || p.SimulationEncoding != "json" || p.MaxPlayers < 1 || p.MaxPlayers > int64(e.profile.MaxPlayers) {
		return ErrRejected
	}

	err := e.runner.Allocate(string(m.Data.RoomID), m.Data.SessionID, int(p.MaxPlayers))
	if err == sessionengine.ErrFull {
		return e.store.Refuse(ctx, string(m.MessageID))
	}
	if err != nil {
		return ErrRejected
	}
	return e.store.Place(ctx, string(m.Data.SessionID), string(m.Data.RoomID), string(m.MessageID))
}

func (e *node) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	d := m.Data
	if m.ExpiresAt <= now() || string(m.RegionID) != e.region {
		return ErrRejected
	}
	if d.Action == "leave" {
		e.runner.CloseSession(m)
		return nil
	}
	if d.Action != "join" || d.Role == nil || *d.Role != "player" {
		return ErrRejected
	}
	room, err := e.store.Room(ctx, string(d.SessionID))
	if err != nil {
		return err
	}
	if room != string(d.RoomID) {
		return ErrRejected
	}
	raw, _ := json.Marshal(m)
	return e.store.Admit(ctx, e.region, string(d.ConnectionID), raw)
}

// Only the private Socket link supplies the connection ID and expected ticket.
// The client must still present that ticket in a valid Attach frame.
func (w *node) link(ctx context.Context, svc *Service, r *http.Request, conn ports.Stream) {
	key := r.Header.Get("X-Mme-Connection")
	ticket := r.Header.Get("X-Mme-Ticket")
	if key == "" || ticket == "" {
		return
	}
	raw, err := w.store.Take(ctx, w.region, key)
	if err != nil {
		return
	}
	var m c.SyncRoomMember
	if json.Unmarshal(raw, &m) != nil || m.ExpiresAt <= now() {
		return
	}

	if string(m.Data.ConnectionID) == key {
		w.runner.Serve(ctx, svc, conn, ticket, &m)
	}
}
