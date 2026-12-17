package ctl

import (
	"testing"

	"capivaraflow/internal/update"
)

func TestShortReleases(t *testing.T) {
	var list []update.Release
	for _, v := range []string{"v0.1.32", "v0.1.31", "v0.1.30", "v0.1.29", "v0.1.28", "v0.1.27", "v0.1.26", "v0.1.25"} {
		list = append(list, update.Release{Version: v})
	}
	rows, hidden := ShortReleases(ReleaseRows(list, "v0.1.30"))
	var got []string
	for _, r := range rows {
		got = append(got, r.Version)
	}
	want := []string{"v0.1.32", "v0.1.31", "v0.1.30", "v0.1.29", "v0.1.28", "v0.1.27"}
	if len(got) != len(want) || hidden != 2 {
		t.Fatalf("got %v hidden %d", got, hidden)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v", got)
		}
	}
}
