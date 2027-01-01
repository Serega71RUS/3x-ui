package service

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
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
	if got, e := ReadRotationSettings(); e != nil || !reflect.DeepEqual(got, s) {
		t.Fatal("settings not persisted")
	}
	now := time.Unix(1800000000, 0)
	late := now.Add(20 * time.Millisecond)
	if r.tick(late, false) != nil || r.tick(now.Add(29*time.Minute), false) != nil {
		t.Fatal("premature rotation")
	}
	for i := 1; i <= 3; i++ {
		next := now.Add(time.Duration(i)*30*time.Minute + time.Duration(10-i)*time.Millisecond)
		if !errors.Is(r.tick(next, false), ErrXrayNotRunning) {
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
		got, err := (&rotationCursor{}).nextVariant(pool, "pool-a", func(v variant) bool { return v.tag != "pool-b" })
		if err != nil || got != "pool-c" {
			t.Fatal("failed to skip unavailable target")
		}
		if _, err := (&rotationCursor{}).nextVariant(pool, "pool-a", func(variant) bool { return false }); err == nil {
			t.Fatal("all unhealthy")
		}
		if _, err := (&rotationCursor{}).nextVariant(pool, "other", func(variant) bool { return true }); err == nil {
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

func TestRotationMultiplePools(t *testing.T) {
	setupSettingTestDB(t)
	const old = `{"enabled":true,"minutes":1,"balancer":"a","probeURL":"https://probe.test/"}`
	if err := (&SettingService{}).saveSetting(rotationKey, old); err != nil {
		t.Fatal(err)
	}
	s, err := ReadRotationSettings()
	if err != nil || s.Balancer != "a" || !s.Enabled {
		t.Fatal("legacy settings")
	}
	b := s.RotationPolicy
	b.Balancer = "b"
	b.Minutes = 2
	s.Additional = []RotationPolicy{s.RotationPolicy}
	if SaveRotationSettings(s) == nil {
		t.Fatal("duplicate accepted")
	}
	s.Additional = []RotationPolicy{b}
	save := func() {
		t.Helper()
		if err := SaveRotationSettings(s); err != nil {
			t.Fatal(err)
		}
	}
	save()
	r := RotationSchedule{}
	base := time.Unix(1800000000, 0)
	var calls string
	failure := errors.New("unavailable")
	attempt := func(p RotationPolicy, _ *rotationCursor, _ *RotationEvent) error {
		calls += p.Balancer
		if p.Balancer == "a" {
			return failure
		}
		return nil
	}
	run := func(min int, tag, want string, wantErr bool) {
		t.Helper()
		calls = ""
		err := r.run(base.Add(time.Duration(min)*time.Minute), tag != "", tag, attempt)
		if (err != nil) != wantErr || calls != want {
			t.Fatalf("minute %d got %q err %v", min, calls, err)
		}
	}
	run(0, "", "", false)
	run(1, "", "a", true)
	run(2, "", "ab", true)
	run(3, "b", "b", false)
	run(3, "", "a", true)
	run(3, "missing", "", true)
	s.Additional = nil
	s.Enabled = false
	save()
	run(4, "", "", false)
	run(5, "", "b", false)
	run(5, "a", "", true)
	s.Additional = []RotationPolicy{}
	save()
	run(6, "b", "", true)
	run(7, "", "", false)
}

func TestRotationInFlightIsPerTag(t *testing.T) {
	setupSettingTestDB(t)
	a := RotationPolicy{Enabled: true, Balancer: "a", Minutes: 1, ProbeURL: "https://probe.test/"}
	b := a
	b.Balancer = "b"
	if err := SaveRotationSettings(RotationSettings{RotationPolicy: a, Additional: []RotationPolicy{b}}); err != nil {
		t.Fatal(err)
	}
	r := RotationSchedule{}
	now := time.Unix(1800000000, 0)
	var calls string
	record := func(p RotationPolicy, _ *rotationCursor, _ *RotationEvent) error { calls += p.Balancer; return nil }
	err := r.run(now, true, "a", func(p RotationPolicy, _ *rotationCursor, _ *RotationEvent) error {
		if err := r.run(now, true, "a", record); err == nil {
			t.Fatal("overlapping attempt on same tag")
		}
		return r.run(now, true, "b", record)
	})
	if err != nil || calls != "b" {
		t.Fatalf("independent attempt: %q %v", calls, err)
	}
	if err := r.run(now, true, "a", record); err != nil || calls != "ba" {
		t.Fatal("tag still locked after completion")
	}
}

func TestRotationProbeLimitResumesBeyondFailures(t *testing.T) {
	pool := []variant{{tag: "a"}, {tag: "b"}, {tag: "c"}, {tag: "d"}, {tag: "e"}, {tag: "f"}}
	c := rotationCursor{}
	seen := ""
	probe := func(v variant) bool { seen += v.tag; return v.tag == "f" }
	if _, err := c.nextVariant(pool, "a", probe); err == nil || seen != "bcd" {
		t.Fatal(seen, err)
	}
	if got, err := c.nextVariant(pool, "a", probe); err != nil || got != "f" || seen != "bcdef" {
		t.Fatal(got, seen, err)
	}
	if got, err := c.nextVariant(pool, "f", func(variant) bool { return true }); err != nil || got != "a" {
		t.Fatal(got, err)
	}
}

func TestRotationUsageWindow(t *testing.T) {
	var u routeUsage
	u.observe(1, 100, 200)
	u.observe(2, 120, 240)
	u.observe(3, 5, 10)
	u.observe(4, 5, 10)
	if a, b := u.totals(4); a != 25 || b != 50 || u.Last != 3 {
		t.Fatal(u)
	}
	u.observe(dayMS+2, 5, 10)
	if a, b := u.totals(dayMS + 2); a != 5 || b != 10 || len(u.Samples) != 1 {
		t.Fatal(u)
	}
	if a, b := u.totals(dayMS + 3); a != 0 || b != 0 {
		t.Fatal(u)
	}
}

func TestRotationExclusionFloor(t *testing.T) {
	pool := []variant{{tag: "a"}, {tag: "b"}, {tag: "c"}}
	h := rotationHistory{}
	if h.setExcluded(pool, pool[0], true) != nil || h.setExcluded(pool, pool[1], true) == nil {
		t.Fatal("minimum routes")
	}
	if len(eligibleRoutes(pool, "", h.Excluded)) != 2 || len(eligibleRoutes(pool, "a", h.Excluded)) != 3 {
		t.Fatal("cursor anchor")
	}
	if h.setExcluded(pool, pool[0], false) != nil || len(h.Excluded) != 0 {
		t.Fatal("restore")
	}
}
