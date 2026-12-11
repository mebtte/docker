package basicauthcooldown

import (
	"context"
	"sync"
	"time"
)

const defaultCooldownDuration = 3 * time.Second

type cooldownStore struct {
	mu      sync.Mutex
	clients map[string]*clientState
}

type clientState struct {
	inflight chan struct{}
	until    time.Time
}

func (s *cooldownStore) begin(ctx context.Context, client string) (*clientState, time.Duration, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		s.mu.Lock()
		if state := s.clients[client]; state != nil {
			if finished := state.inflight; finished != nil {
				s.mu.Unlock()
				// Wait for this IP's in-flight verification to publish its result.
				select {
				case <-finished:
					continue
				case <-ctx.Done():
					return nil, 0, ctx.Err()
				}
			}
			if remaining := time.Until(state.until); remaining > 0 {
				s.mu.Unlock()
				return nil, remaining, nil
			}
		}
		if s.clients == nil {
			s.clients = make(map[string]*clientState)
		}
		state := &clientState{inflight: make(chan struct{})}
		s.clients[client] = state
		s.mu.Unlock()
		return state, 0, nil
	}
}

func (s *cooldownStore) finish(client string, state *clientState, failed bool, duration time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	finished := state.inflight
	state.inflight = nil
	if failed {
		state.until = time.Now().Add(duration)
		// Expire idle entries even if this IP never sends another request.
		time.AfterFunc(duration, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.clients[client] == state {
				delete(s.clients, client)
			}
		})
	} else {
		delete(s.clients, client)
	}
	close(finished)
}
