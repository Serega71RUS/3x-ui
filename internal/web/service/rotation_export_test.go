package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"testing"
)

func TestRotationExportOptions(t *testing.T) {
	setupSettingTestDB(t)
	db := database.GetDB()
	stream := `{"security":"reality","network":"xhttp","realitySettings":{"serverNames":["a","a","b"],"shortIds":["aa"]}}`
	for i, raw := range []string{stream, "{}", stream} {
		in := model.Inbound{Id: i + 1, Remark: "test", Protocol: model.VLESS, Tag: []string{"a", "b", "c"}[i], Port: 4000 + i, Enable: true, StreamSettings: raw}
		if err := db.Create(&in).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, email := range []string{"one", "two"} {
		c := model.ClientRecord{Email: email, Enable: true}
		if err := db.Create(&c).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.ClientInbound{ClientId: c.Id, InboundId: 1 + 2*i}).Error; err != nil {
			t.Fatal(err)
		}
	}
	opts, err := RotationExportOptions()
	if err != nil || len(opts) != 2 || opts[0].Count != 2 || len(opts[0].Clients) != 1 || opts[0].Clients[0] != "one" || len(opts[1].Clients) != 1 || opts[1].Clients[0] != "two" {
		t.Fatalf("invalid picker %#v %v", opts, err)
	}
}

func TestRotationExportCompatibility(t *testing.T) {
	setupSettingTestDB(t)
	s := RotationSettings{ExportInbound: 6, ExportEmail: "a", RotationPolicy: RotationPolicy{Minutes: 30}}
	b := RotationExport{Inbound: 6, Email: "b", Enabled: true}
	s.AdditionalExports = []RotationExport{b}
	if err := SaveRotationSettings(s); err != nil {
		t.Fatal(err)
	}
	s.AdditionalExports = nil
	if err := SaveRotationSettings(s); err != nil {
		t.Fatal(err)
	}
	got, err := ReadRotationSettings()
	if err != nil || !got.Exports(6, "a") || !got.Exports(6, "b") || got.Exports(7, "b") || got.Exports(6, "other") {
		t.Fatal("legacy update lost or broadened export")
	}
	for _, bad := range []RotationExport{b, {Inbound: 6, Email: "a"}, {Inbound: -1, Email: "x"}, {Inbound: 1, Email: " "}} {
		s.AdditionalExports = []RotationExport{b, bad}
		if SaveRotationSettings(s) == nil {
			t.Fatal("invalid rule accepted")
		}
	}
	s.AdditionalExports = []RotationExport{}
	if err := SaveRotationSettings(s); err != nil {
		t.Fatal(err)
	}
	got, err = ReadRotationSettings()
	if err != nil || got.Exports(6, "b") || !got.Exports(6, "a") {
		t.Fatal("explicit deletion failed")
	}
}
