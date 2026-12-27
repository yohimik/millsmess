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
	return &Repositories{redis.NewClient(&redis.Options{Addr: addr, ContextTimeoutEnabled: true})}
}
func (s *Repositories) Close()                         { s.client.Close() }
func (s *Repositories) Ping(ctx context.Context) error { return s.client.Ping(ctx).Err() }
func (s *Repositories) Refuse(ctx context.Context, message string) error {
	ready := "placed:" + message
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.RPush(ctx, ready, "")
		tx.Expire(ctx, ready, 10*time.Second)
		return nil
	})
	return err
}
func (s *Repositories) Place(ctx context.Context, session, room, message string) error {
	ready := "placed:" + message
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.Set(ctx, "{session:"+session+"}:index", room, 10*time.Minute)
		tx.RPush(ctx, ready, session)
		tx.Expire(ctx, ready, 10*time.Second)
		return nil
	})
	return err
}
func (s *Repositories) WaitPlaced(ctx context.Context, message string) error {
	reply, err := s.client.BLPop(ctx, 4*time.Second, "placed:"+message).Result()
	if err == nil && reply[1] == "" {
		return errors.New("capacity-exhausted")
	}
	return err
}
func (s *Repositories) Room(ctx context.Context, session string) (string, error) {
	room, err := s.client.GetEx(ctx, "{session:"+session+"}:index", 10*time.Minute).Result()
	if err == redis.Nil {
		return "", nil
	}
	return room, err
}
func (s *Repositories) Admit(ctx context.Context, region string, member *c.SyncRoomMember) error {
	if member == nil || member.Data.ConnectionID == "" || string(member.RegionID) != region {
		return errors.New("invalid admission")
	}
	payload, _ := json.Marshal(member)
	key := "admission:" + region + ":" + string(member.Data.ConnectionID)
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.RPush(ctx, key, payload)
		tx.Expire(ctx, key, 10*time.Second)
		return nil
	})
	return err
}
func (s *Repositories) Take(ctx context.Context, region, connection string) (*c.SyncRoomMember, error) {
	values, err := s.client.BLPop(ctx, 5*time.Second, "admission:"+region+":"+connection).Result()
	if err != nil {
		return nil, err
	}
	var member c.SyncRoomMember
	if json.Unmarshal([]byte(values[1]), &member) != nil {
		return nil, errors.New("invalid stored admission")
	}
	return &member, nil
}
