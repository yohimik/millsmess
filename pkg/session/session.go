// Package session is the native game's boundary. It has no service dependencies.
package session

import (
	"encoding/hex"
	"errors"
)

// Profile binds the game build to its wire layout. Games default to binary.
type Profile struct {
	// SessionTransport negotiates a gameplay path independently of media.
	SessionTransport bool `json:"sessionTransport,omitempty"`
	// InputIdleSeconds opts into disconnecting a seat without new game inputs.
	// Zero disables the cutoff for games where waiting is part of play.
	InputIdleSeconds   uint32 `json:"inputIdleSeconds,omitempty"`
	MatchPairs         bool   `json:"matchPairs,omitempty"`
	SimulationEncoding string `json:"simulationEncoding,omitempty"`
	GameID             string `json:"gameId"`
	GameBuild          string `json:"gameBuild"`
	SchemaHash         string `json:"schemaHash"`
	MaxPlayers         int    `json:"maxPlayers"`
	TickRate           int    `json:"tickRate"`
}

// AllowsLimit rejects attempts to turn a bounded profile into an open room.
// Zero is an explicit uncapped room or session, never a preallocation size.
func (p Profile) AllowsLimit(n int64) bool {
	return n >= 0 && n <= 1<<32-1 && (p.MaxPlayers == 0 || (n > 0 && n <= int64(p.MaxPlayers)))
}

// TeamID is session-local. The empty ID has no recipients.
type TeamID string

// PrivateEvents is valid only during Flush. Player targets an authenticated
// player ID. Team fans out to the current team only. The return value counts
// accepted sends for Team, or indicates acceptance for a single Player.
type PrivateEvents interface {
	Player(id string, ordered bool, data []byte) bool
	Team(id TeamID, ordered bool, data []byte) int
}

// Channels is optional for games with private, variable-length updates.
// Engine serializes these callbacks with the session. A false send result
// indicates backpressure. Retain the cursor and retry on the next step.
type Channels interface {
	Packet(seat int, ordered bool, data []byte)
	Team(seat int) TeamID
	Flush(PrivateEvents)
	AllowMedia(receiver, source int, video bool) bool
}

type Player struct {
	ID     string
	Seat   int
	Camera string
}

type View struct {
	Node    string
	Epoch   int64
	Players []Player
}

// Session is instantiated once per room allocation. All calls are serialized.
// OnInput receives the newest sequenced sample for the seat before Tick.
// Commit returns the game's immutable encoded view. The compact binary codec
// uses 1–255 fixed byte fields, identified by position. No callback may block on I/O.
type Session interface {
	Init()
	OnJoin(Player)
	OnLeave(seat int)
	OnInput(seat int, sequence, tick int64, payload []byte)
	Tick(tick int64)
	Commit(View) []byte
	End()
}

func (p Profile) Encoding() string {
	if p.SimulationEncoding == "" {
		return "binary"
	}
	return p.SimulationEncoding
}

func (p Profile) Validate() error {
	if p.Encoding() != "binary" && p.Encoding() != "json" {
		return errors.New("unknown simulation encoding")
	}
	if p.GameID == "" || p.GameBuild == "" || !p.AllowsLimit(int64(p.MaxPlayers)) || p.TickRate < 1 || p.TickRate > 128 {
		return errors.New("invalid game ID, build, seat limit or tick rate")
	}
	if b, err := hex.DecodeString(p.SchemaHash); err != nil || len(b) != 16 {
		return errors.New("schemaHash must be a 128-bit hex digest")
	}
	return nil
}
