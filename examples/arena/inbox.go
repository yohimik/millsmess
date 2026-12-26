package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/socket"
	"github.com/twmb/franz-go/pkg/kgo"
)

type regionalEngine struct{ *worker }

// Inspector produces commands in session order. Engine validates each record
// against the catalog and exposes short-lived handoff state through Redis.
type inbox struct {
	region string
	db     *redis.Client
	broker *kgo.Client
}

func (q *inbox) submit(ctx context.Context, session c.ID, message any) error {
	raw, _ := json.Marshal(message)
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := q.broker.ProduceSync(ctx, &kgo.Record{Topic: topic(q.region), Key: []byte(session), Value: raw}).FirstErr(); err != nil {
		return capacity
	}
	if m, ok := message.(*c.PlaceSession); ok {
		if err := q.db.BLPop(ctx, 4*time.Second, "placed:"+string(m.MessageID)).Err(); err != nil {
			return capacity
		}
	}
	return nil
}

func (q *inbox) consume(ctx context.Context, e *engine.Service) {
	for ctx.Err() == nil {
		batch := q.broker.PollFetches(ctx)
		if ctx.Err() != nil {
			return
		}
		for _, err := range batch.Errors() {
			log.Printf("engine inbox: %v", err.Err)
		}
		batch.EachRecord(func(rec *kgo.Record) {
			if err := e.Receive(ctx, "Inspector", "EngineInbox", rec.Value); err != nil {
				log.Printf("engine command rejected: %v", err)
			}
		})
	}
}

func (e *regionalEngine) PlaceSession(ctx context.Context, m *c.PlaceSession) error {
	q := e.queue
	if m.ExpiresAt <= now() || string(m.RegionID) != q.region || string(m.Data.EngineID) != e.id || m.Data.Mode != "allocate" {
		return denied
	}
	id := string(m.Data.SessionID)
	ready := "placed:" + string(m.MessageID)
	_, err := q.db.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.Set(ctx, "{session:"+id+"}:index", string(m.Data.RoomID), 10*time.Minute)
		tx.RPush(ctx, ready, id)
		tx.Expire(ctx, ready, 10*time.Second)
		return nil
	})
	return err
}

func (e *regionalEngine) SyncRoomMember(ctx context.Context, m *c.SyncRoomMember) error {
	q := e.queue
	d := m.Data
	if m.ExpiresAt <= now() || string(m.RegionID) != q.region || d.Action != "join" || d.Role == nil || *d.Role != "player" {
		return denied
	}
	room, err := q.db.GetEx(ctx, "{session:"+string(d.SessionID)+"}:index", 10*time.Minute).Result()
	if err != nil || room != string(d.RoomID) {
		return denied
	}
	raw, _ := json.Marshal(m)
	key := "admission:" + q.region + ":" + string(d.ConnectionID)
	_, err = q.db.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.RPush(ctx, key, raw)
		tx.Expire(ctx, key, 10*time.Second)
		return nil
	})
	return err
}

// Only the private Socket link supplies the connection ID and expected ticket.
// The client must still present that ticket in a valid Attach frame.
func (w *worker) link(ctx context.Context, r *http.Request, conn socket.Stream) {
	key := r.Header.Get("X-Mme-Connection")
	ticket := r.Header.Get("X-Mme-Ticket")
	if key == "" || ticket == "" {
		return
	}
	values, err := w.queue.db.BLPop(ctx, 5*time.Second, "admission:"+w.region+":"+key).Result()
	if err != nil {
		return
	}
	var m c.SyncRoomMember
	if json.Unmarshal([]byte(values[1]), &m) != nil || m.ExpiresAt <= now() {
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
