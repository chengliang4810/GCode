---
name: team-creator
description: Create or revise a reusable GCode team in a JSON file.
---

# Create a GCode agent-team template

Use this skill to save a team roster and collaboration instructions. Identify the team's purpose, each member's name, role and prompt, and the requested scope.

Save project teams to `.agents/teams/<id>.json` in the current workspace. Save explicitly global teams to `${GCODE_CONFIG_DIR}/teams/<id>.json`. Use the configured directory supplied by the host. Use a lowercase ASCII slug for the ID and the matching file name. Read an existing file before changing it and preserve unrelated fields.

```json
{
  "id": "review-team",
  "name": "Review team",
  "description": "Review implementation and test coverage",
  "instructions": "Report evidence to the lead before consolidating findings.",
  "members": [
    {
      "name": "Implementation reviewer",
      "role": "Review implementation and boundary conditions",
      "avatar": "🔎",
      "prompt": "Report actionable findings with file and line references.",
      "model": "inherit",
      "effort": "low"
    }
  ]
}
```

Member duties and instructions belong in the team file. Use a configured `provider/model` ID or `inherit` for optional model selection. Write the complete JSON file with the existing Write tool and report its absolute path, scope, ID, and members. Creating a saved team never starts a live team.
