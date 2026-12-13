package operations

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestApprovalIsBoundToSessionIncidentAndExpiration(t *testing.T) {
	var approvals Approvals
	now := time.Now()
	plan, err := approvals.Issue("current", "incident", "example.service", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := approvals.Claim(plan.ID, "other", plan.IncidentID, now); !errors.Is(err, ErrStale) {
		t.Errorf("different session returned %v", err)
	}
	if _, _, err := approvals.Claim(plan.ID, plan.SessionID, "another", now); !errors.Is(err, ErrStale) {
		t.Errorf("different incident returned %v", err)
	}
	if _, _, err := approvals.Claim(plan.ID, plan.SessionID, plan.IncidentID, plan.ExpiresAt); !errors.Is(err, ErrStale) {
		t.Errorf("expired approval returned %v", err)
	}
}

func TestApprovalClaimIsSingleUseAndThrottlesUnit(t *testing.T) {
	var approvals Approvals
	now := time.Now()
	plan, err := approvals.Issue("session-a", "incident", "example.service", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := approvals.Issue("session-b", "incident", "example.service", now)
	if err != nil {
		t.Fatal(err)
	}
	var claims atomic.Int64
	var group sync.WaitGroup
	for range 16 {
		group.Go(func() {
			_, finish, err := approvals.Claim(plan.ID, plan.SessionID, plan.IncidentID, now)
			if err == nil {
				claims.Add(1)
				finish(now, true)
			} else if !errors.Is(err, ErrStale) {
				t.Errorf("replayed approval returned %v", err)
			}
		})
	}
	group.Wait()
	if claims.Load() != 1 {
		t.Fatalf("approval consumed %d times", claims.Load())
	}
	if _, _, err := approvals.Claim(second.ID, second.SessionID, second.IncidentID, now); !errors.Is(err, ErrBusy) {
		t.Errorf("unit cooldown returned %v", err)
	}
	_, finish, err := approvals.Claim(second.ID, second.SessionID, second.IncidentID, now.Add(cooldown))
	if err != nil {
		t.Fatal(err)
	}
	finish(now.Add(cooldown), false)
}
