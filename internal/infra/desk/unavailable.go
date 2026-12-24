package desk

import "errors"

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = errors.New("applications and jobs need containers, which are unavailable on this server")
