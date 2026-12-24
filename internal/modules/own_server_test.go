package modules

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// step finds a step of an official module by the name workflows hold.
func step(t *testing.T, typ string, tr http.RoundTripper) nodes.Node {
	t.Helper()
	reg := nodes.NewRegistry()
	m := &Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(time.Second), Choices: &memChoices{used: map[string]int{typ: 1}}, Transport: tr}
	official(t, m, os.DirFS("../../modules"))
	syncNow(t, m)
	n, ok := reg.Get(typ)
	if !ok {
		t.Fatalf("no step %s", typ)
	}
	return n
}

// What was built in before keeps the names saved in workflows and connections.
func TestOfficialModulesKeepTheOldNames(t *testing.T) {
	for typ, cred := range map[string]string{"telegram.sendMessage": "telegramApi", "trigger.telegram": "telegramApi", "jenkins.build": "jenkins",
		"awx.launch": "awx", "slack.webhook": "slackWebhook", "discord.webhook": "discordWebhook"} {
		d := step(t, typ, nil).Descriptor()
		if d.Type != typ || len(d.Credentials) != 1 || d.Credentials[0] != cred || d.Logo == "" {
			t.Errorf("%s: %+v", typ, d)
		}
	}
	if d := step(t, "awx.launch", nil).Descriptor(); d.Risk != nodes.RiskDestructive {
		t.Errorf("awx.launch: risk %s", d.Risk)
	}
}

