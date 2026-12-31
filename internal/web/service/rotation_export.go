package service

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
)

type exportPair struct {
	inbound int
	email   string
}

type RotationExport struct {
	Inbound int    `json:"inbound"`
	Email   string `json:"email"`
	Enabled bool   `json:"enabled"`
	AllSNI  bool   `json:"allSNI,omitempty"`
}

func (s RotationSettings) Exports(id int, email string) bool {
	_, enabled := s.ExportRule(id, email)
	return enabled
}

func (s RotationSettings) ExportRule(id int, email string) (RotationExport, bool) {
	if id <= 0 || email == "" {
		return RotationExport{}, false
	}
	if s.ExportInbound == id && s.ExportEmail == email {
		return RotationExport{Inbound: id, Email: email, Enabled: true, AllSNI: s.ExportAllSNI}, true
	}
	for _, r := range s.AdditionalExports {
		if r.Enabled && r.Inbound == id && r.Email == email {
			return r, true
		}
	}
	return RotationExport{}, false
}

// RotationVariants keeps the picker and the raw-link generator in sync.
func RotationVariants(stream map[string]any) ([]string, []string) {
	reality, _ := stream["realitySettings"].(map[string]any)
	values := func(field string) []string {
		items, _ := reality[field].([]any)
		var out []string
		for _, item := range items {
			v, ok := item.(string)
			if !ok || v == "" || strings.TrimSpace(v) != v {
				continue
			}
			if field == "shortIds" {
				if _, err := hex.DecodeString(v); err != nil || len(v) > 16 {
					continue
				}
				v = strings.ToLower(v)
			}
			out = append(out, v)
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	names, ids := values("serverNames"), values("shortIds")

	return names, ids
}

type RotationExportOption struct {
	ID      int      `json:"id"`
	Remark  string   `json:"remark"`
	Count   int      `json:"count"`
	Clients []string `json:"clients"`
}

// Expose only labels and client emails, never stream settings or credentials.
func RotationExportOptions() ([]RotationExportOption, error) {
	db := database.GetDB()
	var ins []struct {
		ID                     int
		Remark, StreamSettings string
	}
	if err := db.Table("inbounds").Select("id, remark, stream_settings").Where("protocol = ? AND enable = ?", "vless", true).Order("id").Scan(&ins).Error; err != nil {
		return nil, err
	}
	out := []RotationExportOption{}
	index := map[int]int{}
	var ids []int
	for _, in := range ins {
		var stream map[string]any
		if json.Unmarshal([]byte(in.StreamSettings), &stream) != nil || stream["network"] != "xhttp" || stream["security"] != "reality" {
			continue
		}
		if proxies, _ := stream["externalProxy"].([]any); len(proxies) > 0 {
			continue
		}
		names, short := RotationVariants(stream)
		if len(names) < 2 || len(short) == 0 {
			continue
		}
		ids = append(ids, in.ID)
		index[in.ID] = len(out)
		out = append(out, RotationExportOption{ID: in.ID, Remark: in.Remark, Count: len(names), Clients: []string{}})
	}
	if len(ids) == 0 {
		return out, nil
	}
	var clients []struct {
		InboundID int
		Email     string
	}
	err := db.Table("client_inbounds ci").Select("ci.inbound_id, c.email").Joins("JOIN clients c ON c.id = ci.client_id").Where("ci.inbound_id IN ? AND c.enable = ? AND c.email <> ?", ids, true, "").Order("c.email").Scan(&clients).Error
	if err != nil {
		return nil, err
	}
	for _, c := range clients {
		i := index[c.InboundID]
		out[i].Clients = append(out[i].Clients, c.Email)
	}
	return out, nil
}
