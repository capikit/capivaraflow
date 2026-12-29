package resource

import (
	"slices"
	"testing"
)

// The actions a person allows first, whoever does them: adding one that takes
// something away for good means giving it one of these names, or this list
// and Action.Loses a new one.
func TestActionsThatLose(t *testing.T) {
	var lose []string
	for _, k := range Kinds() {
		for _, a := range k.Actions {
			if a.Loses() {
				lose = append(lose, k.Name+" "+a.Name)
			}
		}
	}
	slices.Sort(lose)
	if want := []string{"image prune", "volume remove"}; !slices.Equal(lose, want) {
		t.Fatalf("actions that lose something: %v, want %v", lose, want)
	}
}
