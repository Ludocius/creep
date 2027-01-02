package gateway

import (
	"fmt"
	"os"
	"path/filepath"
)

// NoToolsAgent names the Antigravity CLI custom agent every run root holds,
// which the antigravity preset selects with --agent (ADR 0015 #337).
const NoToolsAgent = "creep-no-tools"

// noToolsAgentFile defines NoToolsAgent: no listed tool and, with
// excludeDefaultComponents, none of the CLI's default ones. agy has no flag
// for this, only an agent file, which it looks for in .agents/agents/ of the
// working directory and of each parent up to the one that holds .git.
const noToolsAgentFile = `---
name: ` + NoToolsAgent + `
description: Answers from the prompt alone, with no tools.
tools: []
excludeDefaultComponents: true
mainAgent: true
subagent: false
---

# System Prompt
Answer the user's message from its text alone.
`

// noToolsAgentPath is the agent's path in the run root. The root, not the
// working directory: that one stays empty, so anything in it after a call
// still means the CLI used a tool.
var noToolsAgentPath = filepath.Join(".agents", "agents", NoToolsAgent+".md")

// writeNoToolsAgent writes the agent in root. No other CLI reads it, and
// the root is private to the user (checkRunPath), so nobody can swap it.
func writeNoToolsAgent(root string) error {
	path := filepath.Join(root, noToolsAgentPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("model command: run dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(noToolsAgentFile), 0o600); err != nil {
		return fmt.Errorf("model command: run dir: %w", err)
	}
	return nil
}
