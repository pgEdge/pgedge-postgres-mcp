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
	"time"
)

// RateLimiter tracks failed authentication attempts per IP address
// Uses a sliding window approach to limit brute force attacks
type RateLimiter struct {
	mu              sync.RWMutex
	attempts        map[string][]attempt // IP address -> failed or in-flight attempts
	nextID          uint64               // Identifies the next reservation; guarded by mu
	windowDuration  time.Duration        // Time window for rate limiting
	maxAttempts     int                  // Maximum attempts allowed per window
	cleanupInterval time.Duration        // How often to clean up old entries
	stopCleanup     chan bool            // Channel to signal cleanup goroutine to stop
}

// attempt is one entry counted against an address's limit. The id is
// non-zero only for an entry created by Reserve, so that the
// reservation can later remove exactly that entry and no other, even
// when another entry carries the same timestamp.
type attempt struct {
	at time.Time
	id uint64
}

// Reservation is an attempt counted against an address's limit by
// Reserve whilst the credential check it guards is still running.
type Reservation struct {
	rl *RateLimiter
	ip string
	id uint64
}

// NewRateLimiter creates a new rate limiter with the specified parameters
// cleanupInterval specifies how often to clean up old entries (0 = default of 1 minute)
func NewRateLimiter(windowMinutes int, maxAttempts int, cleanupInterval ...time.Duration) *RateLimiter {
	cleanup := time.Minute // default to 1 minute
	if len(cleanupInterval) > 0 && cleanupInterval[0] > 0 {
		cleanup = cleanupInterval[0]
	}

	rl := &RateLimiter{
		attempts:        make(map[string][]attempt),
		windowDuration:  time.Duration(windowMinutes) * time.Minute,
		maxAttempts:     maxAttempts,
		cleanupInterval: cleanup,
		stopCleanup:     make(chan bool),
	}

	// Start background cleanup goroutine
	go rl.cleanupLoop()

	return rl
}

// IsAllowed checks if an IP address is allowed to make an authentication attempt
// Returns true if the IP has not exceeded the rate limit
func (rl *RateLimiter) IsAllowed(ipAddress string) bool {
	rl.mu.RLock()
	defer rl.mu.RUnlock()

	attempts, exists := rl.attempts[ipAddress]
	if !exists {
		return true
	}

	// Count attempts within the time window
	cutoff := time.Now().Add(-rl.windowDuration)
	validAttempts := 0
	for _, a := range attempts {
		if a.at.After(cutoff) {
			validAttempts++
		}
	}

	return validAttempts < rl.maxAttempts
}

// RecordFailedAttempt records a failed authentication attempt for an IP address
func (rl *RateLimiter) RecordFailedAttempt(ipAddress string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.attempts[ipAddress] = append(rl.attempts[ipAddress], attempt{at: time.Now()})
}

// Reserve atomically checks whether an address may make an
// authentication attempt and, if so, counts the attempt against the
// address's limit straight away, returning ok as false when the limit
// has been reached. Login paths use it in place of IsAllowed followed by
// RecordFailedAttempt: with that pair, every request that passed the
// check before the first failure was recorded went on to the password
// check, so a burst of concurrent guesses was never limited.
//
// A failed attempt keeps its reservation, which then ages out of the
// window like any recorded failure. A successful one calls Release,
// which removes that reservation alone and leaves every other entry for
// the address in place.
func (rl *RateLimiter) Reserve(ipAddress string) (*Reservation, bool) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	valid := pruneAttempts(rl.attempts[ipAddress], now.Add(-rl.windowDuration))
	if len(valid) >= rl.maxAttempts {
		rl.storeAttempts(ipAddress, valid)
		return nil, false
	}

	rl.nextID++
	id := rl.nextID
	rl.attempts[ipAddress] = append(valid, attempt{at: now, id: id})
	return &Reservation{rl: rl, ip: ipAddress, id: id}, true
}

// Release removes the reservation from its address's attempts, after
// the attempt it guarded has succeeded. It is safe to call on a nil
// Reservation, and more than once.
func (r *Reservation) Release() {
	if r == nil {
		return
	}
	rl := r.rl
	rl.mu.Lock()
	defer rl.mu.Unlock()

	attempts := rl.attempts[r.ip]
	for i, a := range attempts {
		if a.id == r.id {
			rl.storeAttempts(r.ip, append(attempts[:i:i], attempts[i+1:]...))
			return
		}
	}
}

// pruneAttempts returns the attempts newer than cutoff, reusing the
// slice's backing array. The caller must hold the write lock.
func pruneAttempts(attempts []attempt, cutoff time.Time) []attempt {
	valid := attempts[:0]
	for _, a := range attempts {
		if a.at.After(cutoff) {
			valid = append(valid, a)
		}
	}
	return valid
}

// storeAttempts replaces an address's attempts, removing the address
// from the map when none remain. The caller must hold the write lock.
func (rl *RateLimiter) storeAttempts(ipAddress string, attempts []attempt) {
	if len(attempts) == 0 {
		delete(rl.attempts, ipAddress)
		return
	}
	rl.attempts[ipAddress] = attempts
}

// cleanupLoop periodically removes old entries that are outside the time window
func (rl *RateLimiter) cleanupLoop() {
	ticker := time.NewTicker(rl.cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			rl.cleanup()
		case <-rl.stopCleanup:
			return
		}
	}
}

// cleanup removes old attempts that are outside the time window
func (rl *RateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	cutoff := time.Now().Add(-rl.windowDuration)

	for ip, attempts := range rl.attempts {
		rl.storeAttempts(ip, pruneAttempts(attempts, cutoff))
	}
}

// Stop stops the cleanup goroutine
// Should be called when shutting down the server
func (rl *RateLimiter) Stop() {
	close(rl.stopCleanup)
}

// GetRemainingAttempts returns the number of attempts remaining for an IP address
// Returns -1 if unlimited (no attempts recorded yet)
func (rl *RateLimiter) GetRemainingAttempts(ipAddress string) int {
	rl.mu.RLock()
	defer rl.mu.RUnlock()

	attempts, exists := rl.attempts[ipAddress]
	if !exists {
		return rl.maxAttempts
	}

	// Count attempts within the time window
	cutoff := time.Now().Add(-rl.windowDuration)
	validAttempts := 0
	for _, a := range attempts {
		if a.at.After(cutoff) {
			validAttempts++
		}
	}

	remaining := rl.maxAttempts - validAttempts
	if remaining < 0 {
		return 0
	}
	return remaining
}
