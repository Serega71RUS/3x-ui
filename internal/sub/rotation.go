package sub

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// Only a dedicated raw-link client gets a pool. Host and external-proxy
// endpoints have their own SNI policy and must not be rewritten.
func rotationLinks(id int, email, base string, stream map[string]any, params map[string]string) string {
	policy, err := service.ReadRotationSettings()
	if err != nil || id <= 0 || email == "" || policy.ExportInbound != id || policy.ExportEmail != email || params["type"] != "xhttp" || params["security"] != "reality" {
		return ""
	}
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
	if len(names) < 2 || len(ids) == 0 {
		return ""
	}
	var links []string
	for i, name := range names[:min(3, len(names))] {
		params["sni"], params["sid"] = name, ids[i%len(ids)]
		links = append(links, buildLinkWithParams(base, params, fmt.Sprintf("rotation-%d-%d", id, i+1)))
	}
	return strings.Join(links, "\n")
}
