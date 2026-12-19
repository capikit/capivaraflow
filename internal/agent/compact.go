package agent

import (
	"encoding/json"

	"capivaraflow/internal/llm"
)

// Small local models (a few billion parameters, 4k–16k tokens of context)
// cannot take the full builder prompt and its 26 tools: together they fill an
// 8k window before the conversation starts, and a CPU reads them for minutes.
// For them the assistant runs compact: a short prompt, the tools needed to
// build and test a workflow, tool results cut short and old turns dropped.

// compactBelow is the context size (tokens) under which the assistant runs compact.
const compactBelow = 24576

// compactTools are the tools a compact run offers.
var compactTools = map[string]bool{
	"search_node_types": true, "get_node_type": true, "get_workflow": true, "apply_patch": true,
	"set_workflow_info": true, "run_workflow": true, "get_execution": true, "ask_user": true,
	"list_credentials": true, "list_tables": true, "list_media": true, "create_table": true, "list_workflows": true,
}

const compactPrompt = `You build automations in capivaraflow. A workflow is a graph of nodes the user watches on a canvas; data flows as a list of JSON items.

Steps:
0. First look at what exists (list_workflows, list_tables with a few words of the request) and change it instead of building another. Fetching an API on a schedule and keeping the result is a workflow (trigger.schedule, http.request, table.upsert), never a job.
1. If something essential is missing (which service, when it runs), ask with ask_user: one short sentence per question, with options. Otherwise decide yourself.
2. Find node types with search_node_types; read get_node_type before using a type.
3. Build with ONE apply_patch call: add the trigger first, then the other nodes, then connect them ({"op":"connect","source":"a","target":"b"} with the ids you gave in add_node).
4. Test with run_workflow, read the result, fix with apply_patch if a node failed.
5. Finish with one or two sentences: what it does and that scheduled or webhook workflows run only after the user publishes and activates them.

Rules:
- Exactly one trigger: trigger.manual, trigger.schedule, trigger.webhook or trigger.called.
- Expressions go inside {{ }}: {{ $json.field }} is the current item, {{ $("Node name").item.json.x }} another node's output.
- Use http.request for web APIs. Public APIs need no connection: use one only when the API asks for a key. Values to keep go to a table (table.insert).
- Never invent ids, URLs or credentials the user must give: ask.
- Give every node a short "name" in the user's language that says what it does ("Fetch the rate"), never the type id.
- Reply in the user's language, briefly. Act through tools; never draw the workflow as text.`

// compactFor reports the context window when the model is small enough for
// a compact run, or 0.
func (r *run) compactFor(provider llm.Provider, model string) int {
	cs, ok := provider.(llm.ContextSizer)
	if !ok || r.sub != nil {
		return 0
	}
	if n := cs.ContextWindow(r.ctx, llm.FirstModel(model)); n > 0 && n < compactBelow {
		return n
	}
	return 0
}

// compactToolList keeps only the compact tools.
func compactToolList(all []llm.Tool) []llm.Tool {
	out := make([]llm.Tool, 0, len(compactTools))
	for _, t := range all {
		if compactTools[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

// fitHistory makes a conversation fit about budget characters: tool results
// are cut (old ones hard), then the oldest turns are dropped, always starting
// again at a plain user message so tool calls keep their results.
func fitHistory(hist []llm.Message, budget int) []llm.Message {
	out := make([]llm.Message, len(hist))
	for i, m := range hist {
		limit := 400
		if i >= len(hist)-2 {
			limit = 2500
		}
		parts := make([]llm.Part, len(m.Parts))
		for j, p := range m.Parts {
			if p.Type == "tool_result" {
				p.Content = truncate(p.Content, limit)
			}
			parts[j] = p
		}
		out[i] = llm.Message{Role: m.Role, Parts: parts}
	}
	for size(out) > budget {
		next := -1
		for i := 1; i < len(out); i++ {
			if plainUser(out[i]) {
				next = i
				break
			}
		}
		if next < 0 {
			break
		}
		out = out[next:]
	}
	return out
}

func plainUser(m llm.Message) bool {
	if m.Role != "user" {
		return false
	}
	for _, p := range m.Parts {
		if p.Type == "tool_result" {
			return false
		}
	}
	return true
}

func size(ms []llm.Message) int {
	b, _ := json.Marshal(ms)
	return len(b)
}
