package service

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/outbound"
	"gorm.io/gorm/clause"
)

var historyMu sync.Mutex
var sampleMu sync.Mutex

func readRotationField(tag, column string, dest any) error {
	var row model.RotationState
	result := database.GetDB().Select(column).Where("balancer = ?", tag).Limit(1).Find(&row)
	if result.Error != nil {
		return result.Error
	}
	raw := row.History
	if column == "traffic" {
		raw = row.Traffic
	}
	if raw == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), dest)
}

func writeRotationField(tag, column string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	row := model.RotationState{Balancer: tag}
	if column == "traffic" {
		row.Traffic = string(raw)
	} else {
		row.History = string(raw)
	}
	return database.GetDB().Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "balancer"}}, DoUpdates: clause.AssignmentColumns([]string{column})}).Create(&row).Error
}

func readHistory(tag string) (rotationHistory, error) {
	h := rotationHistory{}
	err := readRotationField(tag, "history", &h)
	return h, err
}

func updateHistory(tag string, fn func(*rotationHistory) error) error {
	historyMu.Lock()
	defer historyMu.Unlock()
	h, err := readHistory(tag)
	if err != nil {
		return err
	}
	if err = fn(&h); err != nil {
		return err
	}
	return writeRotationField(tag, "history", h)
}

func saveAttempt(p RotationPolicy, e RotationEvent) error {
	err := updateHistory(p.Balancer, func(h *rotationHistory) error {
		if h.ProbeURL != p.ProbeURL {
			h.Latest = nil
			h.ProbeURL = p.ProbeURL
		}
		h.record(e, true)
		return nil
	})
	if err != nil {
		logger.Warning("rotation history write failed: ", err)
	}
	return err
}

// Keep only nonzero minute deltas. First observation establishes a baseline,
// and a reset of panel counters starts accumulating from zero.
type byteSample struct{ At, Up, Down int64 }
type routeUsage struct {
	SNI                   string
	Since, Last, Up, Down int64
	Samples               []byteSample
}

const dayMS = int64(24 * time.Hour / time.Millisecond)

func (u *routeUsage) observe(now, up, down int64) {
	if u.Since != 0 {
		du, dd := up-u.Up, down-u.Down
		if du < 0 {
			du = up
		}
		if dd < 0 {
			dd = down
		}
		if du > 0 || dd > 0 {
			u.Last = now
			u.Samples = append(u.Samples, byteSample{now, du, dd})
		}
	} else {
		u.Since = now
	}
	u.Up, u.Down = up, down
	for len(u.Samples) > 0 && u.Samples[0].At <= now-dayMS {
		u.Samples = u.Samples[1:]
	}
}

func (u routeUsage) totals(now int64) (up, down int64) {
	for _, s := range u.Samples {
		if s.At > now-dayMS {
			up += s.Up
			down += s.Down
		}
	}
	return
}

func sampleRotationTraffic(now time.Time) error {
	if !sampleMu.TryLock() {
		return nil
	}
	defer sampleMu.Unlock()
	settings, err := ReadRotationSettings()
	if err != nil {
		return err
	}
	process := currentXrayProcess()
	if process == nil || !process.IsRunning() {
		return nil
	}
	cfg := process.GetConfig()
	if cfg == nil {
		return nil
	}
	var counts map[string][2]int64
	for _, policy := range settings.policies() {
		if policy.Balancer == "" {
			continue
		}
		pool, err := rotationPool(cfg, policy.Balancer)
		if err != nil {
			continue
		}
		if counts == nil {
			rows, e := (&outbound.OutboundService{}).GetOutboundsTraffic()
			if e != nil {
				return e
			}
			counts = map[string][2]int64{}
			for _, row := range rows {
				counts[row.Tag] = [2]int64{row.Up, row.Down}
			}
		}
		prev := map[string]routeUsage{}
		if err := readRotationField(policy.Balancer, "traffic", &prev); err != nil {
			return err
		}
		next := map[string]routeUsage{}
		for _, v := range pool {
			name, _ := v.identity()
			u := prev[v.tag]
			if u.SNI != name {
				u = routeUsage{SNI: name}
			}
			b, found := counts[v.tag]
			if !found {
				if u.Since != 0 {
					next[v.tag] = u
				}
				continue
			}
			u.observe(now.UnixMilli(), b[0], b[1])
			next[v.tag] = u
		}
		if process != currentXrayProcess() || cfg != process.GetConfig() {
			return errors.New("configuration changed during sampling")
		}
		if err := writeRotationField(policy.Balancer, "traffic", next); err != nil {
			return err
		}
	}
	return nil
}
