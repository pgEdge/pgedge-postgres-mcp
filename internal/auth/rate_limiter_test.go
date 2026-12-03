/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package auth

import (
	"sync"
	"testing"
	"time"
)

// newRateLimiterForTest creates a rate limiter with direct time.Duration parameters
// This avoids data races from modifying fields after the cleanup goroutine starts
func newRateLimiterForTest(windowDuration, cleanupInterval time.Duration, maxAttempts int) *RateLimiter {
	rl := &RateLimiter{
		attempts:        make(map[string][]attempt),
		windowDuration:  windowDuration,
		maxAttempts:     maxAttempts,
		cleanupInterval: cleanupInterval,
		stopCleanup:     make(chan bool),
	}

	// Start background cleanup goroutine
	go rl.cleanupLoop()

	return rl
}

func TestNewRateLimiter(t *testing.T) {
	rl := NewRateLimiter(15, 10)
	if rl == nil {
		t.Fatal("Expected non-nil rate limiter")
	}

	if rl.windowDuration != 15*time.Minute {
		t.Errorf("Expected window duration of 15 minutes, got %v", rl.windowDuration)
	}

	if rl.maxAttempts != 10 {
		t.Errorf("Expected max attempts of 10, got %d", rl.maxAttempts)
	}

	// Clean up
	rl.Stop()
}

func TestRateLimiter_IsAllowed(t *testing.T) {
	rl := NewRateLimiter(1, 3) // 1 minute window, 3 attempts max
	defer rl.Stop()

	ipAddress := "192.168.1.100"

	// First 3 attempts should be allowed
	for i := 0; i < 3; i++ {
		if !rl.IsAllowed(ipAddress) {
			t.Errorf("Attempt %d should be allowed", i+1)
		}
		rl.RecordFailedAttempt(ipAddress)
	}

	// 4th attempt should be blocked
	if rl.IsAllowed(ipAddress) {
		t.Error("4th attempt should be blocked")
	}
}

func TestRateLimiter_MultipleIPs(t *testing.T) {
	rl := NewRateLimiter(1, 2) // 1 minute window, 2 attempts max
	defer rl.Stop()

	ip1 := "192.168.1.100"
	ip2 := "192.168.1.101"

	// Block IP1
	rl.RecordFailedAttempt(ip1)
	rl.RecordFailedAttempt(ip1)

	// IP1 should be blocked
	if rl.IsAllowed(ip1) {
		t.Error("IP1 should be blocked after 2 attempts")
	}

	// IP2 should still be allowed
	if !rl.IsAllowed(ip2) {
		t.Error("IP2 should be allowed (independent from IP1)")
	}
}

func TestRateLimiter_GetRemainingAttempts(t *testing.T) {
	rl := NewRateLimiter(1, 5)
	defer rl.Stop()

	ipAddress := "192.168.1.100"

	// Initially should have 5 remaining
	remaining := rl.GetRemainingAttempts(ipAddress)
	if remaining != 5 {
		t.Errorf("Expected 5 remaining attempts, got %d", remaining)
	}

	// Record 2 attempts
	rl.RecordFailedAttempt(ipAddress)
	rl.RecordFailedAttempt(ipAddress)

	// Should have 3 remaining
	remaining = rl.GetRemainingAttempts(ipAddress)
	if remaining != 3 {
		t.Errorf("Expected 3 remaining attempts, got %d", remaining)
	}

	// Record 3 more attempts
	rl.RecordFailedAttempt(ipAddress)
	rl.RecordFailedAttempt(ipAddress)
	rl.RecordFailedAttempt(ipAddress)

	// Should have 0 remaining
	remaining = rl.GetRemainingAttempts(ipAddress)
	if remaining != 0 {
		t.Errorf("Expected 0 remaining attempts, got %d", remaining)
	}
}

func TestRateLimiter_WindowExpiry(t *testing.T) {
	// Use very short window for testing (100ms)
	rl := newRateLimiterForTest(100*time.Millisecond, time.Minute, 2)
	defer rl.Stop()

	ipAddress := "192.168.1.100"

	// Record 2 attempts
	rl.RecordFailedAttempt(ipAddress)
	rl.RecordFailedAttempt(ipAddress)

	// Should be blocked
	if rl.IsAllowed(ipAddress) {
		t.Error("IP should be blocked after 2 attempts")
	}

	// Wait for window to expire
	time.Sleep(150 * time.Millisecond)

	// Should be allowed again
	if !rl.IsAllowed(ipAddress) {
		t.Error("IP should be allowed after window expiry")
	}
}

func TestRateLimiter_Cleanup(t *testing.T) {
	// Use very short window and cleanup interval for testing
	rl := newRateLimiterForTest(50*time.Millisecond, 100*time.Millisecond, 2)
	defer rl.Stop()

	ipAddress := "192.168.1.100"

	// Record an attempt
	rl.RecordFailedAttempt(ipAddress)

	// Verify it's in the map
	rl.mu.RLock()
	if len(rl.attempts) == 0 {
		t.Fatal("Expected attempts to be recorded")
	}
	rl.mu.RUnlock()

	// Wait for cleanup to run (window expiry + cleanup interval)
	time.Sleep(200 * time.Millisecond)

	// Verify cleanup removed the old entry
	rl.mu.RLock()
	if len(rl.attempts) != 0 {
		t.Error("Expected old attempts to be cleaned up")
	}
	rl.mu.RUnlock()
}

