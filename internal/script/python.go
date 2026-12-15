package script

// pythonRunner is the harness of the Python runtime: it wraps the user's code
// in a function (so top-level `return` works), exposes the inputs as globals,
// captures print() output and replies with one JSON document on stdout. It
// runs in the Python container (see runtimes.go); Python never runs on the
// host.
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
    wrapper = ast.parse("def __capivaraflow_main():\n    pass\n")
    wrapper.body[0].body = tree.body or [ast.Pass()]
    ast.fix_missing_locations(wrapper)
    g = {
        "__name__": "__capivaraflow__",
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
            result = g["__capivaraflow_main"]()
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

// PythonRequest is the input of one Code run, in any container language.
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

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
