package desk

import "errors"

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = errors.New("this server cannot run containers now: its log and the Infrastructure page say why")
