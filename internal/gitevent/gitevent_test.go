package gitevent

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"testing"
)

func sign(secret, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(body))
	return hex.EncodeToString(m.Sum(nil))
}

// Only who has the secret starts a run, on every host.
func TestVerify(t *testing.T) {
	body := `{"ref":"refs/heads/main"}`
	h := func(k, v string) http.Header { x := http.Header{}; x.Set(k, v); return x }
	ok := []struct {
		provider string
		h        http.Header
	}{
		{GitHub, h("X-Hub-Signature-256", "sha256="+sign("s3", body))},
		{Gitea, h("X-Gitea-Signature", sign("s3", body))},
		{Gitea, h("X-Forgejo-Signature", sign("s3", body))},
		{GitLab, h("X-Gitlab-Token", "s3")},
	}
	for _, c := range ok {
		if err := Verify(c.provider, "s3", c.h, []byte(body)); err != nil {
			t.Errorf("%s %v: %v", c.provider, c.h, err)
		}
		if err := Verify(c.provider, "other", c.h, []byte(body)); !errors.Is(err, ErrSignature) {
			t.Errorf("%s accepted a wrong secret: %v", c.provider, err)
		}
		if c.provider != GitLab {
			if err := Verify(c.provider, "s3", c.h, []byte(body+" ")); !errors.Is(err, ErrSignature) {
				t.Errorf("%s accepted a changed body: %v", c.provider, err)
			}
		}
		if err := Verify(c.provider, "s3", http.Header{}, []byte(body)); !errors.Is(err, ErrSignature) {
			t.Errorf("%s accepted an unsigned request: %v", c.provider, err)
		}
		if err := Verify(c.provider, "", c.h, []byte(body)); err == nil {
			t.Errorf("%s accepted a trigger without a secret", c.provider)
		}
	}
}

func TestParse(t *testing.T) {
	hub := func(ev string) http.Header { x := http.Header{}; x.Set("X-GitHub-Event", ev); return x }
	push := `{"ref":"refs/heads/main","before":"aaa","after":"bbb","repository":{"full_name":"ana/shop","html_url":"https://github.com/ana/shop","clone_url":"https://github.com/ana/shop.git"},
		"head_commit":{"message":"fix the cart\n\nlong text","author":{"name":"Ana"}},"sender":{"login":"ana"}}`
	ev, err := Parse(GitHub, hub("push"), []byte(push))
	if err != nil || ev.Kind != Push || ev.Branch != "main" || ev.Commit != "bbb" || ev.Repository != "ana/shop" || ev.Message != "fix the cart" || ev.Author != "Ana" || ev.Sender != "ana" || ev.Deleted {
		t.Fatalf("github push: %+v %v", ev, err)
	}
	ev, _ = Parse(GitHub, hub("push"), []byte(`{"ref":"refs/tags/v1.2","after":"ccc","repository":{"full_name":"ana/shop"}}`))
	if ev.Kind != Tag || ev.Tag != "v1.2" {
		t.Errorf("github tag: %+v", ev)
	}
	ev, _ = Parse(GitHub, hub("push"), []byte(`{"ref":"refs/heads/old","after":"`+zeros+`","repository":{}}`))
	if !ev.Deleted || Wanted(ev, nil, nil) {
		t.Errorf("a deleted branch: %+v", ev)
	}
	ev, err = Parse(GitHub, hub("pull_request"), []byte(`{"action":"synchronize","number":7,"pull_request":{"title":"Cart","user":{"login":"bob"},
		"head":{"ref":"cart","sha":"ddd","repo":{"clone_url":"https://github.com/bob/shop.git"}},"base":{"ref":"main"}},"repository":{"full_name":"ana/shop","clone_url":"https://github.com/ana/shop.git"}}`))
	if err != nil || ev.Kind != PullRequest || ev.Number != 7 || ev.Action != "updated" || ev.Branch != "cart" || ev.BaseBranch != "main" || ev.Commit != "ddd" || ev.CloneURL != "https://github.com/bob/shop.git" {
		t.Errorf("github pull request: %+v %v", ev, err)
	}
	if ev, _ := Parse(GitHub, hub("ping"), []byte(`{"zen":"x"}`)); ev.Kind != Ping || Wanted(ev, nil, nil) {
		t.Errorf("ping: %+v", ev)
	}
	if _, err := Parse(GitHub, hub("issues"), []byte(`{}`)); !errors.Is(err, ErrUnknown) {
		t.Errorf("issues: %v", err)
	}
	gitea := http.Header{}
	gitea.Set("X-Gitea-Event", "push")
	ev, _ = Parse(Gitea, gitea, []byte(`{"ref":"refs/heads/dev","after":"eee","commits":[{"message":"newest","author":{"name":"Lia"}},{"message":"older"}],"repository":{"full_name":"lia/api","clone_url":"https://git.example.com/lia/api.git"},"pusher":{"name":"lia"}}`))
	if ev.Branch != "dev" || ev.Message != "newest" || ev.Author != "Lia" || ev.Provider != Gitea {
		t.Errorf("gitea push: %+v", ev)
	}
	ev, err = Parse(GitLab, http.Header{}, []byte(`{"object_kind":"push","ref":"refs/heads/main","after":"fff","user_username":"rui",
		"project":{"path_with_namespace":"team/site","web_url":"https://gitlab.com/team/site","git_http_url":"https://gitlab.com/team/site.git"},
		"commits":[{"message":"older"},{"message":"newest","author":{"name":"Rui"}}]}`))
	if err != nil || ev.Branch != "main" || ev.Commit != "fff" || ev.Message != "newest" || ev.Repository != "team/site" || ev.CloneURL == "" {
		t.Errorf("gitlab push: %+v %v", ev, err)
	}
	ev, _ = Parse(GitLab, http.Header{}, []byte(`{"object_kind":"merge_request","user":{"username":"rui"},"project":{"path_with_namespace":"team/site"},
		"object_attributes":{"iid":3,"title":"New home","action":"open","source_branch":"home","target_branch":"main","last_commit":{"id":"ggg"}}}`))
	if ev.Kind != PullRequest || ev.Number != 3 || ev.Action != "opened" || ev.Commit != "ggg" || ev.BaseBranch != "main" {
		t.Errorf("gitlab merge request: %+v", ev)
	}
}

func TestWanted(t *testing.T) {
	push := func(b string) Event { return Event{Kind: Push, Branch: b, Commit: "a"} }
	for _, c := range []struct {
		ev       Event
		kinds    []string
		branches []string
		want     bool
	}{
		{push("main"), nil, nil, true},
		{push("main"), []string{Tag}, nil, false},
		{push("dev"), nil, []string{"main"}, false},
		{push("release/1.2"), nil, []string{"main", "release/*"}, true},
		{push("release/1.2/fix"), nil, []string{"release/*"}, true},
		{Event{Kind: Tag, Tag: "v1", Commit: "a"}, nil, []string{"main"}, true},
		{Event{Kind: PullRequest, Action: "opened", Branch: "x", BaseBranch: "main"}, nil, []string{"main"}, true},
		{Event{Kind: PullRequest, Action: "opened", Branch: "x", BaseBranch: "dev"}, nil, []string{"main"}, false},
		{Event{Kind: PullRequest, Action: "merged", BaseBranch: "main"}, nil, nil, false},
		{Event{Kind: PullRequest, Action: "labeled", BaseBranch: "main"}, nil, nil, false},
	} {
		if got := Wanted(c.ev, c.kinds, c.branches); got != c.want {
			t.Errorf("%+v kinds %v branches %v: %v", c.ev, c.kinds, c.branches, got)
		}
	}
}
