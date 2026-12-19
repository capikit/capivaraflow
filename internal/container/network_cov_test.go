package container

import "testing"

func TestNetworkForCov(t *testing.T) {
	for setting, want := range map[string]string{
		"isolated": NetworkNone,
		"none":     NetworkNone,
		"host":     NetworkHost,
		"":         WorkspaceNetwork("w1"),
		"private":  WorkspaceNetwork("w1"),
	} {
		if got := NetworkFor(setting, "w1"); got != want {
			t.Errorf("NetworkFor(%q) = %q, want %q", setting, got, want)
		}
	}
}
