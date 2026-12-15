package ctl

import "testing"

func TestSplitDocs(t *testing.T) {
	docs := splitDocs([]byte("---\napplication: web\nimage: x\n---\n\n---  \nroute: web\npath: /\n"))
	if len(docs) != 2 || string(docs[0]) != "application: web\nimage: x\n" || string(docs[1]) != "route: web\npath: /\n" {
		t.Fatalf("%q", docs)
	}
}

func TestKindOf(t *testing.T) {
	for in, want := range map[string]string{"apps": "application", "application": "application", "Routes": "route", "job": "job", "images": "image"} {
		if got, err := kindOf(in); err != nil || got != want {
			t.Errorf("kindOf(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := kindOf("workflow"); err == nil {
		t.Error("workflow is not an infrastructure kind")
	}
}

func TestOwnerOf(t *testing.T) {
	for want, ct := range map[string]containerInfo{
		"application web-api": {Name: "web-api-3f2a1", Labels: map[string]string{"io.capivaraflow.service": "id"}},
		"job backup":          {Name: "backup-9c", Labels: map[string]string{labelJob: "id"}},
		"workflow":            {Name: "code-1", Labels: map[string]string{"io.capivaraflow.workflow": "wf"}},
		"-":                   {Name: "other"},
	} {
		if got := ownerOf(ct); got != want {
			t.Errorf("ownerOf(%s) = %q, want %q", ct.Name, got, want)
		}
	}
}
