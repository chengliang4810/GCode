---
name: skill-creator
description: Create, revise, or test a reusable GCode skill. Use when the user wants a workflow packaged as SKILL.md or wants to improve when an existing skill is selected.
---

# Create a GCode skill

1. Identify the workflow, what should trigger it, and what successful use should produce. Read the current skill and its resources when editing.
2. For a project skill, use `.agents/skills/<name>/SKILL.md` in the workspace. For a skill shared across projects, prepare the same folder and have the user import it through GCode's Skills settings. For an existing plugin skill, edit its source directory.
3. Use a short, descriptive kebab-case name that matches the folder. Put the name and a trigger-oriented description in YAML frontmatter. Put the decisions, steps, and checks that the model needs in the body. Place long reference material and deterministic helpers in the same skill folder and link to them by relative path.
4. Verify the frontmatter, links, and any scripts. Try a representative prompt and a nearby prompt that should use a different workflow. Check the actual result against the requested outcome.

Minimal entrypoint:

```markdown
---
name: review-release-notes
description: Review draft release notes for accurate user-facing changes before publication.
---

Compare the draft with the changes since the previous release. Report unsupported claims and missing user-visible changes, then propose targeted edits.
```

Test a project skill with `/review-release-notes <request>` in that workspace. For a plugin skill, use `/<plugin-name>:review-release-notes <request>`. Report the files created and which checks ran.
