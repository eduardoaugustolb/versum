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
		rounds := make(chan time.Duration, 3)
		done := make(chan struct{})
		go func() {
			defer close(done)
			runRetentionLoop(ctx, interval, func(context.Context) {
				rounds <- time.Since(startedAt)
			})
		}()

		synctest.Wait()
		if len(rounds) != 1 {
			t.Fatalf("expected one immediate cleanup, got %d", len(rounds))
		}
		if elapsed := <-rounds; elapsed != 0 {
			t.Fatalf("first cleanup ran after %v", elapsed)
		}

		time.Sleep(interval - time.Second)
		synctest.Wait()
		if len(rounds) != 0 {
			t.Fatal("cleanup ran again before the interval")
		}

		time.Sleep(time.Second)
		synctest.Wait()
		if len(rounds) != 1 {
			t.Fatalf("expected one more cleanup, got %d", len(rounds))
		}
		if elapsed := <-rounds; elapsed != interval {
			t.Fatalf("second cleanup ran after %v, want %v", elapsed, interval)
		}

		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("retention loop did not stop after cancellation")
		}
		if len(rounds) != 0 {
			t.Fatal("retention ran after cancellation")
		}
	})
}
