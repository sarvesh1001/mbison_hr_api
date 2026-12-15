package audit

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// JSONOf marshals v to compact JSON. Returns nil on nil input or marshal error —
// audit should never fail the caller because a struct couldn't be encoded.
func JSONOf(v any) []byte {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// ExtractIP extracts a clean IP string (valid for Postgres INET) from an HTTP request.
func ExtractIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	ip := strings.TrimSpace(r.Header.Get("X-Real-IP"))
	if ip == "" {
		ip = strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])
	}
	if ip == "" {
		host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
		if err == nil {
			ip = host
		} else {
			ip = strings.TrimSpace(r.RemoteAddr)
		}
	}
	if parsed := net.ParseIP(ip); parsed != nil {
		return parsed.String()
	}
	return ""
}