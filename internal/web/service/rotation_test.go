package service

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestRotationOptIn(t *testing.T) {
	setupSettingTestDB(t)
	s, e := ReadRotationSettings()
	if e != nil || s.Enabled || s.Minutes != 30 {
		t.Fatal("bad defaults")
	}
	r := RotationSchedule{}
	if r.RotateNow() == nil {
		t.Fatal("rotation enabled by default")
	}
	s.Enabled = true
	s.Balancer = "b1"
	for _, u := range []string{"", "http://probe.test", "https://user:pass@probe.test", "https://probe.test/?token=example"} {
		s.ProbeURL = u
		if SaveRotationSettings(s) == nil {
			t.Fatal("accepted invalid probe")
		}
	}
	s.ProbeURL = "https://probe.test/"
	s.Minutes = 0
	if SaveRotationSettings(s) == nil {
		t.Fatal("accepted tight loop")
	}
	s.Minutes = 30
	if err := SaveRotationSettings(s); err != nil {
		t.Fatal(err)
	}
	if got, e := ReadRotationSettings(); e != nil || got != s {
		t.Fatal("settings not persisted")
	}
	now := time.Unix(1800000000, 0)
	late := now.Add(20 * time.Millisecond)
	if r.tick(late, false) != nil || r.tick(now.Add(29*time.Minute), false) != nil {
		t.Fatal("premature rotation")
	}
	for i := 1; i <= 3; i++ {
		next := now.Add(time.Duration(i)*30*time.Minute + time.Duration(10-i)*time.Millisecond)
		if r.tick(next, false) != ErrXrayNotRunning {
			t.Fatal("expected rotation attempt despite subsecond cron jitter", i)
		}
	}
}

func TestRotationSubscriptionRefresh(t *testing.T) {
	setupSettingTestDB(t)
	pbk := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	id := serveOutboundSubscription(t, "pool", func(n int) string {
		var links []string
		for i, s := range []string{"a", "b", "c"} {
			if n == 3 && i == 2 {
				s = "d"
			}
			links = append(links, fmt.Sprintf("vless://00000000-0000-4000-8000-000000000000@fin.example.test:443?security=reality&type=xhttp&pbk=%s&fp=chrome&sni=%s.test&sid=%02x#%s", pbk, s, i, s))
		}
		return strings.Join(links, "\n")
	})
	svc := OutboundSubscriptionService{}
	for i, want := range []bool{true, false, true} {
		sub, err := svc.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		obs, changed, err := svc.fetchAndStore(sub)
		if err != nil || changed != want || len(obs) != 3 {
			t.Fatalf("refresh %d: changed=%v size=%d err=%v", i, changed, len(obs), err)
		}
		cfg := balancerTestConfig{outbounds: allBalancerTestOutbounds}.build(t, 12345)
		cfg.RouterConfig = []byte(`{"balancers":[{"tag":"b1","selector":["pool-"]}]}`)
		cfg.OutboundConfigs = mustJSON(t, append([]any{map[string]any{"tag": "stop", "protocol": "blackhole"}}, obs...))
		pool, err := rotationPool(cfg, "b1")
		if err != nil {
			t.Fatal(err)
		}
		got, err := nextVariant(pool, "pool-a", func(v variant) bool { return v.tag != "pool-b" })
		if err != nil || got != "pool-c" {
			t.Fatal("failed to skip unavailable target")
		}
		if _, err := nextVariant(pool, "pool-a", func(variant) bool { return false }); err == nil {
			t.Fatal("all unhealthy")
		}
		if _, err := nextVariant(pool, "other", func(variant) bool { return true }); err == nil {
			t.Fatal("external override")
		}
		var bad []map[string]any
		if err := json.Unmarshal(cfg.OutboundConfigs, &bad); err != nil {
			t.Fatal(err)
		}
		bad[2]["settings"].(map[string]any)["address"] = "elsewhere.test"
		cfg.OutboundConfigs = mustJSON(t, bad)
		if _, err := rotationPool(cfg, "b1"); err == nil {
			t.Fatal("mixed endpoints")
		}
	}
}

func TestRotationRejectUnrelatedRoutes(t *testing.T) {
	cfg := &xray.Config{RouterConfig: []byte(`{"balancers":[{"tag":"b1","selector":["pool-"]}]}`), OutboundConfigs: []byte(`[{"tag":"stop"},{"protocol":"freedom","tag":"pool-a"}]`)}
	if _, err := rotationPool(cfg, "b1"); err == nil {
		t.Fatal("unsafe pool")
	}
}
