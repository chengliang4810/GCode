---
name: plugin-creator
description: Create, update, or test a GCode plugin, its component definitions, or its local development marketplace.
---

# Create a GCode plugin

Identify the capability the plugin should provide and one example that can verify it. Inspect existing plugin files and marketplace entries before editing them.

Create a plugin directory such as `plugins/example`. Put this manifest in `plugins/example/.claude-plugin/plugin.json`:

```json
{
  "name": "example",
  "version": "0.1.0",
  "description": "Describe the capability the plugin provides."
}
```

Add only the components the capability needs. Put skills in `skills/<name>/SKILL.md` with YAML `name` and `description`, commands in `commands/`, and agent definitions in `agents/`, all relative to the plugin root. If the user needs hooks or MCP, use `hooks/hooks.json` or `.mcp.json` and verify the component against the current GCode format. State any host runtime or credential dependencies. Keep secrets out of files intended for distribution.

For local installation, put `.claude-plugin/marketplace.json` at the marketplace root, alongside the `plugins/` directory. Merge an entry into an existing marketplace when appropriate, preserving unrelated entries.

```json
{
  "name": "example-dev",
  "owner": {"name": "Example"},
  "plugins": [
    {"name": "example", "source": "./plugins/example"}
  ]
}
```

Check JSON parsing, matching plugin names, source paths, skill frontmatter, and any scripts. In GCode's Plugin Marketplace, add the marketplace root on the host, open the entry, and install it. After source changes, refresh the marketplace and update the installed plugin. For a skill named `review`, try `/example:review <request>`. Distinguish file checks, successful installation, and successful execution in your report. Provide the absolute marketplace path and invocation command so the user can reproduce the result.
