package desk

import "errors"

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = errors.New("containers and jobs cannot run on this server: it may be paused, container_engine may be off, or the system lacks what they need (see its log)")
