package ctl

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/manifest"
	"capivaraflow/internal/nodes"
)

// MaxDocuments is the most ApplyFiles takes at once.
const MaxDocuments = 500

// ApplyFiles applies files that belong together (the folder of a
// repository that a workflow's step applies). They are read and checked as
// a whole first, so nothing has changed when one of them is refused; then
// they are applied in the order that lets each find what it uses, and
// their workflows published. dryRun only says what would change. The
// answer has one entry for each thing the files describe, also those
// applied before an error.
func ApplyFiles(ctx context.Context, c *Client, files []nodes.File, dryRun bool) ([]nodes.Applied, error) {
	s, err := readFiles(files)
	if err != nil {
		return nil, err
	}
	s.c = c
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if !dryRun {
		err = s.apply(ctx)
	}
	return s.done(), err
}

// fileDoc is one document of the files.
type fileDoc struct {
	file string
	n    int    // which document of the file; 0 when it is the only one
	kind string // table, infra, workflow or app
	name string
	ref  string // kind/name, as messages name it
	doc  manifest.Document
	last bool            // a domain that leads to an app of the files: applied after it
	obj  resource.Object // of infrastructure
	// errorWorkflow is the one a workflow names in its settings.
	errorWorkflow string
	changes       []resource.Change // found when it was checked
	did           *nodes.Applied
}

// place is where the document is, for people.
func (d *fileDoc) place() string {
	if d.n > 0 {
		return fmt.Sprintf("%s, document %d", d.file, d.n)
	}
	return d.file
}

// refused says what is wrong with it, and where to find it.
func (d *fileDoc) refused(err error) error {
	if d.name == "" {
		return fmt.Errorf("%s: %w", d.place(), err)
	}
	return fmt.Errorf("%s (%s): %w", d.place(), d.ref, err)
}

// is notes what the document describes.
func (d *fileDoc) is(kind, name string) { d.name, d.ref = name, kind+"/"+name }

// read tells what the document describes.
func (d *fileDoc) read() (err error) {
	text := d.doc.Placed()
	if d.kind, err = manifest.Kind(text); err != nil {
		return err
	}
	switch d.kind {
	case "table":
		t, err := manifest.ParseTable(text)
		d.is(d.kind, t.Table)
		return err
	case "app":
		a, err := manifest.ParseApp(text)
		d.is(d.kind, a.Slug)
		return err
	case "workflow":
		m, probs := manifest.Parse(text)
		var bad []error
		for _, p := range manifest.Errors(probs) {
			bad = append(bad, errors.New(p.String()))
		}
		if m != nil {
			d.is(d.kind, strings.TrimSpace(m.Workflow))
			if m.Settings != nil {
				d.errorWorkflow = strings.TrimSpace(m.Settings.ErrorWorkflow)
			}
		}
		return errors.Join(bad...)
	}
	objs, err := resource.Decode(text)
	if err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), "document 1: "))
	}
	d.obj = objs[0]
	if k := resource.KindOf(d.obj.Kind); k != nil {
		d.obj.Kind, d.obj.Name = k.Name, k.CleanName(d.obj.Name)
	}
	d.is(strings.ToLower(d.obj.Kind), d.obj.Name)
	return nil
}

// fileSet is the documents of the files, in the order they are applied in.
type fileSet struct {
	c      *Client
	docs   []*fileDoc
	tables []string // the ones the files make: using one is no mistake
}

// readFiles reads every document. Files that describe the same thing twice
// are refused: which one counts would be left to chance.
func readFiles(files []nodes.File) (*fileSet, error) {
	s := &fileSet{}
	var bad []error
	seen := map[string]*fileDoc{}
	total := 0
	for _, f := range files {
		docs := manifest.Split(f.Data)
		if total += len(docs); total > MaxDocuments {
			return nil, fmt.Errorf("%s: the files describe more than %d things", f.Name, MaxDocuments)
		}
		for i, doc := range docs {
			d := &fileDoc{file: f.Name, doc: doc}
			if len(docs) > 1 {
				d.n = i + 1
			}
			if err := d.read(); err != nil {
				bad = append(bad, d.refused(err))
				continue
			}
			key := d.ref
			if d.kind == "workflow" { // each project may have one of that name
				key += "\n" + strings.ToLower(manifest.FileProject(doc.Text))
			}
			if first := seen[key]; first != nil {
				bad = append(bad, d.refused(fmt.Errorf("%s describes it too; keep one of them", first.place())))
				continue
			}
			seen[key] = d
			s.docs = append(s.docs, d)
			s.tables = append(s.tables, tablesMade(d.doc.Text)...)
		}
	}
	if len(bad) > 0 {
		return nil, errors.Join(bad...)
	}
	if len(s.docs) == 0 {
		return nil, errors.New("the files are empty: write in them what the workspace should have (kind: container, table: …, workflow: …, app: …)")
	}
	s.order()
	return s, nil
}

