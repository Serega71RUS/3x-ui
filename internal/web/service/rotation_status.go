package service

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service/outbound"
)

const rotationHistoryLimit = 100

type RotationProbe struct {
	Tag      string `json:"tag"`
	SNI      string `json:"sni"`
	At       int64  `json:"at"`
	Duration int64  `json:"duration"`
	OK       bool   `json:"ok"`
}
type RotationEvent struct {
	At        int64           `json:"at"`
	CheckOnly bool            `json:"checkOnly,omitempty"`
	Manual    bool            `json:"manual"`
	From      string          `json:"from"`
	To        string          `json:"to"`
	Error     string          `json:"error,omitempty"`
	Probes    []RotationProbe `json:"probes"`
}
type rotationHistory struct {
	ProbeURL            string
	Excluded            map[string]string
	Events              []RotationEvent
	Latest              map[string]RotationProbe
	LastSuccess         int64
	Successes, Failures int
}

// Called under historyMu. Completed events are immutable.
func (h *rotationHistory) record(e RotationEvent, updateProbes bool) {
	if !e.CheckOnly && e.Error == "" {
		h.Successes++
		h.LastSuccess = e.At
	} else if !e.CheckOnly {
		h.Failures++
	}
	if updateProbes {
		if h.Latest == nil {
			h.Latest = make(map[string]RotationProbe)
		}
		for _, p := range e.Probes {
			h.Latest[p.Tag] = p
		}
	}
	if len(h.Events) == rotationHistoryLimit {
		h.Events = h.Events[1:]
	}
	h.Events = append(h.Events, e)
}

type RotationRoute struct {
	Excluded bool           `json:"excluded"`
	DayUp    *int64         `json:"dayUp"`
	DayDown  *int64         `json:"dayDown"`
	LastUsed int64          `json:"lastUsed"`
	Since    int64          `json:"since"`
	Tag      string         `json:"tag"`
	SNI      string         `json:"sni"`
	ShortID  string         `json:"shortId"`
	Up       *int64         `json:"up"`
	Down     *int64         `json:"down"`
	Probe    *RotationProbe `json:"probe,omitempty"`
}
type RotationStatus struct {
	Minutes   int             `json:"minutes"`
	Enabled   bool            `json:"enabled"`
	Running   bool            `json:"running"`
	Current   string          `json:"current"`
	Next      int64           `json:"next"`
	Last      int64           `json:"last"`
	Successes int             `json:"successes"`
	Failures  int             `json:"failures"`
	Routes    []RotationRoute `json:"routes"`
	Events    []RotationEvent `json:"events"`
	Live      bool            `json:"live"`
	Updated   int64           `json:"updated"`
}

func (v variant) identity() (string, string) {
	var cfg struct {
		Stream struct {
			Reality struct {
				Name string `json:"serverName"`
				ID   string `json:"shortId"`
			} `json:"realitySettings"`
		} `json:"streamSettings"`
	}
	_ = json.Unmarshal(v.raw, &cfg)
	return cfg.Stream.Reality.Name, cfg.Stream.Reality.ID
}

// Read only the saved tag. Never run a probe or reset traffic on a UI refresh.
func (r *RotationSchedule) Status(tag string) (RotationStatus, error) {
	var status RotationStatus
	settings, err := ReadRotationSettings()
	if err != nil {
		return status, err
	}
	policies := settings.policies()
	idx := slices.IndexFunc(policies, func(p RotationPolicy) bool { return tag != "" && p.Balancer == tag })
	if idx < 0 {
		return status, errors.New("unknown rotation balancer")
	}
	policy := policies[idx]
	status.Enabled = policy.Enabled
	status.Minutes = policy.Minutes
	status.Updated = time.Now().UnixMilli()
	h, err := readHistory(tag)
	if err != nil {
		return status, err
	}
	usage := map[string]routeUsage{}
	if err := readRotationField(tag, "traffic", &usage); err != nil {
		return status, err
	}
	status.Events = append([]RotationEvent{}, h.Events...)
	status.Successes = h.Successes
	status.Failures = h.Failures
	status.Last = h.LastSuccess
	status.Routes = []RotationRoute{}
	r.mu.Lock()
	if timer := r.timers[tag]; timer != nil {
		status.Running = timer.running
		if timer.policy == policy && policy.Enabled {
			status.Next = timer.next.UnixMilli()
		}
	}
	r.mu.Unlock()
	slices.Reverse(status.Events)
	process := currentXrayProcess()
	if process == nil || !process.IsRunning() {
		return status, nil
	}
	cfg := process.GetConfig()
	pool, err := rotationPool(cfg, tag)
	if err != nil {
		return status, nil
	}
	api, err := serviceReadAPIForProcess(process.GetAPIPort(), process)
	if err != nil {
		return status, nil
	}
	info, err := api.GetBalancerInfo(tag)
	if err != nil || process != currentXrayProcess() || cfg != process.GetConfig() {
		return status, nil
	}
	status.Live = true
	status.Current = info.Override
	var policyCfg struct {
		System struct {
			Up   bool `json:"statsOutboundUplink"`
			Down bool `json:"statsOutboundDownlink"`
		} `json:"system"`
	}
	_ = json.Unmarshal(cfg.Policy, &policyCfg)
	traffic, trafficErr := (&outbound.OutboundService{}).GetOutboundsTraffic()
	counts := map[string][2]int64{}
	for _, v := range traffic {
		counts[v.Tag] = [2]int64{v.Up, v.Down}
	}
	for _, v := range pool {
		sni, id := v.identity()
		route := RotationRoute{Tag: v.tag, SNI: sni, ShortID: id}
		if bytes, ok := counts[v.tag]; ok && trafficErr == nil {
			if policyCfg.System.Up {
				route.Up = &bytes[0]
			}
			if policyCfg.System.Down {
				route.Down = &bytes[1]
			}
		}
		route.Excluded = h.Excluded[v.tag] == sni
		if probe, ok := h.Latest[v.tag]; ok && probe.SNI == sni && policy.ProbeURL == h.ProbeURL {
			route.Probe = &probe
		}
		if u, ok := usage[v.tag]; ok && u.SNI == sni {
			route.LastUsed = u.Last
			route.Since = max(u.Since, status.Updated-dayMS)
			up, down := u.totals(status.Updated)
			if policyCfg.System.Up {
				route.DayUp = &up
			}
			if policyCfg.System.Down {
				route.DayDown = &down
			}
		}
		status.Routes = append(status.Routes, route)
	}
	return status, nil
}
