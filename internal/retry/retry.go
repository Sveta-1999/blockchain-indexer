package retry

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"time"
)

// Do calls fn until it succeeds, the attempts run out, or ctx is cancelled.
// Between tries it waits base, 2×base, 4×base, … plus a little random "jitter".
func Do(ctx context.Context, attempts int, base time.Duration, fn func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = fn(); err == nil {
			return nil // success
		}
		if ctx.Err() != nil {
			return ctx.Err() // shutting down: don't retry, don't log noise
		}
		if i == attempts-1 {
			break // that was the last attempt
		}

		delay := base * time.Duration(1<<i)                     // base × 2^i: 0.5s, 1s, 2s, 4s…                                     // base × 2^i: 0.5s, 1s, 2s, 4s…
		delay += time.Duration(rand.Int64N(int64(delay)/2 + 1)) // + up to 50% jitter
		log.Printf("attempt %d/%d failed: %v — retrying in %s", i+1, attempts, err, delay.Round(time.Millisecond))

		select {
		case <-time.After(delay): // wait…
		case <-ctx.Done(): // …unless Ctrl+C comes first
			return ctx.Err()
		}
	}
	return fmt.Errorf("after %d attempts: %w", attempts, err)
}
