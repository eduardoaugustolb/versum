package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestRetentionLoopRunsImmediatelyRepeatsAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		const interval = time.Hour
		startedAt := time.Now()
		var rounds []time.Duration
		done := make(chan struct{})
		go func() {
			defer close(done)
			runRetentionLoop(ctx, interval, func(context.Context) {
				rounds = append(rounds, time.Since(startedAt))
			})
		}()

		synctest.Wait()
		if len(rounds) != 1 || rounds[0] != 0 {
			t.Fatalf("expected one immediate cleanup, got %v", rounds)
		}

		time.Sleep(interval - time.Second)
		synctest.Wait()
		if len(rounds) != 1 {
			t.Fatalf("cleanup ran again before the interval: %v", rounds)
		}

		time.Sleep(time.Second)
		synctest.Wait()
		if len(rounds) != 2 || rounds[1] != interval {
			t.Fatalf("expected a second cleanup after %v, got %v", interval, rounds)
		}

		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("retention loop did not stop after cancellation")
		}
		if len(rounds) != 2 {
			t.Fatalf("retention ran after cancellation: %v", rounds)
		}
	})
}
