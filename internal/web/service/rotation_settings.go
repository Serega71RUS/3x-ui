package service

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const rotationKey = "outboundRotationV1"

type RotationSettings struct {
	ExportInbound int    `json:"exportInbound"`
	ExportEmail   string `json:"exportEmail"`
	Enabled       bool   `json:"enabled"`
	Balancer      string `json:"balancer"`
	Minutes       int    `json:"minutes"`
	ProbeURL      string `json:"probeURL"`
}

func (s RotationSettings) validate() error {
	if s.ExportInbound < 0 || (s.ExportInbound == 0) != (s.ExportEmail == "") || len(s.ExportEmail) > 254 || strings.TrimSpace(s.ExportEmail) != s.ExportEmail {
		return errors.New("provide both inbound ID and client email, or neither")
	}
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
	s := RotationSettings{Minutes: 30}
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
	if err := s.validate(); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	rotationCommit.Lock()
	defer rotationCommit.Unlock()
	return (&SettingService{}).saveSetting(rotationKey, string(b))
}

// The scheduler and manual button share a single flight. Its timer is reset
// when settings change or the panel starts. There is no catch-up on restart.
type RotationSchedule struct {
	mu       sync.Mutex
	previous RotationSettings
	next     time.Time
}

var PanelRotation RotationSchedule

func (r *RotationSchedule) Run() {
	if err := r.tick(time.Now(), false); err != nil {
		logger.Warning("outbound rotation: ", err)
	}
}
func (r *RotationSchedule) RotateNow() error { return r.tick(time.Now(), true) }
func (r *RotationSchedule) tick(now time.Time, manual bool) error {
	if !r.mu.TryLock() {
		return errors.New("rotation already running")
	}
	defer r.mu.Unlock()
	// Cron schedules at whole seconds. A callback that starts a few
	// milliseconds later than the next one must not cost an extra minute.
	if !manual {
		now = now.Truncate(time.Second)
	}
	s, err := ReadRotationSettings()
	if err != nil {
		return errors.New("cannot read rotation settings")
	}
	interval := time.Duration(s.Minutes) * time.Minute
	if s != r.previous {
		r.previous = s
		r.next = now.Add(interval)
	}
	if !s.Enabled {
		if manual {
			return errors.New("rotation disabled")
		}
		return nil
	}
	if !manual && now.Before(r.next) {
		return nil
	}
	r.next = now.Add(interval)
	job := RotationJob{tag: s.Balancer, probeURL: s.ProbeURL, expected: &s}
	if err := job.rotate(job.healthy); err != nil {
		return err
	}
	logger.Info("outbound rotation: verified new target")
	return nil
}
