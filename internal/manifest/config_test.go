package manifest

import (
	"strings"
	"testing"
)

func TestConfigRoundTrip(t *testing.T) {
	app := `application: api
image: test/app:1
env:
  PORT: 8080
  MODE: production
  DB_PASSWORD: { secret: main-db, key: password }
files:
  - path: db-password
    secret: main-db
    key: password
  - path: /etc/api/config.yaml
    content: |
      level: info
      retries: 3
    mode: 0640
`
	s, err := ParseApplication([]byte(app))
	if err != nil {
		t.Fatal(err)
	}
	if s.Env["PORT"] != "8080" || s.SecretEnv["DB_PASSWORD"].Key != "password" || len(s.Env) != 2 {
		t.Fatalf("env: %v %v", s.Env, s.SecretEnv)
	}
	if len(s.Files) != 2 || s.Files[0].Path != "/etc/api/config.yaml" || s.Files[0].Mode != "0640" || s.Files[1].Path != "/run/secrets/db-password" {
		t.Fatalf("files: %+v", s.Files)
	}
	out, err := ExportApplication(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"secret: main-db", "key: password", "path: /run/secrets/db-password", "level: info", `mode: "0640"`} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("export lacks %q:\n%s", want, out)
		}
	}
	again, err := ParseApplication(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !s.SameDesired(again) {
		t.Fatalf("round trip changed the application:\n%s", out)
	}
	n1, _ := NormalizeInfra([]byte(app))
	n2, _ := NormalizeInfra(out)
	if string(n1) != string(n2) {
		t.Fatalf("normalized forms differ:\n%s\n---\n%s", n1, n2)
	}

	job := "job: backup\nimage: alpine\nenv: { TOKEN: { secret: s3, key: token }, X: \"1\" }\nfiles: [{ path: /run/secrets/key, secret: s3, key: key, mode: \"0400\" }]\n"
	j, err := ParseJob([]byte(job))
	if err != nil {
		t.Fatal(err)
	}
	if j.SecretEnv["TOKEN"].Secret != "s3" || j.Files[0].Mode != "" {
		t.Fatalf("job: %+v", j)
	}
	jout, _ := ExportJob(j)
	j2, err := ParseJob(jout)
	if err != nil || len(j2.Files) != 1 || j2.SecretEnv["TOKEN"].Key != "token" || j2.Env["X"] != "1" {
		t.Fatalf("job round trip: %v\n%s", err, jout)
	}

	for _, bad := range []string{
		"application: a\nimage: x\nenv: { A: { secret: s } }\n",
		"application: a\nimage: x\nenv: { A: { secret: s, key: k, value: v } }\n",
		"application: a\nimage: x\nenv: { A: [1, 2] }\n",
		"application: a\nimage: x\nfiles: [{ path: /a, content: x, nope: 1 }]\n",
	} {
		if _, err := ParseApplication([]byte(bad)); err == nil {
			t.Errorf("should fail:\n%s", bad)
		}
	}
}
