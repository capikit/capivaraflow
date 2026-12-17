#!/bin/sh
# A stand-in for the Antigravity CLI (agy) in tests. It records what it was
# given under $HOME and prints canned stream-json chosen by the prompt on stdin.
if [ "$1" = "--gemini_dir" ] && [ "$3" = "models" ]; then
	printf 'gemini-test-low\tGemini Test (Low)\ngemini-test-high\tGemini Test (High)\n'
	exit 0
fi
printf '%s\n' "$@" > "$HOME/args"
env > "$HOME/env"
pwd > "$HOME/pwd"
cat > "$HOME/stdin"
cp -r .agents "$HOME/agents" 2>/dev/null
prev=""
cid="new-conv-0001"
for a in "$@"; do
	if [ "$prev" = "--settings" ]; then cp "$a" "$HOME/settings.json"; fi
	case "$a" in --conversation=*) cid="${a#--conversation=}" ;; esac
	prev="$a"
done
init='{"event":"init","conversation_id":"'"$cid"'","init":{"cwd":"x","agent":"capivaraflow","tools":["run_command","view_file","call_mcp_tool"],"permission_mode":"strict"}}'
step() { echo '{"event":"step_update","step_update":{"conversation_id":"'"$cid"'","step_index":'"$1"',"state":"'"$2"'","step_type":"'"$3"'"'"$4"'}}'; }
case "$(cat "$HOME/stdin")" in
*resume-gone*)
	echo "error: conversation \"$cid\" not found" >&2
	echo '{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":"conversation \"'"$cid"'\" not found","finished_reason":"error"}}'
	exit 1 ;;
*not-logged-in*)
	echo 'Error: authentication required: run agy login' >&2
	echo '{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":"authentication required","finished_reason":"error"}}'
	exit 1 ;;
*quota*)
	echo "$init"
	step 0 DONE user_input
	echo 'AGY_ERROR: {"short_error":"Model quota exhausted","status":"RESOURCE_EXHAUSTED","error_code":8}' >&2
	echo '{"event":"result","result":{"conversation_id":"'"$cid"'","status":"ERROR","response":"","error":"Model quota exhausted","finished_reason":"error"}}'
	exit 3 ;;
*slow*)
	echo "$init"
	sleep 5 ;;
*builtin*)
	echo "$init"
	step 1 ACTIVE tool ',"tool_name":"list_resources"'
	step 1 DONE tool ',"tool_name":"list_resources"'
	step 2 ACTIVE tool ',"tool_name":"run_command"'
	step 2 DONE tool ',"tool_name":"run_command"'
	sleep 5 ;;
*denied*)
	echo "$init"
	step 1 ACTIVE tool ',"tool_name":"run_command"'
	step 1 ERROR tool ',"tool_name":"run_command"'
	step 2 ACTIVE agent_response ',"text_delta":"I cannot "'
	step 2 DONE agent_response ',"text_delta":"I cannot run commands."'
	echo '{"event":"result","result":{"conversation_id":"'"$cid"'","status":"SUCCESS","response":"I cannot run commands."}}' ;;
*tool*)
	echo "$init"
	step 0 DONE user_input
	step 1 ACTIVE tool ',"tool_name":"mcp_capivaraflow_get_workflow"'
	step 1 DONE tool ',"tool_name":"mcp_capivaraflow_get_workflow"'
	step 2 DONE agent_response ',"text_delta":"The workflow is empty."'
	echo '{"event":"result","result":{"conversation_id":"'"$cid"'","status":"SUCCESS","response":"The workflow is empty.","usage":{"input_tokens":5,"output_tokens":4,"thinking_tokens":1,"cache_read_tokens":10}}}' ;;
*)
	echo "$init"
	step 0 DONE user_input
	step 1 ACTIVE agent_response ',"text_delta":"o"'
	step 1 DONE agent_response ',"text_delta":"k"'
	echo '{"event":"result","result":{"conversation_id":"'"$cid"'","status":"SUCCESS","response":"ok","usage":{"input_tokens":2,"output_tokens":4,"thinking_tokens":0,"cache_read_tokens":600}}}' ;;
esac
