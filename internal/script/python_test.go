package script

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func needPython(t *testing.T) *Python {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	return &Python{Bin: "python3", Timeout: 10 * time.Second}
}

func TestPythonAllItems(t *testing.T) {
	p := needPython(t)
	var logs []string
	v, err := p.Run(context.Background(), PythonRequest{
		Code:  "print('hello')\nout = []\nfor it in items:\n    out.append({'json': {'n': it['json']['n'] * 2, 's': '''a\n  b'''}})\nreturn out",
		Items: []map[string]any{{"n": 1.0}, {"n": 2.0}},
	}, func(s string) { logs = append(logs, s) })
	if err != nil {
		t.Fatal(err)
	}
	list := v.([]any)
	if len(list) != 2 || list[1].(map[string]any)["json"].(map[string]any)["n"].(float64) != 4 {
		t.Fatalf("result: %#v", v)
	}
	if list[0].(map[string]any)["json"].(map[string]any)["s"] != "a\n  b" {
		t.Fatal("multi-line string was altered by the wrapper")
	}
	if len(logs) != 1 || logs[0] != "hello" {
		t.Fatalf("logs: %v", logs)
	}
}

func TestPythonErrorsAndSecrets(t *testing.T) {
	p := needPython(t)
	_, err := p.Run(context.Background(), PythonRequest{Code: "x = 1\nraise ValueError('bad input')"}, nil)
	if err == nil || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), "bad input") {
		t.Fatalf("error: %v", err)
	}
	_, err = p.Run(context.Background(), PythonRequest{Code: "return ("}, nil)
	if err == nil || !strings.Contains(err.Error(), "SyntaxError") {
		t.Fatalf("syntax error: %v", err)
	}

	os.Setenv("LLMFLOW_TEST_SECRET", "s3cret")
	defer os.Unsetenv("LLMFLOW_TEST_SECRET")
	v, err := p.Run(context.Background(), PythonRequest{Code: "import os\nreturn os.environ.get('LLMFLOW_TEST_SECRET', 'absent')"}, nil)
	if err != nil || v != "absent" {
		t.Fatalf("environment leaked: %v %v", v, err)
	}

	p.Timeout = time.Second
	if _, err := p.Run(context.Background(), PythonRequest{Code: "while True: pass"}, nil); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout: %v", err)
	}
}
