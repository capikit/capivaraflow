package mdpage

import (
	"reflect"
	"testing"
)

const orders = "# Orders\n\nKeep the orders of **Harbor Coffee** in [a table](tables.md#make-one).\n\n## Add one\n\n1. Open **Data** and choose `orders`.\n2. Press **Add row**.\n\n![The table](/guide/en/table.webp)\n\n> [!TIP]\n> Paste a whole **row** at once.\n\n| Column | What it holds |\n|---|---|\n| `total` | The price |\n| `paid` | Yes or no |\n\n```bash\n# every order\ncapi table rows orders\n```\n\nSee https://example.com too.\n"

func TestRead(t *testing.T) {
	p := Read(orders)
	want := Page{
		Headings: []Heading{{1, "Orders"}, {2, "Add one"}},
		Fences:   []Fence{{"bash", "# every order\ncapi table rows orders"}},
		Tables:   []Table{{2, 2}},
		Notes:    []string{"TIP"},
		Pictures: []Link{{"The table", "/guide/en/table.webp"}},
		Links:    []Link{{"a table", "tables.md#make-one"}, {"https://example.com", "https://example.com"}},
		Codes:    []string{"orders", "total", "paid"},
		Names:    []string{"Harbor Coffee", "Data", "Add row", "row"},
		Items:    2,
		Texts: []string{"Keep the orders of Harbor Coffee in a table.", "Open Data and choose orders.", "Press Add row.", "The table", "Paste a whole row at once.",
			"Column", "What it holds", "total", "The price", "paid", "Yes or no", "See https://example.com too."},
		Said: []string{"Keep the orders of . in a table.", "Open . and choose . .", "Press . .", "The table", "Paste a whole . at once.",
			"Column", "What it holds", ".", "The price", ".", "Yes or no", "See https://example.com too."},
	}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("got\n%+v\nwant\n%+v", p, want)
	}
	if n := p.Size(); n != 195 {
		t.Errorf("%d characters", n)
	}
	if p := Read("Sure, here is the page:\n\n# Orders\n\ntext"); p.Before != "Sure, here is the page:" {
		t.Errorf("before the title: %q", p.Before)
	}
	if p := Read("text\n\n    indented code\n    more\n"); len(p.Fences) != 1 || p.Fences[0].Body != "indented code\nmore" {
		t.Errorf("indented code: %+v", p.Fences)
	}
}
