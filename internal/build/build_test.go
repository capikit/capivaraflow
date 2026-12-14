package build

import (
	"strings"
	"testing"
)

func TestParseDockerfile(t *testing.T) {
	p, err := ParseDockerfile([]byte(`# syntax=docker/dockerfile:1
ARG BASE=alpine:3.20
FROM ${BASE} AS deps
RUN apk add --no-cache \
    ffmpeg \
    # a comment inside
    curl
FROM deps
ENV A=1 B="two words"
ENV OLD value with spaces
WORKDIR /app
COPY --chown=app:app src/ ./src/
COPY --from=deps /usr/bin/ffmpeg /usr/local/bin/
RUN --mount=type=cache,target=/root/.cache pip install x
RUN <<EOF
echo hi
echo there
EOF
COPY <<CONF /etc/app.conf
key=value
CONF
USER app
EXPOSE 8080/tcp
CMD ["node", "server.js"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if p.Args["BASE"] != "alpine:3.20" || len(p.Stages) != 2 || p.Stages[0].Name != "deps" {
		t.Fatalf("plan = %+v", p)
	}
	if got := Expand(p.Stages[0].From, p.Args); got != "alpine:3.20" {
		t.Fatalf("from = %s", got)
	}
	s := p.Stages[1].Steps
	want := []string{"ENV", "ENV", "WORKDIR", "COPY", "COPY", "RUN", "RUN", "COPY", "USER", "EXPOSE", "CMD"}
	if len(s) != len(want) {
		t.Fatalf("steps = %d: %+v", len(s), s)
	}
	for i, op := range want {
		if s[i].Op != op {
			t.Fatalf("step %d = %s, want %s", i, s[i].Op, op)
		}
	}
	if s[0].Pairs[1] != [2]string{"B", "two words"} || s[1].Pairs[0] != [2]string{"OLD", "value with spaces"} {
		t.Fatalf("env = %v %v", s[0].Pairs, s[1].Pairs)
	}
	if s[3].Flags["chown"] != "app:app" || s[4].Flags["from"] != "deps" || s[5].Flags["mount"] != "type=cache,target=/root/.cache" {
		t.Fatalf("flags = %v %v %v", s[3].Flags, s[4].Flags, s[5].Flags)
	}
	if s[6].Args[0] != "echo hi\necho there\n" {
		t.Fatalf("heredoc run = %q", s[6].Args[0])
	}
	if s[7].Inline["CONF"] != "key=value\n" || s[7].Args[len(s[7].Args)-1] != "/etc/app.conf" {
		t.Fatalf("heredoc copy = %+v", s[7])
	}
	if !s[10].Exec || s[10].Args[1] != "server.js" {
		t.Fatalf("cmd = %+v", s[10])
	}
	if !strings.Contains(p.Stages[0].Steps[0].Args[0], "ffmpeg") || strings.Contains(p.Stages[0].Steps[0].Args[0], "comment") {
		t.Fatalf("continued run = %q", p.Stages[0].Steps[0].Args[0])
	}
}

func TestParseErrors(t *testing.T) {
	for name, src := range map[string]string{
		"no from":     "RUN x",
		"unknown":     "FROM a\nFROBNICATE x",
		"open here":   "FROM a\nRUN <<EOF\nnever closed",
		"copy 1 arg":  "FROM a\nCOPY onlyone",
		"onbuild":     "FROM a\nONBUILD RUN x",
		"shell plain": "FROM a\nSHELL /bin/bash",
		"bad signal":  "FROM a\nSTOPSIGNAL SIGNOPE",
	} {
		if _, err := ParseDockerfile([]byte(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestExpand(t *testing.T) {
	v := map[string]string{"A": "x", "E": ""}
	for in, want := range map[string]string{"$A/b": "x/b", "${A}c": "xc", "${E:-d}": "d", "${A:+y}": "y", "${N:+y}": "", `\$A`: "$A", "$": "$"} {
		if got := Expand(in, v); got != want {
			t.Errorf("%s = %q, want %q", in, got, want)
		}
	}
}

func TestRecipe(t *testing.T) {
	p, _, err := ParseRecipe([]byte(`
from: python:3.12-slim
packages: [ffmpeg, fonts-dejavu-core]
pip: ["kokoro>=0.9", soundfile]
npm: ["@remotion/cli@4.0.0"]
env: {PYTHONUNBUFFERED: "1"}
workdir: /app
copy: [{from: src, to: /app/src}]
files: {/app/config.json: '{"a":1}'}
run: [python3 -c "import kokoro"]
user: app
expose: [8080]
cmd: [python3, main.py]
`))
	if err != nil {
		t.Fatal(err)
	}
	ops := []string{}
	for _, s := range p.Last().Steps {
		ops = append(ops, s.Op)
	}
	if got := strings.Join(ops, " "); got != "ENV WORKDIR RUN RUN RUN COPY COPY RUN USER EXPOSE CMD" {
		t.Fatalf("ops = %s", got)
	}
	if !strings.Contains(p.Last().Steps[2].Args[0], "install -y --no-install-recommends 'ffmpeg' 'fonts-dejavu-core'") {
		t.Fatalf("install = %s", p.Last().Steps[2].Args[0])
	}
	for name, src := range map[string]string{
		"no from":    "packages: [x]",
		"injection":  "from: a\npackages: ['x; rm -rf /']",
		"unknown":    "from: a\nfoo: 1",
		"rel file":   "from: a\nfiles: {rel: x}",
		"bad user":   "from: a\nuser: 'a b'",
		"bad pip":    "from: a\npip: ['$(evil)']",
		"bad signal": "from: a\nstopSignal: 99",
	} {
		if _, _, err := ParseRecipe([]byte(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestStopSignal(t *testing.T) {
	p, _, err := ParseRecipe([]byte("from: a\nstopSignal: quit\n"))
	if err != nil {
		t.Fatal(err)
	}
	steps := p.Last().Steps
	if last := steps[len(steps)-1]; last.Op != "STOPSIGNAL" || last.Args[0] != "SIGQUIT" {
		t.Fatalf("last step = %+v", last)
	}
	// A signal from an ARG is checked when the build expands it.
	if _, err := ParseDockerfile([]byte("FROM a\nARG SIG=QUIT\nSTOPSIGNAL $SIG")); err != nil {
		t.Fatal(err)
	}
}
