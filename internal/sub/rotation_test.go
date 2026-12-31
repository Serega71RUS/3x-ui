package sub

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/util/link"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func TestRotationExport(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "rotation.db"))
	raw := fmt.Sprintf(`{"network":"xhttp","security":"reality","xhttpSettings":{"path":"/lab","mode":"auto"},"realitySettings":{"serverNames":["c.test","a.test","b.test","b.test"],"shortIds":["cc","aa","bb"],"settings":{"publicKey":"%s","fingerprint":"chrome"}}}`, base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
	in := charVlessInbound(raw)
	in.Id = 7
	render := func() string { return (&SubService{}).genVlessLink(in, "user") }
	set := func(id int, email string) {
		if err := service.SaveRotationSettings(service.RotationSettings{RotationPolicy: service.RotationPolicy{Minutes: 30}, ExportInbound: id, ExportEmail: email}); err != nil {
			t.Fatal(err)
		}
	}
	for id, email := range map[int]string{0: "", 7: "someone", 8: "user"} {
		set(id, email)
		if len(splitLinkLines(render())) != 1 {
			t.Fatal("unselected client got a pool")
		}
	}
	set(7, "user")
	first := render()
	obs, ids, err := link.ParseSubscriptionBody([]byte(first))
	if err != nil || len(obs) != 3 || len(ids) != 3 {
		t.Fatal("invalid raw subscription")
	}
	for i, o := range obs {
		r := o["streamSettings"].(map[string]any)["realitySettings"].(map[string]any)
		if r["serverName"] != []string{"a.test", "b.test", "c.test"}[i] || r["shortId"] != []string{"aa", "bb", "cc"}[i] {
			t.Fatal("unstable pair", i)
		}
	}
	in.StreamSettings = strings.Replace(raw, `"cc","aa","bb"`, `"bb","cc","aa"`, 1)
	for range 20 {
		if render() != first {
			t.Fatal("unchanged pool produced different links")
		}
	}
	second := charVlessInbound(raw)
	second.Id = 8
	secondLinks := func() string { return (&SubService{}).genVlessLink(second, "user") }
	policy, err := service.ReadRotationSettings()
	if err != nil {
		t.Fatal(err)
	}
	policy.AdditionalExports = []service.RotationExport{{Inbound: 8, Email: "user", Enabled: true}}
	if err := service.SaveRotationSettings(policy); err != nil {
		t.Fatal(err)
	}
	if render() != first || len(splitLinkLines(secondLinks())) != 3 {
		t.Fatal("second rule affected primary export")
	}
	policy.AdditionalExports[0].Enabled = false
	if err := service.SaveRotationSettings(policy); err != nil {
		t.Fatal(err)
	}
	if render() != first || len(splitLinkLines(secondLinks())) != 1 {
		t.Fatal("disabled rule still active")
	}
	in.StreamSettings = strings.Replace(raw, `"c.test","a.test","b.test","b.test"`, `"only.test"`, 1)
	if len(splitLinkLines(render())) != 1 {
		t.Fatal("not enough variants")
	}
}

func TestRotationAllNames(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "rotation.db"))
	names := []string{"s01.test", "s02.test", ""}
	for i := 50; i >= 1; i-- {
		names = append(names, fmt.Sprintf("s%02d.test", i))
	}
	raw, _ := json.Marshal(map[string]any{"network": "xhttp", "security": "reality", "xhttpSettings": map[string]string{"path": "/lab"}, "realitySettings": map[string]any{"serverNames": names, "shortIds": []string{"bb", "aa"}, "settings": map[string]string{"publicKey": base64.RawURLEncoding.EncodeToString(make([]byte, 32)), "fingerprint": "chrome"}}})
	in := charVlessInbound(string(raw))
	in.Id = 6
	policy := service.RotationSettings{RotationPolicy: service.RotationPolicy{Minutes: 5}, ExportInbound: 6, ExportEmail: "user"}
	render := func() []string {
		if err := service.SaveRotationSettings(policy); err != nil {
			t.Fatal(err)
		}
		return splitLinkLines((&SubService{}).genVlessLink(in, "user"))
	}
	old := render()
	if len(old) != 3 {
		t.Fatal(len(old))
	}
	policy.ExportAllSNI = true
	all := render()
	if len(all) != 50 || strings.Join(old, "\n") != strings.Join(all[:3], "\n") {
		t.Fatal("expansion changed old routes", len(all))
	}
	obs, _, err := link.ParseSubscriptionBody([]byte(strings.Join(all, "\n")))
	if err != nil || len(obs) != 50 {
		t.Fatal(len(obs), err)
	}
	for i, o := range obs {
		r := o["streamSettings"].(map[string]any)["realitySettings"].(map[string]any)
		if r["serverName"] != fmt.Sprintf("s%02d.test", i+1) || r["shortId"] != []string{"aa", "bb"}[i%2] {
			t.Fatal(i)
		}
	}
	policy.ExportInbound = 0
	policy.ExportEmail = ""
	policy.ExportAllSNI = false
	policy.AdditionalExports = []service.RotationExport{{Inbound: 6, Email: "user", Enabled: true, AllSNI: true}}
	if len(render()) != 50 {
		t.Fatal("additional rule ignored")
	}
}
