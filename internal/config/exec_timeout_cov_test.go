package config

import (
	"testing"
	"time"
)

// A zero or negative execution timeout falls back to the default.
func TestExecTimeoutDefaultCov(t *testing.T) {
	for _, val := range []string{"0s", "-5m"} {
		v := New()
		v.Set("exec.timeout", val)
		if c := Load(v); c.ExecTimeout != 30*time.Minute {
			t.Errorf("%s: %v", val, c.ExecTimeout)
		}
	}
	v := New()
	v.Set("exec.timeout", "2m")
	if c := Load(v); c.ExecTimeout != 2*time.Minute {
		t.Errorf("set: %v", c.ExecTimeout)
	}
}
