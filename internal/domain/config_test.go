package domain

import "testing"

func TestConfigNormalize(t *testing.T) {
	s := Service{Name: "web", Image: "x",
		Env:       map[string]string{"MODE": "prod"},
		SecretEnv: map[string]SecretRef{"DB_PASSWORD": {Secret: " main-db ", Key: "password"}},
		Files: []ConfigFile{
			{Path: "/etc/app.yaml", Content: "a: 1", Mode: "644"},
			{Path: "db-password", Secret: "main-db", Key: "password", Mode: "0o400"},
			{Path: "/run/secrets/token", Secret: "api", Key: "token", Mode: "0440"},
		}}
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	if s.SecretEnv["DB_PASSWORD"].Secret != "main-db" {
		t.Fatalf("secret name not trimmed: %+v", s.SecretEnv)
	}
	f := s.Files
	if f[0].Path != "/etc/app.yaml" || f[1].Path != "/run/secrets/db-password" || f[2].Path != "/run/secrets/token" {
		t.Fatalf("paths: %+v", f)
	}
	if f[0].Mode != "" || f[1].Mode != "" || f[2].Mode != "0440" {
		t.Fatalf("modes should be canonical (empty for the default): %+v", f)
	}
	if f[0].FileMode() != 0o644 || f[1].FileMode() != 0o400 || f[2].FileMode() != 0o440 {
		t.Fatalf("file modes: %o %o %o", f[0].FileMode(), f[1].FileMode(), f[2].FileMode())
	}
	if got := s.Secrets(); len(got) != 2 || got[0] != "secret/api" || got[1] != "secret/main-db" {
		t.Fatalf("secrets: %v", got)
	}

	for name, bad := range map[string]Service{
		"both env and secret": {Name: "a", Image: "x", Env: map[string]string{"A": "1"}, SecretEnv: map[string]SecretRef{"A": {Secret: "s", Key: "k"}}},
		"no key":              {Name: "a", Image: "x", SecretEnv: map[string]SecretRef{"A": {Secret: "s"}}},
		"bad var":             {Name: "a", Image: "x", SecretEnv: map[string]SecretRef{"A=B": {Secret: "s", Key: "k"}}},
		"relative text file":  {Name: "a", Image: "x", Files: []ConfigFile{{Path: "conf", Content: "x"}}},
		"under proc":          {Name: "a", Image: "x", Files: []ConfigFile{{Path: "/proc/x", Content: "x"}}},
		"unclean":             {Name: "a", Image: "x", Files: []ConfigFile{{Path: "/etc/../x", Content: "x"}}},
		"twice":               {Name: "a", Image: "x", Files: []ConfigFile{{Path: "/a", Content: "x"}, {Path: "/a"}}},
		"text and secret":     {Name: "a", Image: "x", Files: []ConfigFile{{Path: "/a", Content: "x", Secret: "s", Key: "k"}}},
		"bad mode":            {Name: "a", Image: "x", Files: []ConfigFile{{Path: "/a", Mode: "999"}}},
	} {
		if err := bad.Normalize(); err == nil {
			t.Errorf("%s: should be invalid", name)
		}
	}
}

func TestConfigDigestAndEquality(t *testing.T) {
	refs := map[string]SecretRef{"P": {Secret: "db", Key: "password"}}
	if ConfigDigest(nil, nil, nil) != "" {
		t.Fatal("no configuration must not change the spec hash")
	}
	if WithConfig("abc", "") != "abc" {
		t.Fatal("an empty digest keeps the hash")
	}
	a := ConfigDigest(refs, nil, map[string]string{"db": "id@1"})
	b := ConfigDigest(refs, nil, map[string]string{"db": "id@2"})
	if a == "" || a == b {
		t.Fatal("a new connection version must change the digest")
	}
	s1 := Service{Name: "web", Image: "x", Replicas: 1}
	s2 := s1
	s2.Files = []ConfigFile{{Path: "/a", Content: "x"}}
	if s1.SameDesired(s2) {
		t.Fatal("a new file must count as a change")
	}
}
