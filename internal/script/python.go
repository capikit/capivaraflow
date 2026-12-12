package script

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Python runs Code-node programs with a local CPython interpreter. Unlike the
// JavaScript sandbox, Python has the server's filesystem and network, so the
// administrator must enable it (allow_python). Each run is a fresh process with
// a clean environment (no llmflow secrets), an empty working directory and a
// timeout.
type Python struct {
	Bin     string        // interpreter, e.g. "python3"
	Timeout time.Duration // per run
	Env     []string      // extra NAME=value pairs (allow-listed variables)
}

// pythonRunner wraps the user's code in a function (so top-level `return`
// works), exposes the inputs as globals, captures print() output and replies
// with one JSON document on stdout.
const pythonRunner = `
import ast, contextlib, io, json, sys, traceback

def _reply(obj):
    sys.__stdout__.write(json.dumps(obj, default=str))
    sys.__stdout__.flush()

def _main():
    if len(sys.argv) > 2:  # container mode: input and code come as files
        with open(sys.argv[1], encoding="utf-8") as f:
            req = json.load(f)
        with open(sys.argv[2], encoding="utf-8") as f:
            req["code"] = f.read()
    else:
        req = json.loads(sys.stdin.buffer.read().decode("utf-8"))
    src = req["code"]
    try:
        tree = ast.parse(src, filename="<code>")
    except SyntaxError as e:
        _reply({"error": "SyntaxError: %s" % e.msg, "line": e.lineno})
        return
    wrapper = ast.parse("def __llmflow_main():\n    pass\n")
    wrapper.body[0].body = tree.body or [ast.Pass()]
    ast.fix_missing_locations(wrapper)
    g = {
        "__name__": "__llmflow__",
        "items": [{"json": i} for i in req.get("items") or []],
        "item": {"json": req["item"]} if req.get("item") is not None else None,
        "item_index": req.get("itemIndex", 0),
        "nodes": {k: [{"json": i} for i in v] for k, v in (req.get("nodes") or {}).items()},
        "vars": req.get("vars") or {},
        "env": req.get("env") or {},
        "execution": req.get("execution") or {},
        "workflow": req.get("workflow") or {},
    }
    logs = io.StringIO()
    try:
        exec(compile(wrapper, "<code>", "exec"), g)
        with contextlib.redirect_stdout(logs):
            result = g["__llmflow_main"]()
            if hasattr(result, "__next__"):
                result = list(result)
    except BaseException as e:
        line = None
        for fr in traceback.extract_tb(e.__traceback__):
            if fr.filename == "<code>":
                line = fr.lineno
        _reply({"error": "%s: %s" % (type(e).__name__, e), "line": line, "logs": logs.getvalue()})
        return
    _reply({"result": result, "logs": logs.getvalue()})

_main()
`

// PythonRequest is the input of one run.
type PythonRequest struct {
	Code      string                      `json:"code"`
	Items     []map[string]any            `json:"items"`
	Item      map[string]any              `json:"item"`
	ItemIndex int                         `json:"itemIndex"`
	Nodes     map[string][]map[string]any `json:"nodes"`
	Vars      map[string]any              `json:"vars"`
	Env       map[string]any              `json:"env"`
	Execution map[string]any              `json:"execution"`
	Workflow  map[string]any              `json:"workflow"`
}

// Run executes the program and returns its return value. Lines printed by the
// program are passed to log.
func (p *Python) Run(ctx context.Context, req PythonRequest, log func(string)) (any, error) {
	bin := p.Bin
	if bin == "" {
		bin = "python3"
	}
	if _, err := exec.LookPath(bin); err != nil {
		return nil, fmt.Errorf("python interpreter %q not found on the server", bin)
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dir, err := os.MkdirTemp("", "llmflow-py-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	in, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	// -I: isolated mode (ignores PYTHON* variables and the user site directory).
	cmd := exec.CommandContext(ctx, bin, "-I", "-c", pythonRunner)
	cmd.Dir = dir
	cmd.Env = append(SafeEnv("HOME="+dir), p.Env...)
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &capped{b: &stdout, max: 32 << 20}
	cmd.Stderr = &capped{b: &stderr, max: 64 << 10}
	runErr := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("python code timed out after %s", timeout)
	}

	var out struct {
		Result any    `json:"result"`
		Error  string `json:"error"`
		Line   *int   `json:"line"`
		Logs   string `json:"logs"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("python: %s", truncateStr(msg, 600))
	}
	if log != nil && out.Logs != "" {
		for _, l := range strings.Split(strings.TrimRight(out.Logs, "\n"), "\n") {
			log(l)
		}
	}
	if out.Error != "" {
		if out.Line != nil {
			return nil, fmt.Errorf("line %d: %s", *out.Line, out.Error)
		}
		return nil, errors.New(out.Error)
	}
	return out.Result, nil
}

// SafeEnv returns a minimal environment for child processes: enough to find
// programs and handle text, and nothing that could carry llmflow's secrets
// (master key, provider keys, tokens). extra entries are appended.
func SafeEnv(extra ...string) []string {
	keep := map[string]bool{"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "LANG": true, "TZ": true, "TMPDIR": true, "SHELL": true}
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if keep[name] || strings.HasPrefix(name, "LC_") {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

type capped struct {
	b   *bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		if len(p) > room {
			c.b.Write(p[:room])
		} else {
			c.b.Write(p)
		}
	}
	return len(p), nil
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
