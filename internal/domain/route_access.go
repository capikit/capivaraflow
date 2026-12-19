package domain

import "time"

// RouteAccess is one request that came in through a route: who asked
// (address and browser), when, for what, and how it was answered.
type RouteAccess struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Route       string    `json:"route"`
	At          time.Time `json:"at"`
	Method      string    `json:"method"`
	Host        string    `json:"host"`
	Path        string    `json:"path"`
	Status      int       `json:"status"`
	DurationMs  int64     `json:"durationMs"`
	Bytes       int64     `json:"bytes"`
	IP          string    `json:"ip"`
	TLS         bool      `json:"tls"`
	Agent       string    `json:"agent,omitempty"`
	// Service: the one that answered (a split has several).
	Service string `json:"service,omitempty"`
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

// RouteUsage sums a route's requests over a while.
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
