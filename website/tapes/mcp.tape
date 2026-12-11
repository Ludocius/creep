# creep mcp: a coding agent's view of the read-only MCP tools.
# make gifs renders it to static/gifs/mcp.gif.
Output static/gifs/mcp.gif
Source tapes/common.tape

# Consent and calibrate once, off camera: creep mcp never prompts.
Hide
Type "source tapes/setup.sh && creep doctor >/dev/null 2>&1; creep scan >/dev/null 2>&1; clear"
Enter
Sleep 1s
Type "y"
Enter
Wait
Show

Type "# creep mcp serves read-only tools over stdin and stdout. Your agent starts it:"
Enter
Sleep 1s
Type "cat ~/mcp.json"
Enter
Wait
Sleep 4s

Type "# The agent speaks JSON-RPC. Here: initialize, scan the changed app.py, why sink-2."
Enter
Sleep 1s
Type "cut -c 1-118 ~/mcp-requests.jsonl"
Enter
Wait
Sleep 6s
Type "clear"
Enter

Type "# Play the agent: send the requests a few seconds apart and read the replies."
Enter
Sleep 1s
Type `{ sed -n 1,2p ~/mcp-requests.jsonl; sleep 1; sed -n 3p ~/mcp-requests.jsonl; sleep 4; sed -n 4p ~/mcp-requests.jsonl; sleep 1; } | creep mcp > replies.jsonl`
Enter
Wait
Type "cut -c 1-118 replies.jsonl"
Enter
Wait
Sleep 6s
Type "clear"
Enter

Type "# The scan reply, field by field: exit code, outcome and each finding."
Enter
Sleep 1s
Type `sed -n 2p replies.jsonl | grep -o '"structuredContent".*' | grep -oE '"(exit_code|outcome)":[^,]*|\{"class[^}]*\}'`
Enter
Wait
Sleep 9s
