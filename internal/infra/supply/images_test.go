package supply

import (
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/build"
	"capivaraflow/internal/infra/resource"
)

// What `capi explain build` lists of a recipe is what a recipe has.
func TestARecipeIsExplained(t *testing.T) {
	recipe, ok := resource.KindOf("build").Field("recipe")
	if !ok {
		t.Fatal("a build has no recipe")
	}
	var said []string
	for _, k := range recipe.Keys {
		if k.Help == "" || k.Type == "" {
			t.Errorf("%s: %+v", k.Name, k)
		}
		said = append(said, k.Name)
	}
	if has := build.RecipeKeys(); !slices.Equal(said, has) {
		t.Errorf("explained: %v\na recipe has: %v", said, has)
	}
	out := resource.KindReference(*resource.KindOf("build"))
	for _, want := range []string{"    from:         (string, required)", "    packages:     (strings)", "    stopSignal:"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

func TestSizeText(t *testing.T) {
	for mb, want := range map[float64]string{0: "empty", 24.0 / (1 << 20): "24 B", 1.5 / 1024: "1.5 KB", 0.5: "512.0 KB", 12.34: "12.3 MB", 2048: "2.0 GB"} {
		if got := sizeText(mb); got != want {
			t.Errorf("%v MB = %q, want %q", mb, got, want)
		}
	}
}

func TestNotFull(t *testing.T) {
	if got := notFull(41.6, 85); got != "the disk is 42% full, and images are only cleaned up above 85%. To remove every image nothing uses now, use all (--all)" {
		t.Error(got)
	}
	if got := notFull(41.6, 0); !strings.HasPrefix(got, "this server does not clean images up because of the disk. To remove") {
		t.Error(got)
	}
}
