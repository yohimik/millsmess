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
	if p.GameID == "" || p.GameBuild == "" || p.MaxPlayers < 1 || p.TickRate < 1 || p.TickRate > 128 {
		return errors.New("invalid game ID, build, seat limit or tick rate")
	}
	if b, err := hex.DecodeString(p.SchemaHash); err != nil || len(b) != 16 {
		return errors.New("schemaHash must be a 128-bit hex digest")
	}
	return nil
}
