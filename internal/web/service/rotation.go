package service

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service/outbound"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// RotationJob operates on one dedicated balancer. Its selector must match
// only the equivalent variants of a single VLESS account.
type RotationJob struct {
	tag      string
	probeURL string
	expected *RotationPolicy
}

type variant struct {
	tag string
	raw json.RawMessage
}

var errPool = errors.New("expected one dedicated selector and 2-3 equivalent XHTTP REALITY routes")

func rotationPool(cfg *xray.Config, tag string) ([]variant, error) {
	var routing struct {
		Balancers []struct {
			Tag      string
			Selector []string
		}
	}
	var obs []json.RawMessage
	if cfg == nil || json.Unmarshal(cfg.RouterConfig, &routing) != nil || json.Unmarshal(cfg.OutboundConfigs, &obs) != nil {
		return nil, errPool
	}
	prefix := ""
	for _, b := range routing.Balancers {
		if b.Tag == tag {
			if prefix != "" || len(b.Selector) != 1 || strings.TrimSpace(b.Selector[0]) == "" {
				return nil, errPool
			}
			prefix = b.Selector[0]
		}
	}
	if prefix == "" {
		return nil, errPool
	}
	var pool []variant
	var base map[string]any
	names := map[string]bool{}
	for i, raw := range obs {
		var ob map[string]any
		if json.Unmarshal(raw, &ob) != nil {
			return nil, errPool
		}
		name, _ := ob["tag"].(string)
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		stream, _ := ob["streamSettings"].(map[string]any)
		r, _ := stream["realitySettings"].(map[string]any)
		sni, _ := r["serverName"].(string)
		if i == 0 || ob["protocol"] != "vless" || stream["network"] != "xhttp" || stream["security"] != "reality" || sni == "" || names[sni] {
			return nil, errPool
		}
		names[sni] = true
		delete(ob, "tag")
		delete(r, "serverName")
		delete(r, "shortId")
		if base == nil {
			base = ob
		} else if !reflect.DeepEqual(base, ob) {
			return nil, errPool
		}
		for _, v := range pool {
			if v.tag == name {
				return nil, errPool
			}
		}
		pool = append(pool, variant{name, raw})
	}
	if len(pool) < 2 || len(pool) > 3 {
		return nil, errPool
	}
	slices.SortFunc(pool, func(a, b variant) int { return strings.Compare(a.tag, b.tag) })
	return pool, nil
}

func nextVariant(pool []variant, current string, healthy func(variant) bool) (string, error) {
	start := -1
	if current != "" {
		start = slices.IndexFunc(pool, func(v variant) bool { return v.tag == current })
		if start < 0 {
			return "", errors.New("override outside rotation pool")
		}
	}
	for step := 1; step <= len(pool); step++ {
		v := pool[(start+step)%len(pool)]
		if v.tag != current && healthy(v) {
			return v.tag, nil
		}
	}
	return "", errors.New("no healthy alternative, keeping current route")
}

func (j *RotationJob) healthy(cfg *xray.Config, v variant) bool {
	result, err := (&outbound.OutboundService{}).TestOutbound(string(v.raw), j.probeURL, string(cfg.OutboundConfigs), "real", cfg.DNSConfig)
	return err == nil && result != nil && result.Success && result.HTTPStatus >= 200 && result.HTTPStatus < 300
}

// Never hold the lifecycle lock during a network probe. Compare process,
// snapshot and live override again before committing the change.
func (j *RotationJob) rotate(probe func(*xray.Config, variant) bool) error {
	p := currentXrayProcess()
	if p == nil || !p.IsRunning() {
		return ErrXrayNotRunning
	}
	cfg := p.GetConfig()
	pool, err := rotationPool(cfg, j.tag)
	if err != nil {
		return err
	}
	api, err := serviceReadAPIForProcess(p.GetAPIPort(), p)
	if err != nil {
		return errors.New("rotation API unavailable")
	}
	before, err := api.GetBalancerInfo(j.tag)
	if err != nil {
		return errors.New("cannot read balancer")
	}
	target, err := nextVariant(pool, before.Override, func(v variant) bool { return probe(cfg, v) })
	if err != nil {
		return err
	}
	rotationCommit.Lock()
	defer rotationCommit.Unlock()
	if j.expected != nil {
		latest, e := ReadRotationSettings()
		if e != nil || !latest.contains(*j.expected) {
			return errors.New("rotation settings changed during probe")
		}
	}
	lock.Lock()
	defer lock.Unlock()
	if p != currentXrayProcess() || !p.IsRunning() || p.GetConfig() != cfg {
		return errors.New("configuration changed during probe")
	}
	live, err := api.GetBalancerInfo(j.tag)
	if err != nil || live.Override != before.Override {
		return errors.New("override changed during probe")
	}
	resolved, err := resolveOverrideTarget(cfg, target)
	if err != nil || resolved != target {
		return errPool
	}
	if err := balancerOverrides.set(p, api, j.tag, target); err != nil {
		return errors.New("cannot set balancer override")
	}
	after, err := api.GetBalancerInfo(j.tag)
	if err != nil || after.Override != target {
		return errors.New("override result unconfirmed")
	}
	return nil
}
