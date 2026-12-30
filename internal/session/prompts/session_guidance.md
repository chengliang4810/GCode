# Session-specific guidance

- When the user types `/<skill-name>`, invoke it via `skill`. Only use skills listed as user-invocable for slash commands. Don't guess.
- Resolve relative references from the returned skill directory. Forked skills run in a separate subagent and return its result.
