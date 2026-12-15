// Package gitevent reads what a git host (GitHub, GitLab, Gitea or Forgejo)
// sends when code changes: it proves the request came from the host and
// turns each host's own format into one Event.
package gitevent

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"strings"
)

// Providers are the hosts understood.
const (
	GitHub = "github"
	GitLab = "gitlab"
	Gitea  = "gitea" // Gitea and Forgejo
)

// Kinds of event.
const (
	Push        = "push"
	Tag         = "tag"
	PullRequest = "pull_request"
	Ping        = "ping" // the host's test delivery; nothing changed
)

// Event is a change of code, the same for every host.
type Event struct {
	Provider string `json:"provider"`
	Kind     string `json:"event"`
	// Repository: "owner/name", where it opens in a browser and where it is cloned from.
	Repository string `json:"repository"`
	URL        string `json:"url"`
	CloneURL   string `json:"cloneUrl"`
	// Ref as the host names it (refs/heads/main), and its short forms.
	Ref    string `json:"ref"`
	Branch string `json:"branch,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Commit string `json:"commit"`
	Before string `json:"before,omitempty"`
	// Message and Author of the newest commit.
	Message string `json:"message,omitempty"`
	Author  string `json:"author,omitempty"`
	Sender  string `json:"sender,omitempty"`
	// Deleted: the branch or tag was removed; there is no code to build.
	Deleted bool `json:"deleted,omitempty"`
	// Pull (merge) request fields.
	Number     int    `json:"number,omitempty"`
	Title      string `json:"title,omitempty"`
	Action     string `json:"action,omitempty"` // opened, updated, closed, merged…
	BaseBranch string `json:"baseBranch,omitempty"`
}

// ErrSignature means the request does not prove it came from the host.
var ErrSignature = errors.New("the signature does not match this trigger's secret")

// ErrUnknown means the request is not an event this package reads.
var ErrUnknown = errors.New("not a push, tag or pull request event")

// Verify checks that body was sent by someone who has secret, the way each
// host proves it: GitHub and Gitea sign the body (HMAC-SHA256), GitLab
// sends the secret itself in a header.
func Verify(provider, secret string, h http.Header, body []byte) error {
	if secret == "" {
		return errors.New("this trigger has no secret")
	}
	switch provider {
	case GitHub:
		return checkMAC(strings.TrimPrefix(h.Get("X-Hub-Signature-256"), "sha256="), secret, body)
	case Gitea:
		sig := h.Get("X-Gitea-Signature")
		if sig == "" {
			sig = h.Get("X-Forgejo-Signature")
		}
		if sig == "" { // both also send GitHub's header
			sig = strings.TrimPrefix(h.Get("X-Hub-Signature-256"), "sha256=")
		}
		return checkMAC(sig, secret, body)
	case GitLab:
		if subtle.ConstantTimeCompare([]byte(h.Get("X-Gitlab-Token")), []byte(secret)) != 1 {
			return ErrSignature
		}
		return nil
	}
	return errors.New("unknown git host: " + provider)
}

func checkMAC(sig, secret string, body []byte) error {
	got, err := hex.DecodeString(sig)
	if err != nil || len(got) == 0 {
		return ErrSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return ErrSignature
	}
	return nil
}

// Parse reads a verified request. Events other than a push, a tag or a pull
// request return ErrUnknown.
func Parse(provider string, h http.Header, body []byte) (Event, error) {
	var p map[string]any
	if err := json.Unmarshal(body, &p); err != nil {
		return Event{}, errors.New("the body is not JSON (set the host to send application/json)")
	}
	var ev Event
	var err error
	switch provider {
	case GitHub:
		ev, err = hubEvent(h.Get("X-GitHub-Event"), p)
	case Gitea:
		name := h.Get("X-Gitea-Event")
		if name == "" {
			name = h.Get("X-Forgejo-Event")
		}
		if name == "" {
			name = h.Get("X-GitHub-Event")
		}
		ev, err = hubEvent(name, p)
	case GitLab:
		ev, err = labEvent(p)
	default:
		return Event{}, errors.New("unknown git host: " + provider)
	}
	if err != nil {
		return Event{}, err
	}
	ev.Provider = provider
	if i := strings.IndexByte(ev.Message, '\n'); i >= 0 && ev.Kind != PullRequest {
		ev.Message = strings.TrimSpace(ev.Message[:i])
	}
	return ev, nil
}

const zeros = "0000000000000000000000000000000000000000"

// refNames splits refs/heads/x and refs/tags/x.
func (e *Event) refNames() {
	switch {
	case strings.HasPrefix(e.Ref, "refs/heads/"):
		e.Branch, e.Kind = strings.TrimPrefix(e.Ref, "refs/heads/"), Push
	case strings.HasPrefix(e.Ref, "refs/tags/"):
		e.Tag, e.Kind = strings.TrimPrefix(e.Ref, "refs/tags/"), Tag
	default:
		e.Kind = Push
	}
	if e.Commit == zeros || e.Commit == "" {
		e.Deleted = true
	}
}

// hubEvent reads GitHub's format, which Gitea and Forgejo follow.
func hubEvent(name string, p map[string]any) (Event, error) {
	repo := obj(p, "repository")
	ev := Event{Repository: str(repo, "full_name"), URL: str(repo, "html_url"), CloneURL: str(repo, "clone_url"),
		Sender: first(str(obj(p, "sender"), "login"), str(obj(p, "pusher"), "name"))}
	switch name {
	case "ping":
		ev.Kind = Ping
	case "push":
		ev.Ref, ev.Commit, ev.Before = str(p, "ref"), str(p, "after"), str(p, "before")
		head := obj(p, "head_commit")
		if len(head) == 0 { // Gitea lists the commits, newest first
			if list, _ := p["commits"].([]any); len(list) > 0 {
				head, _ = list[0].(map[string]any)
			}
		}
		ev.Message = str(head, "message")
		ev.Author = first(str(obj(head, "author"), "name"), str(obj(head, "author"), "username"))
		ev.refNames()
	case "pull_request":
		pr := obj(p, "pull_request")
		head, base := obj(pr, "head"), obj(pr, "base")
		ev.Kind, ev.Number, ev.Title, ev.Action = PullRequest, num(p, "number"), str(pr, "title"), str(p, "action")
		ev.Branch, ev.BaseBranch, ev.Commit = str(head, "ref"), str(base, "ref"), str(head, "sha")
		ev.Ref, ev.Author, ev.Message = "refs/heads/"+ev.Branch, str(obj(pr, "user"), "login"), str(pr, "title")
		if ev.Action == "synchronize" || ev.Action == "synchronized" {
			ev.Action = "updated"
		}
		if ev.Action == "closed" && pr["merged"] == true {
			ev.Action = "merged"
		}
		// The code to build is in the contributor's repository when it is a fork.
		if u := str(obj(head, "repo"), "clone_url"); u != "" {
			ev.CloneURL = u
		}
	default:
		return Event{}, ErrUnknown
	}
	return ev, nil
}

func labEvent(p map[string]any) (Event, error) {
	proj := obj(p, "project")
	ev := Event{Repository: str(proj, "path_with_namespace"), URL: str(proj, "web_url"), CloneURL: str(proj, "git_http_url"),
		Sender: first(str(p, "user_username"), str(obj(p, "user"), "username"))}
	switch str(p, "object_kind") {
	case "push", "tag_push":
		ev.Ref, ev.Commit, ev.Before = str(p, "ref"), str(p, "after"), str(p, "before")
		if ev.Commit == "" {
			ev.Commit = str(p, "checkout_sha")
		}
		if list, _ := p["commits"].([]any); len(list) > 0 { // oldest first
			last, _ := list[len(list)-1].(map[string]any)
			ev.Message, ev.Author = str(last, "message"), str(obj(last, "author"), "name")
		}
		ev.refNames()
	case "merge_request":
		a := obj(p, "object_attributes")
		ev.Kind, ev.Number, ev.Title = PullRequest, num(a, "iid"), str(a, "title")
		ev.Branch, ev.BaseBranch = str(a, "source_branch"), str(a, "target_branch")
		ev.Commit, ev.Ref, ev.Message = str(obj(a, "last_commit"), "id"), "refs/heads/"+str(a, "source_branch"), str(a, "title")
		ev.Author = ev.Sender
		switch str(a, "action") {
		case "open", "reopen":
			ev.Action = "opened"
		case "update":
			ev.Action = "updated"
		case "merge":
			ev.Action = "merged"
		case "close":
			ev.Action = "closed"
		default:
			ev.Action = str(a, "action")
		}
		if u := str(obj(a, "source"), "git_http_url"); u != "" {
			ev.CloneURL = u
		}
	default:
		return Event{}, ErrUnknown
	}
	return ev, nil
}

// Wanted says whether a trigger set up for these kinds and branch patterns
// starts for ev. Patterns are names with * (main, release/*); none means
// every branch. A tag passes the branch filter; a pull request is matched by
// the branch it wants to enter; a deleted branch or tag never starts a run.
func Wanted(ev Event, kinds, branches []string) bool {
	if ev.Kind == Ping || ev.Deleted {
		return false
	}
	if len(kinds) > 0 && !contains(kinds, ev.Kind) {
		return false
	}
	if ev.Kind == PullRequest && (ev.Action == "closed" || ev.Action == "merged" || (ev.Action != "opened" && ev.Action != "updated" && ev.Action != "reopened")) {
		return false
	}
	if len(branches) == 0 || ev.Kind == Tag {
		return true
	}
	name := ev.Branch
	if ev.Kind == PullRequest {
		name = ev.BaseBranch
	}
	for _, pat := range branches {
		if ok, _ := path.Match(pat, name); ok || pat == name {
			return true
		}
		// release/* also covers release/1.2/hotfix.
		if strings.HasSuffix(pat, "/*") && strings.HasPrefix(name, strings.TrimSuffix(pat, "*")) {
			return true
		}
	}
	return false
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func obj(m map[string]any, k string) map[string]any {
	v, _ := m[k].(map[string]any)
	return v
}

func str(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}

func num(m map[string]any, k string) int {
	v, _ := m[k].(float64)
	return int(v)
}

func first(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
