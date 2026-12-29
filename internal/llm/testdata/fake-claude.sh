#!/bin/sh
# A stand-in for the Claude Code CLI in tests. It records what it was given
# under $HOME and prints canned stream-json chosen by the prompt on stdin.
printf '%s\n' "$@" > "$HOME/args"
env > "$HOME/env"
cat > "$HOME/stdin"
prev=""
for a in "$@"; do
	if [ "$prev" = "--mcp-config" ]; then cp "$a" "$HOME/mcp.json"; echo "$a" > "$HOME/mcp-path"; fi
	if [ "$prev" = "--system-prompt-file" ]; then cp "$a" "$HOME/system.md"; fi
	if [ "$prev" = "--session-id" ] || [ "$prev" = "--resume" ]; then sid="$a"; fi
	prev="$a"
done
case "$(cat "$HOME/stdin")" in
*resume-gone*)
	echo "No conversation found with session ID: $sid"
	exit 1 ;;
*not-logged-in*)
	echo '{"type":"system","subtype":"init","session_id":"'"$sid"'","tools":[]}'
	echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Not logged in · Please run /login"}]},"error":"authentication_failed","session_id":"'"$sid"'"}'
	echo '{"type":"result","subtype":"success","is_error":true,"api_error":"no_credential","result":"Not logged in · Please run /login","session_id":"'"$sid"'"}'
	exit 1 ;;
*usage-limit*)
	echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected"}}'
	echo '{"type":"assistant","message":{"content":[{"type":"text","text":"You have hit your limit"}]},"error":"rate_limit"}'
	echo '{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"result":"You have hit your limit"}'
	exit 1 ;;
*slow*)
	sleep 5 ;;
*tool*)
	echo '{"type":"system","subtype":"init","session_id":"'"$sid"'","tools":["mcp__capivaraflow__get_workflow"]}'
	echo '{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"look first"},{"type":"tool_use","id":"t1","name":"mcp__capivaraflow__get_workflow","input":{}}]},"parent_tool_use_id":null}'
	echo '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"{}"}]}}'
	echo '{"type":"assistant","message":{"content":[{"type":"text","text":"The workflow is empty."}]},"parent_tool_use_id":null}'
	echo '{"type":"result","subtype":"success","is_error":false,"result":"The workflow is empty.","usage":{"input_tokens":5,"cache_read_input_tokens":10,"output_tokens":4}}' ;;
*)
	echo '{"type":"system","subtype":"init","session_id":"'"$sid"'","tools":[]}'
	echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"o"}},"parent_tool_use_id":null}'
	echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"k"}},"parent_tool_use_id":null}'
	echo '{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]},"parent_tool_use_id":null}'
	echo '{"type":"result","subtype":"success","is_error":false,"result":"ok","usage":{"input_tokens":2,"cache_creation_input_tokens":600,"output_tokens":4}}' ;;
esac
