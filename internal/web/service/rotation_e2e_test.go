package service

import (
	"bufio"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// TestRotationLive runs both cores on loopback. One account, three REALITY
// variants. The long-lived HTTP/1.1 socket has no reconnect or retry path.
func TestRotationLive(t *testing.T) {
	bin := os.Getenv("XRAY_E2E_BINARY")
	if bin == "" {
		t.Skip("requires XRAY_E2E_BINARY")
	}
	setupSettingTestDB(t)
	type M = map[string]any
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.URL.Path) }))
	defer echo.Close()
	var rejected atomic.Int32
	health := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			rejected.Add(1)
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer health.Close()
	cert := filepath.Join(t.TempDir(), "probe.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: health.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", cert)
	target := httptest.NewUnstartedServer(http.NotFoundHandler())
	target.Config.ErrorLog = log.New(io.Discard, "", 0)
	target.EnableHTTP2 = true
	target.StartTLS()
	defer target.Close()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	const account = "00000000-0000-4000-8000-000000000001"
	fin := freeLoopbackPort(t)
	names := make([]string, 50)
	for i := range names {
		names[i] = fmt.Sprintf("sni%02d.test", i+1)
	}
	sids := []string{"aa", "bb", "cc", "dd", "ee", "ff", "11", "22"}
	dest := echo.Listener.Addr().(*net.TCPAddr).Port
	rs := M{"target": target.Listener.Addr().String(), "privateKey": enc(key.Bytes()), "shortIds": sids, "serverNames": names}
	stream := M{"security": "reality", "network": "xhttp", "realitySettings": rs, "xhttpSettings": M{"path": "/lab", "mode": "auto"}}
	inbound := M{"protocol": "vless", "listen": "127.0.0.1", "port": fin, "streamSettings": stream, "settings": M{"decryption": "none", "clients": []M{{"id": account}}}}
	firewall := []M{{"action": "allow", "ip": []string{"127.0.0.1"}, "port": dest}, {"action": "allow", "ip": []string{"127.0.0.1"}, "port": health.Listener.Addr().(*net.TCPAddr).Port}, {"action": "block"}}
	path := filepath.Join(t.TempDir(), "fin.json")
	data := mustJSON(t, M{"log": M{"loglevel": "error"}, "inbounds": []M{inbound}, "outbounds": []M{{"protocol": "freedom", "settings": M{"firewall": firewall}}}})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), bin, "run", "-c", path)

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	subID := serveOutboundSubscription(t, "proxy", func(_ int) string {
		var lines []string
		for i, name := range names {
			lines = append(lines, fmt.Sprintf("vless://%s@127.0.0.1:%d?security=reality&type=xhttp&path=%%2Flab&fp=chrome&pbk=%s&sni=%s&sid=%s#rotation-6-%d", account, fin, enc(key.PublicKey().Bytes()), name, sids[i%len(sids)], i+1))
		}
		return strings.Join(lines, "\n")
	})
	refresh := func(want bool) []any {
		svc := OutboundSubscriptionService{}
		sub, e := svc.Get(subID)
		if e != nil {
			t.Fatal(e)
		}
		obs, changed, e := svc.fetchAndStore(sub)
		if e != nil || len(obs) != len(names) || changed != want {
			t.Fatalf("refresh changed=%v size=%d err=%v", changed, len(obs), e)
		}
		return obs
	}
	obs := refresh(true)
	port := freeLoopbackPort(t)
	cfg := balancerTestConfig{outbounds: allBalancerTestOutbounds}.build(t, port)
	all := append([]any{M{"tag": "blocked", "protocol": "blackhole"}}, obs...)
	var extra []M
	if err := json.Unmarshal(mustJSON(t, obs), &extra); err != nil {
		t.Fatal(err)
	}
	for i, v := range extra[:3] {
		v["tag"] = fmt.Sprintf("second-%d", i)
		all = append(all, v)
	}
	cfg.OutboundConfigs = mustJSON(t, all)
	entry := freeLoopbackPort(t)
	cfg.InboundConfigs = append(cfg.InboundConfigs, xray.InboundConfig{Tag: "test", Listen: mustJSON(t, "127.0.0.1"), Port: entry, Protocol: "dokodemo-door", Settings: mustJSON(t, M{"address": "127.0.0.1", "port": dest, "network": "tcp"})})
	cfg.RouterConfig = mustJSON(t, M{"balancers": []M{{"tag": "b1", "selector": []string{"proxy-"}}, {"tag": "b2", "selector": []string{"second-"}}}, "rules": []M{{"inboundTag": []string{"api"}, "outboundTag": "api", "type": "field"}, {"inboundTag": []string{"test"}, "balancerTag": "b1", "type": "field"}}})
	cfg.Policy = mustJSON(t, M{"system": M{"statsOutboundUplink": true, "statsOutboundDownlink": true}})
	proc, _ := startBalancerConfig(t, cfg, port)
	prev := balancerOverrides
	balancerOverrides = balancerOverrideSet{}
	defer func() { balancerOverrides = prev }()
	settings := RotationSettings{RotationPolicy: RotationPolicy{Enabled: true, Balancer: "b1", ProbeURL: health.URL, Minutes: 30}}
	if err := SaveRotationSettings(settings); err != nil {
		t.Fatal(err)
	}
	schedule := RotationSchedule{}
	if err := schedule.RotateNow(); err != nil {
		t.Fatal(err)
	}
	dial := func() net.Conn {
		c, e := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", entry), 3*time.Second)
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	check := func(c net.Conn, n int) {
		c.SetDeadline(time.Now().Add(4 * time.Second))
		url := fmt.Sprintf("/%d", n)
		if _, e := fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: lab.test\r\n\r\n", url); e != nil {
			t.Fatal(e)
		}
		response, e := http.ReadResponse(bufio.NewReader(c), nil)
		if e != nil {
			t.Fatalf("request %d failed: %v", n, e)
		}
		defer response.Body.Close()
		b, e := io.ReadAll(response.Body)
		if e != nil || string(b) != url {
			t.Fatal("echo mismatch")
		}
	}
	persistent := dial()
	defer persistent.Close()
	check(persistent, 0)
	settings.Additional = []RotationPolicy{{Enabled: true, Balancer: "b2", Minutes: 1, ProbeURL: health.URL}}
	settings.ProbeURL = health.URL + "/fail"
	if err := SaveRotationSettings(settings); err != nil {
		t.Fatal(err)
	}
	if schedule.RotateNow() == nil || liveBalancerOverride(t, proc, "b1") != "proxy-rotation-6-1" {
		t.Fatal("failed probe changed route")
	}
	if rejected.Load() != maxRotationProbes {
		t.Fatalf("expected bounded HTTPS rejections, got %d", rejected.Load())
	}
	failed, err := schedule.Status("b1")
	if err != nil || !failed.Live || failed.Current != "proxy-rotation-6-1" || failed.Failures != 1 || len(failed.Events) != 2 || len(failed.Events[0].Probes) != 3 || failed.Events[0].Probes[0].OK || failed.Events[0].Error == "" || failed.Routes[0].Probe != nil || failed.Routes[1].Probe == nil {
		t.Fatal("failed attempt not reflected in dashboard", err)
	}
	if _, err := schedule.Status("unknown"); err == nil {
		t.Fatal("unconfigured status allowed")
	}
	if rejected.Load() != maxRotationProbes {
		t.Fatal("dashboard triggered a probe")
	}
	if err := schedule.RotateBalancer("b2"); err != nil {
		t.Fatal(err)
	}
	if liveBalancerOverride(t, proc, "b1") != "proxy-rotation-6-1" || liveBalancerOverride(t, proc, "b2") != "second-0" {
		t.Fatal("manual rotation affected another pool")
	}
	// At the next shared deadline b1 has no healthy alternate. b2 must still advance.
	if err := schedule.tick(time.Now().Add(31*time.Minute), false); err == nil {
		t.Fatal("expected failed first pool")
	}
	if liveBalancerOverride(t, proc, "b1") != "proxy-rotation-6-1" || liveBalancerOverride(t, proc, "b2") != "second-1" {
		t.Fatal("failure blocked independent pool")
	}
	check(persistent, 0)
	settings.ProbeURL = health.URL
	if err := SaveRotationSettings(settings); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 100; i++ {
		if i%10 == 0 {
			refresh(false)
		}
		if err := schedule.RotateNow(); err != nil {
			t.Fatal(err)
		}
		if liveBalancerOverride(t, proc, "b1") != fmt.Sprintf("proxy-rotation-6-%d", 1+i%len(names)) {
			t.Fatal("wrong override", i)
		}
		check(persistent, i)
		fresh := dial()
		check(fresh, i)
		fresh.Close()
	}
	if liveBalancerOverride(t, proc, "b2") != "second-1" {
		t.Fatal("second target changed")
	}
	if err := database.GetDB().Create(&model.OutboundTraffics{Tag: "proxy-rotation-6-1", Up: 123, Down: 456}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		view, err := schedule.Status("b1")
		if err != nil || !view.Live || len(view.Routes) != 50 || view.Current != "proxy-rotation-6-1" || view.Successes != 101 || view.Failures != 2 || view.Next <= view.Last || len(view.Events) != rotationHistoryLimit || view.Events[0].To != view.Current || !view.Events[0].Manual {
			t.Fatal("invalid dashboard counters", err)
		}
		first := view.Routes[0]
		if first.SNI != names[0] || first.ShortID != sids[0] || first.Probe == nil || !first.Probe.OK || first.Up == nil || *first.Up != 123 || first.Down == nil || *first.Down != 456 || view.Routes[1].Up != nil {
			t.Fatal("invalid per-route status")
		}
		raw := string(mustJSON(t, view))
		if strings.Contains(raw, account) || strings.Contains(raw, health.URL) || strings.Contains(raw, enc(key.PublicKey().Bytes())) {
			t.Fatal("unrelated connection data in response")
		}
	}
	other, err := schedule.Status("b2")
	if err != nil || other.Successes != 2 || other.Failures != 0 || other.Events[0].Manual {
		t.Fatal("balancer history leaked across pools")
	}
	now := time.Now()
	if err := sampleRotationTraffic(now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.OutboundTraffics{}).Where("tag = ?", "proxy-rotation-6-1").Updates(map[string]any{"up": 173, "down": 556}).Error; err != nil {
		t.Fatal(err)
	}
	if err := sampleRotationTraffic(now); err != nil {
		t.Fatal(err)
	}
	second := "proxy-rotation-6-2"
	if err := schedule.RouteAction("b1", second, "stale.test", "exclude"); err == nil {
		t.Fatal("accepted stale route")
	}
	for _, op := range []string{"exclude", "check"} {
		if err := schedule.RouteAction("b1", second, names[1], op); err != nil {
			t.Fatal(err)
		}
	}
	restarted := RotationSchedule{}
	view, err := restarted.Status("b1")
	if err != nil || view.Successes != 101 || view.Failures != 2 || !view.Events[0].CheckOnly || !view.Routes[1].Excluded || !view.Routes[1].Probe.OK || view.Current != "proxy-rotation-6-1" {
		t.Fatal("manual probe or persisted state", err)
	}
	usage := view.Routes[0]
	if usage.DayUp == nil || *usage.DayUp != 50 || usage.DayDown == nil || *usage.DayDown != 100 || usage.LastUsed != now.UnixMilli() || view.Routes[1].DayUp != nil {
		t.Fatal("unexpected usage after scheduler restart", usage)
	}
	for _, key := range []string{`"events":`, `"successes":101`, `"failures":2`} {
		if !strings.Contains(string(mustJSON(t, view)), key) {
			t.Fatal("missing response field", key)
		}
	}
	if err := restarted.RotateNow(); err != nil {
		t.Fatal(err)
	}
	if liveBalancerOverride(t, proc, "b1") != "proxy-rotation-6-3" {
		t.Fatal("excluded route selected")
	}
	if err := restarted.RouteAction("b1", second, names[1], "include"); err != nil {
		t.Fatal(err)
	}
	check(persistent, 101)
	t.Log("50 SNI, two isolated pools, 100 confirmed overrides, 10 unchanged refreshes, 100 fresh connections, 1 persistent connection")
}
