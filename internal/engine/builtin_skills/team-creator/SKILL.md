---
name: team-creator
description: Create or revise a reusable GCode agent-team template as Markdown. Use when the user wants a saved team roster and collaboration instructions.
---

# Create a GCode agent-team template

Use this skill for the `/team-creator` conversation command. It edits the
team-template Markdown file only; it does not create or start a live team and
must not call `TeamCreate`, `Agent`, `TeamTask`, `SendMessage`, or
`TeamFinish`.

1. Identify the template's purpose, member responsibilities, existing GCode
   subagent profile IDs, and the collaboration instructions. Ask for any
   missing member profile IDs instead of inventing profiles.
2. Use project scope unless the user explicitly asks for a global, shared,
   host-wide, or all-projects template. Project scope is the default even when
   the user says that a template should be reusable later.
3. Use a short lowercase ASCII slug for both `id` and the file name. Read an
   existing file before revising it, preserve unrelated frontmatter and body
   guidance, then write the complete Markdown file with the existing `Write`
   tool.

Project templates belong at:

```
.agents/teams/<id>.md
```

Global templates belong at the host's fixed configuration directory, not in
the project checkout:

```
${GCODE_CONFIG_DIR}/teams/<id>.md
```

The host supplies `GCODE_CONFIG_DIR`; do not replace it with a guessed home
directory or a path from another machine. The `Write` tool is allowed to write
both the session workspace and this explicitly configured global resource
directory. Never write a global template to an arbitrary path requested by a
prompt.

Use this Markdown shape. The member key is `profile`, and its value must be an
existing subagent profile ID. An optional member `model` is a virtual route's
canonical name or `inherit`, never a provider/model ID or a local alias. An
optional `effort` can be specified without `model`:

```markdown
---
id: review-team
name: Review team
description: Parallel implementation and test review
members:
  - name: implementation-review
    role: Inspect the implementation and boundary conditions
    profile: Explore
  - name: test-review
    role: Inspect regression coverage
    profile: Explore
---

Inspect separate evidence first, then report file locations and actionable findings to the lead.
```

After the write, report the exact absolute path, scope, template ID, and
members. If the user asks only to create a live team, explain that this skill
stores the reusable Markdown template and wait for a separate explicit team
request; do not create the live team as a side effect.