func TestRateLimiter_ConcurrentAccess(t *testing.T) {
	rl := NewRateLimiter(1, 100)
	defer rl.Stop()

	ipAddress := "192.168.1.100"

	// Test concurrent reads and writes
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func() {
			for j := 0; j < 10; j++ {
				rl.IsAllowed(ipAddress)
				rl.RecordFailedAttempt(ipAddress)
				rl.GetRemainingAttempts(ipAddress)
			}
			done <- true
		}()
	}

	// Wait for all goroutines to finish
	for i := 0; i < 10; i++ {
		<-done
	}

	// Should not panic or deadlock
}

// TestRateLimiter_ReserveConcurrent pins the burst half of
// GHSA-pc3g-fh25-w8wr: attempts still in flight must count against the
// limit, so of many concurrent reservations from one address at most
// the limit succeed. No reservation is released, which is exactly the
// state of a burst whose password checks have not yet finished.
func TestRateLimiter_ReserveConcurrent(t *testing.T) {
	t.Parallel()
	const limit, callers = 3, 40
	rl := NewRateLimiter(15, limit)
	defer rl.Stop()

	start := make(chan struct{})
	results := make(chan bool, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, ok := rl.Reserve("192.0.2.1")
			results <- ok
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	allowed := 0
	for ok := range results {
		if ok {
			allowed++
		}
	}
	if allowed != limit {
		t.Fatalf("%d of %d concurrent reservations allowed, want %d", allowed, callers, limit)
	}
	if got := rl.GetRemainingAttempts("192.0.2.1"); got != 0 {
		t.Fatalf("remaining attempts = %d, want 0", got)
	}
}

func TestRateLimiter_Reserve(t *testing.T) {
	t.Parallel()
	const ip = "192.0.2.1"

	tests := []struct {
		name string
		// run performs the scenario and returns the attempts it
		// expects to remain counted against ip.
		run func(t *testing.T, rl *RateLimiter) int
	}{
		{
			name: "failure keeps its reservation",
			run: func(t *testing.T, rl *RateLimiter) int {
				if _, ok := rl.Reserve(ip); !ok {
					t.Fatal("first reservation refused")
				}
				return 1
			},
		},
		{
			name: "refused at the limit without being counted",
			run: func(t *testing.T, rl *RateLimiter) int {
				for i := 0; i < 3; i++ {
					rl.RecordFailedAttempt(ip)
				}
				if r, ok := rl.Reserve(ip); ok || r != nil {
					t.Fatal("reservation allowed at the limit")
				}
				return 3
			},
		},
		{
			name: "release keeps recorded failures",
			run: func(t *testing.T, rl *RateLimiter) int {
				rl.RecordFailedAttempt(ip)
				rl.RecordFailedAttempt(ip)
				r, ok := rl.Reserve(ip)
				if !ok {
					t.Fatal("reservation refused")
				}
				r.Release()
				return 2
			},
		},
		{
			name: "release removes only its own reservation at the same timestamp",
			run: func(t *testing.T, rl *RateLimiter) int {
				mine, ok1 := rl.Reserve(ip)
				other, ok2 := rl.Reserve(ip)
				if !ok1 || !ok2 {
					t.Fatal("reservation refused")
				}
				// Give both entries the same timestamp, which a
				// coarse clock can produce on its own.
				rl.mu.Lock()
				same := rl.attempts[ip][0].at
				for i := range rl.attempts[ip] {
					rl.attempts[ip][i].at = same
				}
				rl.mu.Unlock()

				mine.Release()
				mine.Release() // a second release must not remove other's entry

				rl.mu.RLock()
				defer rl.mu.RUnlock()
				if got := rl.attempts[ip]; len(got) != 1 || got[0].id != other.id {
					t.Fatalf("attempts after release = %+v, want only id %d", got, other.id)
				}
				return 1
			},
		},
		{
			name: "release of every reservation empties the address",
			run: func(t *testing.T, rl *RateLimiter) int {
				r, _ := rl.Reserve(ip)
				r.Release()
				rl.mu.RLock()
				defer rl.mu.RUnlock()
				if _, exists := rl.attempts[ip]; exists {
					t.Fatal("address left in the map with no attempts")
				}
				return 0
			},
		},
		{
			name: "nil reservation release is a no-op",
			run: func(t *testing.T, rl *RateLimiter) int {
				rl.RecordFailedAttempt(ip)
				var r *Reservation
				r.Release()
				return 1
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rl := NewRateLimiter(15, 3)
			defer rl.Stop()
			want := tt.run(t, rl)
			if got := 3 - rl.GetRemainingAttempts(ip); got != want {
				t.Fatalf("attempts counted = %d, want %d", got, want)
			}
		})
	}
}

// TestRateLimiter_ReservationsExpire checks that a kept reservation
// slides out of the window like a recorded failure, and that Reserve
// prunes the expired entries it finds.
func TestRateLimiter_ReservationsExpire(t *testing.T) {
	t.Parallel()
	rl := newRateLimiterForTest(time.Minute, time.Hour, 1)
	defer rl.Stop()
	const ip = "192.0.2.1"

	if _, ok := rl.Reserve(ip); !ok {
		t.Fatal("first reservation refused")
	}
	if _, ok := rl.Reserve(ip); ok {
		t.Fatal("second reservation allowed within the window")
	}

	rl.mu.Lock()
	rl.attempts[ip][0].at = time.Now().Add(-2 * time.Minute)
	rl.mu.Unlock()

	if _, ok := rl.Reserve(ip); !ok {
		t.Fatal("reservation refused after the earlier one left the window")
	}
	rl.mu.RLock()
	defer rl.mu.RUnlock()
	if n := len(rl.attempts[ip]); n != 1 {
		t.Fatalf("%d attempts stored, want the expired one pruned", n)
	}
}
