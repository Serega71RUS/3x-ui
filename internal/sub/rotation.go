package sub

import (
	"fmt"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// Only a dedicated raw-link client gets a pool. Host and external-proxy
// endpoints have their own SNI policy and must not be rewritten.
func rotationLinks(id int, email, base string, stream map[string]any, params map[string]string) string {
	if params["type"] != "xhttp" || params["security"] != "reality" {
		return ""
	}
	policy, err := service.ReadRotationSettings()
	if err != nil || !policy.Exports(id, email) {
		return ""
	}
	names, ids := service.RotationVariants(stream)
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
