---
name: agent-creator
description: Create or revise a file-based GCode subagent for one project or across projects. Use when the user wants a reusable agent type with its own instructions or tool scope.
---

# Create a GCode subagent

Identify the agent's responsibility, the tools it needs, and a representative task. Inspect the existing definition before editing it.

- For a project agent, write `.agents/agents/<name>.md` relative to the project root. Default to project scope when the user leaves scope unspecified.
- For a global agent, write `agents/<name>.md` under the executing GCode host's fixed configuration directory (default `~/.gcode/agents/<name>.md`). Resolve a custom configuration directory from the host's configuration or launch settings. The remote server can set it with `--data-dir`. Keep the global file on the host that runs the agent.

Use matching file and agent names. Use a short, descriptive name such as `reviewer`, and describe when the main agent should delegate to it. Put the subagent's task instructions in the Markdown body. Use an explicit `tools` list when the role needs a restricted set, and check actual GCode tool names. The optional `disallowedTools` field excludes specific tools.

```markdown
---
name: reviewer
description: Review code changes for regressions and missing tests.
tools: [Read, ListDirectory, Glob, Grep]
---

Inspect the changed files and related tests. Report findings by severity, with file locations and the evidence for each finding.
```

Check for a same-name definition before writing. Project definitions in `.agents/agents` take precedence over project `.claude/agents` and global files. Saved subagent settings can override file definitions with the same ID. Use GCode's Subagents settings when the user wants a specific model or thinking effort.

On the next run, ask the main agent to delegate a representative task to the exact name, or pass it as `subagent_type` to the `Agent` tool. Verify the selected type and result. Report the file path, scope, and which checks ran.
