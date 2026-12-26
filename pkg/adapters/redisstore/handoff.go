// Package redisstore implements transient placement and admission handoffs.
package redisstore

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

type Store struct{ client *redis.Client }

func Open(addr string) *Store {
	return &Store{redis.NewClient(&redis.Options{Addr: addr, ContextTimeoutEnabled: true})}
}
func (s *Store) Close()                         { s.client.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.client.Ping(ctx).Err() }
func (s *Store) RegisterLimit(ctx context.Context, engine string, limit int) error {
	return s.client.Set(ctx, "engine:"+engine+":maxSessions", limit, 0).Err()
}
func (s *Store) SessionLimit(ctx context.Context, engine string) (int, error) {
	return s.client.Get(ctx, "engine:"+engine+":maxSessions").Int()
}
func (s *Store) Refuse(ctx context.Context, message string) error {
	ready := "placed:" + message
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.RPush(ctx, ready, "")
		tx.Expire(ctx, ready, 10*time.Second)
		return nil
	})
	return err
}
func (s *Store) Place(ctx context.Context, session, room, message string) error {
	ready := "placed:" + message
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.Set(ctx, "{session:"+session+"}:index", room, 10*time.Minute)
		tx.RPush(ctx, ready, session)
		tx.Expire(ctx, ready, 10*time.Second)
		return nil
	})
	return err
}
func (s *Store) WaitPlaced(ctx context.Context, message string) error {
	reply, err := s.client.BLPop(ctx, 4*time.Second, "placed:"+message).Result()
	if err == nil && reply[1] == "" {
		return errors.New("capacity-exhausted")
	}
	return err
}
func (s *Store) Room(ctx context.Context, session string) (string, error) {
	room, err := s.client.GetEx(ctx, "{session:"+session+"}:index", 10*time.Minute).Result()
	if err == redis.Nil {
		return "", nil
	}
	return room, err
}
func (s *Store) Admit(ctx context.Context, region, connection string, payload []byte) error {
	key := "admission:" + region + ":" + connection
	_, err := s.client.TxPipelined(ctx, func(tx redis.Pipeliner) error {
		tx.RPush(ctx, key, payload)
		tx.Expire(ctx, key, 10*time.Second)
		return nil
	})
	return err
}
func (s *Store) Take(ctx context.Context, region, connection string) ([]byte, error) {
	values, err := s.client.BLPop(ctx, 5*time.Second, "admission:"+region+":"+connection).Result()
	if err != nil {
		return nil, err
	}
	return []byte(values[1]), nil
}
