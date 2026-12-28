package desk

import "errors"

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = errors.New("this server cannot run containers: its log and the Infrastructure page say why")