// order sorts the documents by kind; a domain that leads to an app of the
// files goes after it, and a workflow after the ones it names.
func (s *fileSet) order() {
	rank := func(d *fileDoc) int {
		if d.last {
			return manifest.Rank("") // after every kind
		}
		return manifest.Rank(d.kind)
	}
	apps := s.names("app")
	for _, d := range s.docs {
		var spec resource.DomainSpec
		if d.obj.Kind != "domain" || resource.DecodeSpec(d.obj, &spec) != nil {
			continue // what is wrong with it is said when it is checked
		}
		for _, p := range spec.To {
			for _, t := range p.Targets {
				d.last = d.last || apps[t.Name] != nil && (t.Kind == "" || t.Kind == "app")
			}
		}
	}
	flows := s.names("workflow")
	done := map[*fileDoc]bool{}
	var sorted []*fileDoc
	var put func(d *fileDoc)
	put = func(d *fileDoc) {
		if done[d] {
			return
		}
		done[d] = true
		if d.kind == "workflow" {
			var root yaml.Node
			_ = yaml.Unmarshal(d.doc.Text, &root) // it was read before
			for _, text := range texts(&root) {
				if other := flows[strings.ToLower(strings.TrimSpace(text))]; other != nil {
					put(other)
				}
			}
		}
		sorted = append(sorted, d)
	}
	for _, d := range s.docs {
		put(d)
	}
	sort.SliceStable(sorted, func(i, j int) bool { return rank(sorted[i]) < rank(sorted[j]) })
	s.docs = sorted
}

// names are the documents of a kind by name, whatever its capitals.
func (s *fileSet) names(kind string) map[string]*fileDoc {
	out := map[string]*fileDoc{}
	for _, d := range s.docs {
		if d.kind == kind {
			out[strings.ToLower(d.name)] = d
		}
	}
	return out
}

// texts are the values written in a YAML tree.
func texts(n *yaml.Node) []string {
	var out []string
	if n.Kind == yaml.ScalarNode {
		out = append(out, n.Value)
	}
	for _, c := range n.Content {
		out = append(out, texts(c)...)
	}
	return out
}

// done is what is known of each document, in their order.
func (s *fileSet) done() []nodes.Applied {
	out := []nodes.Applied{}
	for _, d := range s.docs {
		if d.did != nil {
			out = append(out, *d.did)
		}
	}
	return out
}

// check finds what applying would do, or everything that would be refused.
func (s *fileSet) check(ctx context.Context) error {
	var bad []error
	var infra []*fileDoc
	flows := s.names("workflow")
	for _, d := range s.docs {
		if d.kind == "infra" {
			infra = append(infra, d)
			continue
		}
		var err error
		if e := flows[strings.ToLower(d.errorWorkflow)]; e != nil && e.did != nil && e.did.Action == desk.ActCreated {
			err = s.comesWith(ctx, d)
		} else {
			err = s.one(ctx, d, true)
		}
		if err != nil {
			bad = append(bad, err)
		}
	}
	if err := s.infra(ctx, infra, true); err != nil {
		bad = append(bad, err)
	}
	return errors.Join(bad...)
}

// comesWith answers for a workflow whose error workflow comes with it: the
// server can only check it once that one exists.
func (s *fileSet) comesWith(ctx context.Context, d *fileDoc) error {
	names, err := s.c.workflowNames(ctx)
	if err != nil {
		return err
	}
	d.did = &nodes.Applied{File: d.file, Kind: d.kind, Name: d.name, Action: desk.ActCreated}
	if _, err := names.ID(d.name); err == nil {
		d.did.Action = desk.ActUpdated
	}
	return nil
}

// apply makes the changes, and stops at the first that is refused.
func (s *fileSet) apply(ctx context.Context) error {
	for _, d := range s.docs {
		d.did = nil
	}
	for i := 0; i < len(s.docs); {
		if s.docs[i].kind != "infra" {
			if err := s.one(ctx, s.docs[i], false); err != nil {
				return err
			}
			i++
			continue
		}
		j := i
		for j < len(s.docs) && s.docs[j].kind == "infra" {
			j++
		}
		if err := s.infra(ctx, s.docs[i:j], false); err != nil {
			return err
		}
		i = j
	}
	return nil
}

// one applies a table, a workflow or an app.
func (s *fileSet) one(ctx context.Context, d *fileDoc, dryRun bool) error {
	a, err := ApplyWith(ctx, s.c, d.doc.Placed(), ApplyOptions{Publish: true, DryRun: dryRun, Tables: s.tables})
	if err != nil {
		return d.refused(err)
	}
	if d.kind == "workflow" && !dryRun {
		a.Changes = d.changes // the server lists them only when asked what would change
	}
	d.changes = a.Changes
	d.did = &nodes.Applied{File: d.file, Kind: d.kind, Name: a.Name, Action: a.Action, Changes: a.Changes, Notes: a.Notes, Version: a.Version}
	return nil
}

// infra applies infrastructure in one go: the server puts it in order.
func (s *fileSet) infra(ctx context.Context, docs []*fileDoc, dryRun bool) error {
	if len(docs) == 0 {
		return nil
	}
	objs := make([]resource.Object, 0, len(docs))
	byRef := map[string]*fileDoc{}
	for _, d := range docs {
		objs = append(objs, d.obj)
		byRef[d.ref] = d
	}
	body := map[string]any{"objects": objs, "dryRun": dryRun}
	if dryRun {
		apps := []string{}
		for _, d := range s.docs {
			if d.kind == "app" {
				apps = append(apps, d.name)
			}
		}
		body["apps"] = apps
	}
	results, err := applyInfra(ctx, s.c, body)
	for _, o := range results {
		if d := byRef[o.Kind+"/"+o.Name]; d != nil {
			d.did = &nodes.Applied{File: d.file, Kind: o.Kind, Name: o.Name, Action: o.Action, Changes: o.Changes}
		}
	}
	var one *refusedOne
	if errors.As(err, &one) && byRef[one.Resource] != nil {
		return byRef[one.Resource].refused(errors.New(one.reason()))
	}
	return err
}
