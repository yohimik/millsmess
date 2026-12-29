// Package redisstore implements Engine placement and admission repositories.
package redisstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Repositories share one regional Redis connection pool.
type Repositories struct{ client *redis.Client }

func Open(addr string) *Repositories {
	return OpenAuthenticated(addr, "")
}

func OpenAuthenticated(addr, password string) *Repositories {
	return &Repositories{redis.NewClient(&redis.Options{Addr: addr, Password: password, ContextTimeoutEnabled: true})}
}
func (s *Repositories) Close()                         { s.client.Close() }
func (s *Repositories) Ping(ctx context.Context) error { return s.client.Ping(ctx).Err() }
func (s *Repositories) Refuse(ctx context.Context, message c.MessageID) error {
	ready := "placed:" + string(message)
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.RPush(ctx, ready, "")
		tx.Expire(ctx, ready, 10*time.Second)
		return nil
	})
	return err
}
func (s *Repositories) Place(ctx context.Context, session c.SessionID, room c.RoomID, message c.MessageID) error {
	ready := "placed:" + string(message)
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.Set(ctx, "{session:"+string(session)+"}:index", string(room), 10*time.Minute)
		tx.RPush(ctx, ready, string(session))
		tx.Expire(ctx, ready, 10*time.Second)
		return nil
	})
	return err
}
func (s *Repositories) WaitPlaced(ctx context.Context, message c.MessageID) error {
	reply, err := s.client.BLPop(ctx, 4*time.Second, "placed:"+string(message)).Result()
	if err == nil && reply[1] == "" {
		return errors.New("capacity-exhausted")
	}
	return err
}
func (s *Repositories) Room(ctx context.Context, session c.SessionID) (c.RoomID, error) {
	room, err := s.client.GetEx(ctx, "{session:"+string(session)+"}:index", 10*time.Minute).Result()
	if err == redis.Nil {
		return "", nil
	}
	return c.RoomID(room), err
}
func (s *Repositories) Admit(ctx context.Context, region c.RegionID, member *c.SyncRoomMember) error {
	if member == nil || member.Data.ConnectionID == "" || member.RegionID != region {
		return errors.New("invalid admission")
	}
	payload, _ := json.Marshal(member)
	key := "admission:" + string(region) + ":" + string(member.Data.ConnectionID)
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.RPush(ctx, key, payload)
		tx.Expire(ctx, key, 10*time.Second)
		return nil
	})
	return err
}
func (s *Repositories) Take(ctx context.Context, region c.RegionID, connection c.ConnectionID) (*c.SyncRoomMember, error) {
	values, err := s.client.BLPop(ctx, 5*time.Second, "admission:"+string(region)+":"+string(connection)).Result()
	if err != nil {
		return nil, err
	}
	var member c.SyncRoomMember
	if json.Unmarshal([]byte(values[1]), &member) != nil {
		return nil, errors.New("invalid stored admission")
	}
	return &member, nil
}
