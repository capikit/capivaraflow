package agent

import (
	"regexp"

	"capivaraflow/internal/llm"
)

// addressed matches an app or a workflow by its address, with the id a model
// wrote there.
var addressed = regexp.MustCompile(`/(apps|workflow)/([0-9A-Za-z]{4,12}(?:-[0-9A-Za-z]{2,14}){2,6})`)

// maxMiscopied is how many characters of an id may be wrong for it to be a
// copy of another: ids made in the same minute differ in many more.
const maxMiscopied = 8

// mendAddresses puts right the ids a model copied wrong into the addresses it
// gives, in what the person reads: an id is 36 letters and figures nobody
// checks, and with one of them changed the address opens nothing.
func (r *run) mendAddresses(parts []llm.Part) []llm.Part {
	var known map[string][]string // ids by the word before them, read when there is an address
	out := parts
	for i, p := range parts {
		if p.Type != "text" || !addressed.MatchString(p.Text) {
			continue
		}
		if known == nil {
			known = r.openable()
		}
		text := addressed.ReplaceAllStringFunc(p.Text, func(at string) string {
			m := addressed.FindStringSubmatch(at)
			if id := miscopied(m[2], known[m[1]]); id != "" {
				return "/" + m[1] + "/" + id
			}
			return at
		})
		if text != p.Text {
			if &out[0] == &parts[0] {
				out = append([]llm.Part(nil), parts...)
			}
			out[i].Text = text
		}
	}
	return out
}

// openable are the ids of the apps and workflows of the workspace.
func (r *run) openable() map[string][]string {
	out := map[string][]string{}
	if apps, err := r.a.store.ListApps(r.ctx, r.wsID); err == nil {
		for _, a := range apps {
			out["apps"] = append(out["apps"], a.ID)
		}
	}
	if flows, err := r.a.store.ListWorkflows(r.ctx, r.wsID, ""); err == nil {
		for _, w := range flows {
			out["workflow"] = append(out["workflow"], w.ID)
		}
	}
	return out
}

// miscopied is the id that was meant by one that is none of them: the only
// one it is nearly the same as; "" when it is right, or nobody can tell.
func miscopied(id string, ids []string) string {
	found := ""
	for _, one := range ids {
		switch far := distance(id, one); {
		case far == 0:
			return ""
		case far > maxMiscopied:
		case found != "":
			return "" // it could be either
		default:
			found = one
		}
	}
	return found
}

// distance is how many characters to change, add or take out to make b of a.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := 1
			if a[i] == b[j] {
				cost = 0
			}
			diagonal, row[j+1] = row[j+1], min(row[j+1]+1, row[j]+1, diagonal+cost)
		}
	}
	return row[len(b)]
}
