package web

import (
	"strconv"
	"strings"
)

// PreferredEncoding negotiates gzip and identity. An empty result means neither is acceptable.
func PreferredEncoding(headers []string, preferGzip bool) string {
	weights := map[string]float64{}
	for _, header := range headers {
		for _, entry := range strings.Split(header, ",") {
			coding, params, _ := strings.Cut(entry, ";")
			quality := 1.0
			if params != "" {
				key, value, _ := strings.Cut(params, "=")
				parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				if err != nil || !strings.EqualFold(strings.TrimSpace(key), "q") || !(parsed >= 0 && parsed <= 1) {
					continue
				}
				quality = parsed
			}
			weights[strings.ToLower(strings.TrimSpace(coding))] = quality
		}
	}
	gzipQuality, ok := weights["gzip"]
	if !ok {
		gzipQuality = weights["*"]
	}
	identityQuality, explicitIdentity := weights["identity"]
	wildcardQuality, explicitWildcard := weights["*"]
	identityAllowed := identityQuality > 0 || (!explicitIdentity && (!explicitWildcard || wildcardQuality > 0))
	if gzipQuality > 0 && (!identityAllowed || (preferGzip && gzipQuality >= identityQuality)) {
		return "gzip"
	}
	if identityAllowed {
		return "identity"
	}
	return ""
}
