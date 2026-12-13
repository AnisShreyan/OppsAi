package operations

import (
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

const (
	expiration     = 2 * time.Minute
	cooldown       = 30 * time.Second
	maxPending     = 128
	maxPerSession  = 8
	maxActiveUnits = 32
)

var (
	ErrStale = errors.New("approval is expired, already used, or belongs to another session")
	ErrBusy  = errors.New("too many pending approvals or the service is in a restart cooldown")
)

// Restart binds a single use of the systemd restart operation to its evidence,
// target, incident and originating dashboard session.
type Restart struct {
	ID         string
	SessionID  string
	IncidentID string
	Unit       string
	ExpiresAt  time.Time
}

type unitClaim struct {
	active bool
	until  time.Time
}

type Approvals struct {
	mu      sync.Mutex
	pending map[string]Restart
	units   map[string]unitClaim
}

func (a *Approvals) Issue(sessionID, incidentID, unit string, now time.Time) (Restart, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(now)
	count := 0
	for _, pending := range a.pending {
		if pending.SessionID != sessionID {
			continue
		}
		if pending.IncidentID == incidentID && pending.Unit == unit {
			return pending, nil
		}
		count++
	}
	if len(a.pending) >= maxPending || count >= maxPerSession {
		return Restart{}, ErrBusy
	}
	if a.pending == nil {
		a.pending = make(map[string]Restart)
	}
	result := Restart{ID: rand.Text(), SessionID: sessionID, IncidentID: incidentID, Unit: unit, ExpiresAt: now.Add(expiration)}
	a.pending[result.ID] = result
	return result, nil
}

// Claim consumes the approved operation before any writes. The returned
// function releases the per-unit guard and starts a cooldown if dispatched.
func (a *Approvals) Claim(id, sessionID, incidentID string, now time.Time) (Restart, func(time.Time, bool), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(now)
	plan, exists := a.pending[id]
	if !exists || plan.SessionID != sessionID || plan.IncidentID != incidentID {
		return Restart{}, nil, ErrStale
	}
	if _, inUse := a.units[plan.Unit]; inUse || len(a.units) >= maxActiveUnits {
		return Restart{}, nil, ErrBusy
	}
	delete(a.pending, id)
	if a.units == nil {
		a.units = make(map[string]unitClaim)
	}
	a.units[plan.Unit] = unitClaim{active: true}
	finish := func(now time.Time, dispatched bool) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if dispatched {
			a.units[plan.Unit] = unitClaim{until: now.Add(cooldown)}
		} else {
			delete(a.units, plan.Unit)
		}
	}
	return plan, finish, nil
}

func (a *Approvals) prune(now time.Time) {
	for id, plan := range a.pending {
		if !plan.ExpiresAt.After(now) {
			delete(a.pending, id)
		}
	}
	for unit, claim := range a.units {
		if !claim.active && !claim.until.After(now) {
			delete(a.units, unit)
		}
	}
}
