package service

import (
	"errors"
	"slices"
	"sync"
	"time"
)

func isExcluded(v variant, excluded map[string]string) bool {
	name, ok := excluded[v.tag]
	if !ok {
		return false
	}
	sni, _ := v.identity()
	return name == sni
}

// Retain the current override as the cursor anchor even if it was just excluded.
// nextVariant skips the anchor, so excluding it never forces a live switch.
func eligibleRoutes(pool []variant, current string, excluded map[string]string) []variant {
	if len(excluded) == 0 {
		return pool
	}
	return slices.DeleteFunc(slices.Clone(pool), func(v variant) bool { return v.tag != current && isExcluded(v, excluded) })
}

func (h *rotationHistory) setExcluded(pool []variant, v variant, exclude bool) error {
	if !exclude {
		delete(h.Excluded, v.tag)
		return nil
	}
	if h.Excluded == nil {
		h.Excluded = map[string]string{}
	}
	next := 0
	for _, candidate := range pool {
		if candidate.tag != v.tag && !isExcluded(candidate, h.Excluded) {
			next++
		}
	}
	if next < 2 {
		return errors.New("keep at least two eligible routes")
	}
	h.Excluded[v.tag], _ = v.identity()
	return nil
}

var manualProbe sync.Mutex

// Only saved policies and live outbounds can supply the probe destination.
func (r *RotationSchedule) RouteAction(tag, route, name, action string) error {
	if tag == "" || route == "" || name == "" {
		return errPool
	}
	settings, err := ReadRotationSettings()
	if err != nil {
		return err
	}
	policies := settings.policies()
	idx := slices.IndexFunc(policies, func(p RotationPolicy) bool { return p.Balancer == tag })
	if idx < 0 {
		return errors.New("unknown rotation balancer")
	}
	policy := policies[idx]
	p := currentXrayProcess()
	if p == nil || !p.IsRunning() {
		return ErrXrayNotRunning
	}
	cfg := p.GetConfig()
	pool, err := rotationPool(cfg, tag)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(pool, func(v variant) bool { return v.tag == route })
	if i < 0 {
		return errPool
	}
	v := pool[i]
	if sni, _ := v.identity(); sni != name {
		return errPool
	}
	event := RotationEvent{Manual: true, CheckOnly: true}
	switch action {
	case "check":
		if policy.ProbeURL == "" {
			return errors.New("missing probe URL")
		}
		if !manualProbe.TryLock() {
			return errors.New("another manual check is running")
		}
		defer manualProbe.Unlock()
		job := RotationJob{probeURL: policy.ProbeURL}
		start := time.Now()
		ok := job.healthy(cfg, v)
		event.At = time.Now().UnixMilli()
		event.Probes = []RotationProbe{{Tag: route, SNI: name, At: event.At, Duration: time.Since(start).Milliseconds(), OK: ok}}
		if !ok {
			event.Error = "HTTPS check failed"
		}
	case "exclude", "include":
	default:
		return errors.New("unknown route action")
	}
	rotationCommit.Lock()
	defer rotationCommit.Unlock()
	latest, err := ReadRotationSettings()
	if err != nil || !latest.contains(policy) || currentXrayProcess() != p || !p.IsRunning() || p.GetConfig() != cfg {
		return errors.New("configuration changed, refresh routes")
	}
	if action == "check" {
		return saveAttempt(policy, event)
	}
	return updateHistory(tag, func(h *rotationHistory) error { return h.setExcluded(pool, v, action == "exclude") })
}
