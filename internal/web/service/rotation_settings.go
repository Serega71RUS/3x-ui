package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const rotationKey = "outboundRotationV1"

type RotationSettings struct {
	ExportInbound     int              `json:"exportInbound"`
	ExportEmail       string           `json:"exportEmail"`
	ExportAllSNI      bool             `json:"exportAllSNI,omitempty"`
	AdditionalExports []RotationExport `json:"additionalExports"`
	// Keep the first pool inline so V1 settings remain usable without migration.
	RotationPolicy
	Additional []RotationPolicy `json:"additional"`
}

type RotationPolicy struct {
	Enabled  bool   `json:"enabled"`
	Balancer string `json:"balancer"`
	Minutes  int    `json:"minutes"`
	ProbeURL string `json:"probeURL"`
}

func (s RotationSettings) validate() error {
	if s.ExportInbound < 0 || (s.ExportInbound == 0) != (s.ExportEmail == "") || len(s.ExportEmail) > 254 || strings.TrimSpace(s.ExportEmail) != s.ExportEmail {
		return errors.New("provide both inbound ID and client email, or neither")
	}
	seenExports := map[exportPair]bool{{s.ExportInbound, s.ExportEmail}: true}
	for _, r := range s.AdditionalExports {
		if r.Inbound <= 0 || r.Email == "" || len(r.Email) > 254 || strings.TrimSpace(r.Email) != r.Email {
			return errors.New("invalid rotation export client")
		}
		key := exportPair{r.Inbound, r.Email}
		if seenExports[key] {
			return errors.New("duplicate rotation export client")
		}
		seenExports[key] = true
	}
	seen := make(map[string]bool)
	for i, p := range s.policies() {
		if i > 0 && p.Balancer == "" {
			return errors.New("additional balancer tag required")
		}
		if seen[p.Balancer] {
			return errors.New("duplicate rotation balancer")
		}
		seen[p.Balancer] = true
		if err := p.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (s RotationSettings) policies() []RotationPolicy {
	return append([]RotationPolicy{s.RotationPolicy}, s.Additional...)
}

func (s RotationSettings) contains(p RotationPolicy) bool {
	for _, candidate := range s.policies() {
		if candidate == p {
			return true
		}
	}
	return false
}

func (s RotationPolicy) validate() error {
	if s.Minutes < 1 || s.Minutes > 1440 {
		return errors.New("rotation interval must be 1–1440 minutes")
	}
	if len(s.Balancer) > 256 || strings.TrimSpace(s.Balancer) != s.Balancer || s.Enabled && s.Balancer == "" {
		return errors.New("invalid balancer tag")
	}
	if s.Enabled || s.ProbeURL != "" {
		u, err := url.Parse(s.ProbeURL)
		if err != nil || len(s.ProbeURL) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
			return errors.New("use a public HTTPS probe URL without credentials, query or fragment")
		}
	}
	return nil
}

func ReadRotationSettings() (RotationSettings, error) {
	s := RotationSettings{RotationPolicy: RotationPolicy{Minutes: 30}}
	db := database.GetDB()
	if db == nil {
		return s, nil
	}
	raw, found, err := settingsCache.get(db, rotationKey)
	if err != nil || !found {
		return s, err
	}
	if err = json.Unmarshal([]byte(raw), &s); err != nil {
		return RotationSettings{}, errors.New("invalid stored rotation settings")
	}
	return s, s.validate()
}

// Serialize the settings write with the commit phase, not the HTTPS probe.
var rotationCommit sync.Mutex

func SaveRotationSettings(s RotationSettings) error {
	rotationCommit.Lock()
	defer rotationCommit.Unlock()
	// Older clients omit the lists. Only an explicit [] clears a list.
	if s.Additional == nil || s.AdditionalExports == nil {
		previous, err := ReadRotationSettings()
		if err != nil {
			return err
		}
		if s.Additional == nil {
			s.Additional = previous.Additional
		}
		if s.AdditionalExports == nil {
			s.AdditionalExports = previous.AdditionalExports
		}
	}
	if err := s.validate(); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := (&SettingService{}).saveSetting(rotationKey, string(b)); err != nil {
		return err
	}
	InvalidateSubData()
	return nil
}

// Per-tag state survives reordering. Never hold the schedule lock during HTTPS.
type rotationTimer struct {
	rotationHistory
	policy  RotationPolicy
	next    time.Time
	running bool
	cursor  *rotationCursor
}

type RotationSchedule struct {
	mu     sync.Mutex
	timers map[string]*rotationTimer
}

var PanelRotation RotationSchedule

func (r *RotationSchedule) Run() {
	if err := r.tick(time.Now(), false); err != nil {
		logger.Warning("outbound rotation: ", err)
	}
}
func (r *RotationSchedule) RotateNow() error { return r.RotateBalancer("") }
func (r *RotationSchedule) RotateBalancer(tag string) error {
	return r.run(time.Now(), true, tag, applyRotation)
}
func (r *RotationSchedule) tick(now time.Time, manual bool) error {
	return r.run(now, manual, "", applyRotation)
}
func applyRotation(p RotationPolicy, cursor *rotationCursor, event *RotationEvent) error {
	job := RotationJob{tag: p.Balancer, probeURL: p.ProbeURL, expected: &p, cursor: cursor, event: event}
	if err := job.rotate(job.healthy); err != nil {
		return err
	}
	logger.Infof("outbound rotation: verified new target for %q", p.Balancer)
	return nil
}
func (r *RotationSchedule) run(now time.Time, manual bool, tag string, rotate func(RotationPolicy, *rotationCursor, *RotationEvent) error) error {
	// Cron callbacks can start a few milliseconds later than the next one.
	if !manual {
		now = now.Truncate(time.Second)
	}
	r.mu.Lock()
	s, err := ReadRotationSettings()
	if err != nil {
		r.mu.Unlock()
		return errors.New("cannot read rotation settings")
	}
	if manual && tag == "" {
		tag = s.Balancer
	}
	active := make(map[string]*rotationTimer)
	var due []RotationPolicy
	for _, p := range s.policies() {
		t := r.timers[p.Balancer]
		if t == nil {
			t = &rotationTimer{}
		}
		active[p.Balancer] = t
		if t.policy != p {
			if t.policy.ProbeURL != p.ProbeURL {
				t.latest = nil
			}
			t.policy = p
			t.cursor = &rotationCursor{}
			t.next = now.Add(time.Duration(p.Minutes) * time.Minute)
		}
		if !p.Enabled || (manual && p.Balancer != tag) {
			continue
		}
		if manual || !now.Before(t.next) {
			due = append(due, p)
		}
	}
	for k, t := range r.timers {
		if t.running && active[k] == nil {
			active[k] = t
		}
	}
	r.timers = active
	r.mu.Unlock()
	if manual && len(due) == 0 {
		return errors.New("rotation disabled or unknown balancer")
	}
	var failures []error
	for _, p := range due {
		r.mu.Lock()
		t := r.timers[p.Balancer]
		if t == nil || t.policy != p || t.running || (!manual && now.Before(t.next)) {
			r.mu.Unlock()
			if manual {
				return errors.New("rotation busy or settings changed")
			}
			continue
		}
		cursor := t.cursor
		t.running = true
		t.next = now.Add(time.Duration(p.Minutes) * time.Minute)
		r.mu.Unlock()
		err := func() error {
			event := RotationEvent{Manual: manual}
			defer func() { r.mu.Lock(); t.running = false; r.mu.Unlock() }()
			err := rotate(p, cursor, &event)
			event.At = time.Now().UnixMilli()
			if err != nil {
				event.Error = err.Error()
			}
			r.mu.Lock()
			t.record(event, t.policy.ProbeURL == p.ProbeURL)
			r.mu.Unlock()
			return err
		}()
		if err != nil {
			if manual {
				return err
			}
			failures = append(failures, fmt.Errorf("%q: %w", p.Balancer, err))
		}
	}
	return errors.Join(failures...)
}
