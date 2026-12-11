package sieve

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type store interface {
	put(ctx context.Context, key, value string, ttl time.Duration) error
	// take atomically removes a live value so only one caller can consume it.
	take(ctx context.Context, key string) (value string, found bool, err error)
}

const memoryCapacity = 16384

var errMemoryStoreFull = errors.New("sieve: memory capacity reached")

type memoryEntry struct {
	value     string
	expiresAt time.Time
}

type memoryStore struct {
	mu        sync.Mutex
	entries   map[string]memoryEntry
	nextSweep time.Time
}

func (s *memoryStore) ensureCapacity(now time.Time) error {
	if !now.Before(s.nextSweep) {
		for k, v := range s.entries {
			if !now.Before(v.expiresAt) {
				delete(s.entries, k)
			}
		}
		s.nextSweep = now.Add(time.Second)
	}
	if len(s.entries) >= memoryCapacity {
		return errMemoryStoreFull
	}
	return nil
}

func (s *memoryStore) put(_ context.Context, key, value string, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if err := s.ensureCapacity(now); err != nil {
		return err
	}
	s.entries[key] = memoryEntry{value: value, expiresAt: now.Add(ttl)}
	return nil
}

func (s *memoryStore) take(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.entries[key]
	delete(s.entries, key)
	if !ok || !time.Now().Before(v.expiresAt) {
		return "", false, nil
	}
	return v.value, true, nil
}

type redisStore struct {
	client redis.UniversalClient
	prefix string
}

func (s redisStore) put(ctx context.Context, key, value string, ttl time.Duration) error {
	return s.client.Set(ctx, s.prefix+key, value, ttl).Err()
}

func (s redisStore) take(ctx context.Context, key string) (string, bool, error) {
	v, err := s.client.GetDel(ctx, s.prefix+key).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	return v, err == nil, err
}
