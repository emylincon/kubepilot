# Cursor Configuration

The shared Cursor configuration for this repository is tracked in `.cursor/` so every clone gets the
same agents, skills and hooks. `AGENTS.md` remains the canonical ruleset; the files in `.cursor/`
are workflow helpers that reference it, so keep them in sync when the rules change.

## What is tracked

- `.cursor/agents/`: subagent definitions (`branch-commit-pr`, `code-reviewer`, `docs-architect`,
  `tdd-test-writer`)
- `.cursor/skills/`: the `project-manager` and `tackle-ticket` skills
- `.cursor/hooks.json` and `.cursor/hooks/enforce-gh-token.py`: the `gh` token hook described below
- `.cursor/hooks/test_enforce_gh_token.py`: tests for that hook

The root `.gitignore` re-includes only the shared entries above (`agents/`, `hooks/`, `skills/`,
`hooks.json`) against global excludes that ignore `.cursor/` wholesale (for example a global
`~/.gitignore`), so this repository tracks its shared configuration without changing the behaviour
of any other repository on the same machine. A new top-level entry under `.cursor/` stays ignored
until it is explicitly re-included in `.gitignore`.

## What must never be committed

- `*.local.*` files and anything under a `local/` directory: these are ignored in `.cursor/` by
  default and are for machine-local notes.
- `.cursor/mcp.json`: MCP server configs often embed tokens and absolute paths. It is ignored by
  default; only track a redacted copy, after review, if a shared MCP setup is ever needed.
- Real tokens, credentials, kubeconfigs and `.env` files, as with the rest of this repository (see
  `AGENTS.md` section 10).

Stage Cursor files by explicit path and read the staged diff before committing, exactly as for any
other change.

## GitHub CLI authentication

Prefer authenticating `gh` using the `GIT_PERSONAL_TOKEN` environment variable when it is set
(especially on machines where the default `gh` account belongs to a different GitHub organization):

```bash
GH_TOKEN="$GIT_PERSONAL_TOKEN" gh pr list
# fallback if GIT_PERSONAL_TOKEN is not set:
gh auth login
```

Never print, log or commit the token value. Exporting `GH_TOKEN` in your shell profile or sourcing
another token variable also works if `GIT_PERSONAL_TOKEN` is not used on your machine.

The hook in `.cursor/hooks/enforce-gh-token.py` allows both forms above. It is a best-effort
guardrail, not a security boundary: it blocks command strings that assign a token variable
(`GH_TOKEN`, `GITHUB_TOKEN`, `GH_ENTERPRISE_TOKEN`, `GITHUB_ENTERPRISE_TOKEN`) an empty value
(usually an unset source variable, after which `gh` may silently use a different account), a long
literal token (which would leak it into shell history and transcripts), or that contain a GitHub
token shape anywhere. It needs `python3` (3.9+) on `PATH`; `hooks.json` sets `failClosed` to
`false`, so if the hook cannot run the command proceeds and `gh` itself reports any authentication
problem. The hook tests run in CI through the `cursor-hooks-tests` pre-commit hook. Because the hook
parses the command string without a full shell grammar, quoted text that merely looks like an unsafe
assignment may be blocked; rephrase it rather than disabling the hook.

Test the hook after changing it:

```bash
python3 -m unittest discover -s .cursor/hooks -p "test_*.py"
```