// Jenkins answers with its own address; the build is followed at the one in
// the connection, until it ends.
func TestJenkinsBuild(t *testing.T) {
	built := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "ana" || p != "T" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/ci/job/team/job/app/build":
			w.Header().Set("Location", "https://jenkins.internal.example/ci/queue/item/5/")
			w.WriteHeader(201)
		case "/ci/queue/item/5/api/json":
			fmt.Fprint(w, `{"executable": {"number": 8, "url": "https://jenkins.internal.example/ci/job/team/job/app/8/"}}`)
		case "/ci/job/team/job/app/8/api/json":
			built++
			fmt.Fprint(w, `{"building": false, "result": "SUCCESS", "duration": 1200}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	n := step(t, "jenkins.build", nil)
	run := func(params, cred map[string]any) (domain.Item, error) {
		res, err := n.Execute(&fakeCtx{params: params, cred: cred})
		if err != nil {
			return nil, err
		}
		return res["main"][0], nil
	}
	cred := map[string]any{"url": srv.URL + "/ci/", "username": "ana", "apiToken": "T"}
	out, err := run(map[string]any{"job": "/team/app", "wait": true, "timeout": 1.0}, cred)
	if err != nil || out["result"] != "SUCCESS" || fmt.Sprint(out["buildNumber"]) != "8" || built != 1 {
		t.Fatalf("%v %v", out, err)
	}
	if out, err = run(map[string]any{"job": "team/app", "wait": false}, cred); err != nil || out["queueUrl"] == "" || out["result"] != nil {
		t.Errorf("without waiting: %v %v", out, err)
	}
	if _, err = run(map[string]any{"job": "other", "wait": true}, cred); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a job that does not exist: %v", err)
	}
}

// AWX with a certificate of its own answers only when the connection says so.
func TestAWXWithItsOwnCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer T":
			w.WriteHeader(401)
		case strings.HasSuffix(r.URL.Path, "/launch/"):
			fmt.Fprint(w, `{"job": 31, "status": "pending"}`)
		case strings.HasSuffix(r.URL.Path, "/stdout/"):
			fmt.Fprint(w, strings.Repeat("ok ", 1<<20))
		default:
			fmt.Fprint(w, `{"status": "failed", "failed": true, "elapsed": 3.5}`)
		}
	}))
	defer srv.Close()
	n := step(t, "awx.launch", nil)
	params := map[string]any{"templateId": "9", "wait": true, "includeOutput": true}
	cred := map[string]any{"url": srv.URL, "token": "T", "insecure": false}
	if _, err := n.Execute(&fakeCtx{params: params, cred: cred}); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("a certificate nobody vouches for: %v", err)
	}
	cred["insecure"] = true
	res, err := n.Execute(&fakeCtx{params: params, cred: cred})
	if err != nil {
		t.Fatal(err)
	}
	out := res["main"][0]
	if text, _ := out["stdout"].(string); out["status"] != "failed" || out["failed"] != true || out["jobId"] != "31" || len(text) != 2<<20 {
		t.Errorf("%v %v %v, %d of output", out["status"], out["failed"], out["jobId"], len(text))
	}
}

// Without the certificate check a redirect stays at that server, even when
// the module may call the other one.
func TestUncheckedServerDoesNotRedirectAway(t *testing.T) {
	reached := false
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	srv := httptest.NewTLSServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer srv.Close()
	spec := CredentialSpec{Name: "s", HostFrom: "url", SkipTLSFrom: "insecure"}
	n := &node{m: Manifest{Module: "shop", Hosts: []string{"127.0.0.1"}, Credentials: []CredentialSpec{spec}}}
	(&Manager{}).connect(n)
	ctx := reaching(t.Context(), spec, map[string]any{"url": srv.URL, "insecure": true})
	_, err := n.do(ctx, map[string]any{"url": srv.URL, "method": "GET"})
	if err == nil || !strings.Contains(err.Error(), "may not redirect") || reached {
		t.Fatalf("reached %v: %v", reached, err)
	}
}

// Only the server written in the connection is added to a module's hosts.
func TestOwnServerIsExact(t *testing.T) {
	spec := CredentialSpec{HostFrom: "url", SkipTLSFrom: "insecure"}
	n := &node{m: Manifest{Module: "shop", Hosts: []string{"api.example.com"}}}
	for _, c := range []struct {
		conn, ask string
		ok        bool
	}{
		{"https://ci.example.test", "https://CI.example.test:443/x", true},
		{"http://ci.example.test:8080/path", "http://ci.example.test:8080/other", true},
		{"https://ci.example.test", "http://ci.example.test/x", false},
		{"https://ci.example.test", "https://ci.example.test:8443/x", false},
		{"https://ci.example.test", "https://b.ci.example.test/x", false},
		{"https://ci.example.test", "https://api.example.com/x", true},
		{"ftp://ci.example.test", "ftp://ci.example.test/x", false},
		{"", "https://ci.example.test/x", false},
	} {
		ctx := reaching(context.Background(), spec, map[string]any{"url": c.conn})
		u, _ := url.Parse(c.ask)
		if err := n.check(ctx, u); (err == nil) != c.ok {
			t.Errorf("%s asking %s: %v", c.conn, c.ask, err)
		}
	}
}

// A request that fails does not show its address: some services take the
// secret in it.
func TestRequestErrorsHoldNoSecret(t *testing.T) {
	srv := httptest.NewServer(nil)
	srv.Close()
	n := step(t, "slack.webhook", nil)
	for _, u := range []string{srv.URL + "/SECRET", "http://bad host/SECRET"} {
		_, err := n.Execute(&fakeCtx{params: map[string]any{"text": "Hi"}, cred: map[string]any{"url": u}})
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%v", err)
		}
	}
}

type telegramFake struct {
	pending []string
	asked   []string
	refuse  int
}

func (f *telegramFake) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	off := r.URL.Query().Get("offset")
	f.asked = append(f.asked, off+"/"+r.URL.Query().Get("timeout"))
	if f.refuse != 0 {
		w.WriteHeader(f.refuse)
		fmt.Fprint(w, `{"ok": false, "description": "Unauthorized"}`)
		return w.Result(), nil
	}
	var from float64
	_ = json.Unmarshal([]byte(off), &from)
	var out []string
	for _, u := range f.pending {
		var x struct{ Update_id float64 }
		_ = json.Unmarshal([]byte(u), &x)
		if x.Update_id >= from {
			out = append(out, u)
		}
	}
	fmt.Fprintf(w, `{"ok": true, "result": [%s]}`, strings.Join(out, ","))
	return w.Result(), nil
}

func TestTelegramTrigger(t *testing.T) {
	msg := func(id, chat int, text string) string {
		return fmt.Sprintf(`{"update_id": %d, "message": {"message_id": %d, "date": 1800000000, "text": %q, "chat": {"id": %d, "type": "private"}, "from": {"id": %d, "first_name": "Ana", "last_name": "Lima", "username": "ana"}}}`, id, id, text, chat, chat)
	}
	fake := &telegramFake{}
	trig := step(t, "trigger.telegram", fake).(nodes.PollTrigger)
	if d := trig.Descriptor(); d.Webhook != "" || strings.Contains(d.AgentHints, "/hooks/m/") || d.Kind != nodes.KindTrigger {
		t.Errorf("%+v", d)
	}
	cred, params := map[string]any{"token": "T"}, map[string]any{"chatId": "7123456789"}
	poll := func(state map[string]any) []nodes.News {
		t.Helper()
		news, err := trig.Poll(t.Context(), params, cred, state)
		if err != nil {
			t.Fatal(err)
		}
		return news
	}
	if n := poll(nil); len(n) != 1 || n[0].Event != nil || fmt.Sprint(n[0].State["offset"]) != "1" {
		t.Fatalf("a bot nobody wrote to: %v", n)
	}
	fake.pending = []string{msg(10, 7123456789, "old")}
	if n := poll(nil); fmt.Sprint(n[0].State["offset"]) != "11" || fake.asked[1] != "-1/0" {
		t.Fatalf("first check: %v %v", n, fake.asked)
	}
	fake.pending = append(fake.pending, msg(11, 7123456789, "hello"), msg(12, 8, "someone else"), `{"update_id": 13}`)
	n := poll(map[string]any{"offset": 11.0, "credential": "c"})
	if len(n) != 3 || n[1].Event != nil || n[2].Event != nil || fmt.Sprint(n[2].State["offset"]) != "14" || fake.asked[2] != "11/20" {
		t.Fatalf("news: %v %v", n, fake.asked)
	}
	ev := n[0].Event
	if ev["chatId"] != "7123456789" || ev["text"] != "hello" || ev["fromName"] != "Ana Lima" || ev["messageId"] != "11" || ev["chatType"] != "private" {
		t.Errorf("event: %v", ev)
	}

	// A test of the draft takes a message that is waiting, and says so when there is none.
	res, err := trig.Execute(&fakeCtx{params: params, cred: cred})
	if err != nil || res["main"][0]["text"] != "hello" {
		t.Errorf("test run: %v %v", res, err)
	}
	fake.pending = nil
	if _, err := trig.Execute(&fakeCtx{params: params, cred: cred}); err == nil || !strings.Contains(err.Error(), "no message is waiting") {
		t.Errorf("nothing waiting: %v", err)
	}
	if res, err := trig.Execute(&fakeCtx{input: []domain.Item{ev}}); err != nil || res["main"][0]["text"] != "hello" {
		t.Errorf("a real run: %v %v", res, err)
	}
	for code, want := range map[int]string{401: "Telegram refused: Unauthorized", 409: "one place only"} {
		fake.refuse = code
		if _, err := trig.Poll(t.Context(), params, cred, map[string]any{"offset": 1.0}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v", code, err)
		}
	}
}

// A failure stays on its own item when the step goes on after errors.
func TestModuleStepGoesOnAfterAnError(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(500) }))
	defer srv.Close()
	n := step(t, "discord.webhook", nil)
	c := &fakeCtx{params: map[string]any{"text": "Hi"}, cred: map[string]any{"url": srv.URL}, input: []domain.Item{{"n": 1}, {"n": 2}}}
	if _, err := n.Execute(c); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("%v", err)
	}
	if calls != 1 {
		t.Errorf("%d requests: the first failure stops the step", calls)
	}
	c.node.ContinueOnFail = true
	res, err := n.Execute(c)
	if err != nil || len(res["main"]) != 2 || res["main"][1]["n"] != 2 || res["main"][1]["error"] == nil {
		t.Errorf("%v %v", res, err)
	}
}

func TestParseOwnServerAndPoll(t *testing.T) {
	base := "module: ok\nversion: '1'\nname: Ok\nhosts: []\ncredentials:\n  - {name: s, displayName: S, hostFrom: url, fields: [{name: url, label: U, type: string}, {name: skip, label: K, type: boolean}]}\nnodes:\n  - {type: x, displayName: X, description: d, credential: s, script: x.js, maxMinutes: 60}\n"
	if _, err := Parse([]byte(base)); err != nil {
		t.Fatal(err)
	}
	poll := "triggers:\n  - {type: n, displayName: N, description: d, poll: p.js, output: [{name: a}]}\n"
	if _, err := Parse([]byte(base + poll)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"no such field":         strings.Replace(base, "hostFrom: url", "hostFrom: address", 1),
		"skip is not yes/no":    strings.Replace(base, "hostFrom: url", "hostFrom: url, skipTLSFrom: url", 1),
		"skip without a server": strings.Replace(base, "hostFrom: url", "skipTLSFrom: skip", 1),
		"no host at all":        strings.Replace(base, "hostFrom: url, ", "", 1),
		"too long":              strings.Replace(base, "60", "100000", 1),
		"minutes of a request":  strings.Replace(base, "script: x.js", "request: {method: GET, url: 'https://a.b'}", 1),
		"poll outside":          base + strings.Replace(poll, "p.js", "../p.js", 1),
		"poll and events":       base + strings.Replace(poll, "poll: p.js", "poll: p.js, events: e.js", 1),
		"hidden required":       strings.Replace(base, "maxMinutes: 60", "params: [{name: a, label: A, type: string, required: true, advanced: true}]", 1),
		"poll without output":   base + strings.Replace(poll, "output: [{name: a}]", "output: []", 1),
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The names from before modules are the official modules': a community one can
// neither use them nor be called by their first word.
func TestOldNamesAreOfficial(t *testing.T) {
	y := "module: %s\nversion: '1'\nname: Chat\nhosts: [a.b]\nnodes:\n  - {type: hook, %sdisplayName: X, description: d, request: {method: GET, url: 'https://a.b'}}\n"
	m := &Manager{Dir: t.TempDir(), Registry: nodes.NewRegistry(), JS: script.New(time.Second)}
	official(t, m, fstest.MapFS{"chat-app/module.yaml": {Data: []byte(fmt.Sprintf(y, "chat-app", "as: chat.webhook, "))}})
	syncNow(t, m)
	if _, err := m.InstallOfficial(t.Context(), "chat-app"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Registry.Get("chat.webhook"); !ok {
		t.Fatal("the old name is not there")
	}
	for _, bad := range []string{fmt.Sprintf(y, "chat", ""), fmt.Sprintf(y, "mine", "as: http.request, ")} {
		if _, err := m.InstallArchive(zipOf(t, map[string]string{"module.yaml": bad}), "", "owner/repo"); err == nil || !strings.Contains(err.Error(), "official") {
			t.Errorf("%v", err)
		}
	}
}
