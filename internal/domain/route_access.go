package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// RouteAccess is one request that came in from outside: who asked
// (address and browser), when, for what, and how it was answered.
type RouteAccess struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	// Route is what it came in through: a domain, or container/NAME for a
	// published port.
	Route      string    `json:"route"`
	At         time.Time `json:"at"`
	Method     string    `json:"method"`
	Host       string    `json:"host"`
	Path       string    `json:"path"`
	Status     int       `json:"status"`
	DurationMs int64     `json:"durationMs"`
	Bytes      int64     `json:"bytes"`
	IP         string    `json:"ip"`
	TLS        bool      `json:"tls"`
	Agent      string    `json:"agent,omitempty"`
	// Service: the one that answered (a split has several).
	Service string `json:"service,omitempty"`
}

// AccessKey is what the log keeps of what a visitor came in through: the
// name, or its beginning and a fingerprint when it is too long for the log.
func AccessKey(door string) string {
	if len(door) <= 64 {
		return door
	}
	sum := sha256.Sum256([]byte(door))
	return door[:47] + "~" + hex.EncodeToString(sum[:8])
}

// RouteAccessQuery filters the access log, newest first.
type RouteAccessQuery struct {
	Route string
	Since time.Time
	// Status: a class ("5xx", "4xx", "2xx") or a code ("404").
	Status string
	// Path: requests whose path starts with it.
	Path  string
	Limit int
}

// RouteUsage sums the requests of a domain or a published port over a while.
type RouteUsage struct {
	Route        string    `json:"route"`
	Requests     int64     `json:"requests"`
	ClientErrors int64     `json:"clientErrors"` // 4xx
	Errors       int64     `json:"errors"`       // 5xx
	Bytes        int64     `json:"bytes"`
	AvgMs        int64     `json:"avgMs"`
	MaxMs        int64     `json:"maxMs"`
	Last         time.Time `json:"last"`
}
