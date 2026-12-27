package ranking

import (
	"context"
	"sync"
	"time"
)

const singleflightLoadTimeout = 10 * time.Second

type call struct {
	done chan struct{}
	val  any
	err  error
}

type group struct {
	mu sync.Mutex
	m  map[string]*call
}

func (g *group) Do(ctx context.Context, key string, fn func(context.Context) (any, error)) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	g.mu.Lock()
	if g.m == nil {
		g.m = make(map[string]*call)
	}
	c, ok := g.m[key]
	if !ok {
		c = &call{done: make(chan struct{})}
		g.m[key] = c
		// Detach from the leader's cancellation so one client disconnecting cannot fail concurrent followers.
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), singleflightLoadTimeout)
		go func() {
			defer func() {
				cancel()
				g.mu.Lock()
				delete(g.m, key)
				g.mu.Unlock()
				close(c.done)
			}()
			c.val, c.err = fn(loadCtx)
		}()
	}
	g.mu.Unlock()

	select {
	case <-c.done:
		return c.val, c.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
