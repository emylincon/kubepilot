#!/usr/bin/env python3
"""Block `gh` commands that would leak or silently lose their token.

Shared rule for every clone of this repo. A `gh` command is allowed when it
relies on `gh auth login` (keyring) or sources a token environment variable
(`GH_TOKEN`, `GITHUB_TOKEN` or `GH_ENTERPRISE_TOKEN`) from an environment
variable of the caller's choosing, for example:

    gh pr list
    GH_TOKEN="$GIT_PERSONAL_TOKEN" gh pr list

It is denied when the command string itself looks unsafe:

- A token variable is assigned an empty value, which usually means the
  variable it was sourced from was unset, so `gh` may silently fall back
  to stored credentials for a different account than intended.
- A token variable is assigned a long literal value, which would embed a
  real token in the command string (shell history, transcripts, logs).
  Source it from an environment variable instead.
- The command contains a GitHub token shape (`ghp_...`, `github_pat_...`,
  and similar) anywhere at all, for example in an `export`, a header, or
  piped to `gh auth login --with-token`.

This is a best-effort guardrail, not a security boundary: the hook only
inspects the command string. It never reads, prints or logs token values,
and never runs `gh` itself, so it cannot verify that a referenced variable
is set or that keyring auth exists; `gh` failing with an authentication
error remains the signal for those cases. Heredoc bodies are ignored for
assignment parsing (their contents are data, not commands), although the
token-shape scan above still applies to them. `hooks.json` sets
`failClosed` to false, so if this script cannot run (for example, no
`python3` on `PATH`) the command is allowed and `gh` itself reports any
authentication problem.
"""

from __future__ import annotations

import json
import re
import sys

# Prefix commands that pass through to the real command that follows them,
# plus shell keywords that may precede an assignment or command.
TRANSPARENT_PREFIXES = {
    "env",
    "sudo",
    "time",
    "command",
    "nice",
    "nohup",
    "exec",
    "xargs",
    "if",
    "then",
    "!",
    "{",
    "(",
}

# Every environment variable `gh` honours as a token source.
TOKEN_VARIABLES = (
    "GH_TOKEN",
    "GITHUB_TOKEN",
    "GH_ENTERPRISE_TOKEN",
    "GITHUB_ENTERPRISE_TOKEN",
)

SEGMENT_SPLIT = re.compile(r"&&|\|\||;|\||\n|(?<!&)&(?!&)")
NESTED_GH = re.compile(r"(?:\$\(|`)\s*([A-Za-z_][A-Za-z0-9_]*=\S+\s+)*gh\b")
TOKEN_ASSIGNMENT = re.compile(r"((?:%s))=(\S*)" % "|".join(TOKEN_VARIABLES))
# The lookarounds keep here-strings (`<<<`) from looking like heredocs.
HEREDOC_START = re.compile(r"(?<!<)<<(?!<)-?\s*[\"']?([A-Za-z_][A-Za-z0-9_]*)[\"']?")
# Token shapes are denied wherever they appear, even without any `gh`
# parsing, so unusual shell forms cannot smuggle a literal past the hook.
GITHUB_TOKEN_SHAPE = re.compile(
    r"\bgh[pousr]_[A-Za-z0-9]{20,}\b|\bgithub_pat_[A-Za-z0-9_]{20,}\b"
)

# Real GitHub tokens are far longer than placeholders such as "test" used in
# unit tests. Only literals at least this long are treated as leaked secrets.
MIN_LITERAL_TOKEN_LENGTH = 20


def strip_heredocs(command: str) -> str:
    """Remove heredoc bodies, whose contents are data rather than commands.

    A body is only dropped once its closing delimiter is seen; if it never
    is (for example, a `<<` bit shift mistaken for an operator), the lines
    are kept so later commands are still parsed.
    """
    kept: list[str] = []
    pending: tuple[str, list[str]] | None = None
    for line in command.splitlines():
        if pending is not None:
            delimiter, buffered = pending
            if line.strip() == delimiter:
                pending = None
            else:
                buffered.append(line)
            continue
        kept.append(line)
        heredoc = HEREDOC_START.search(line)
        if heredoc:
            pending = (heredoc.group(1), [])
    if pending is not None:
        kept.extend(pending[1])
    return "\n".join(kept)


def literal_value(raw_value: str) -> str | None:
    """Return the literal value of a token assignment, or None.

    None means the value is not a plain literal (an empty value returns
    ""), for example a variable reference (`"$MY_TOKEN"`, including one
    embedded in a longer string) or a command substitution, so its
    contents are not known from the command string.
    """
    value = raw_value.rstrip(");")
    if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
        value = value[1:-1]
    if value == "":
        return ""
    if "$" in value or "`" in value:
        return None
    return value


def is_unsafe_assignment(raw_value: str) -> bool:
    """Return True if a token assignment value is empty or a long literal."""
    value = literal_value(raw_value)
    if value is None:
        return False
    return value == "" or len(value) >= MIN_LITERAL_TOKEN_LENGTH


def clean_token(token: str) -> str:
    """Strip subshell/backtick prefixes and trailing closers from a token."""
    token = re.sub(r"^(\$\(|\(|`)+", "", token)
    return token.rstrip(");")


def segment_has_unsafe_gh(segment: str, exported_unsafe: set[str]) -> bool:
    """Return True if this shell segment runs `gh` with an unsafe token.

    `exported_unsafe` holds the names of token variables whose exported
    value is unsafe; each variable is tracked separately because `gh`
    honours several of them and unsetting one must not clear another.
    """
    tokens = segment.split()
    if not tokens:
        return False

    # `export ...` is handled by the caller, which tracks it across later
    # segments in the same command string. An export on its own does not
    # invoke `gh`.
    if tokens[0] == "export":
        return False

    unsafe = set(exported_unsafe)
    for token in tokens:
        cleaned = clean_token(token)
        if cleaned == "gh" or cleaned.endswith("/gh"):
            return bool(unsafe)
        if token in TRANSPARENT_PREFIXES or token.startswith("-"):
            # Prefix commands, shell keywords, and their flags (such as
            # `env -i` or `sudo -E`) pass through to what follows them.
            continue
        assignment = TOKEN_ASSIGNMENT.match(token)
        if assignment:
            # The latest assignment wins, so a safe source repairs an
            # earlier unsafe export and vice versa.
            if is_unsafe_assignment(assignment.group(2)):
                unsafe.add(assignment.group(1))
            else:
                unsafe.discard(assignment.group(1))
            continue
        if re.match(r"[A-Za-z_][A-Za-z0-9_]*=", token):
            continue
        # First non-assignment token is the command itself and it is not
        # `gh` (e.g. `rg gh ...`); only a nested $(gh ...) counts here.
        break

    for match in NESTED_GH.finditer(segment):
        # The assignment may sit before, or inside, the $(...) group.
        nested_unsafe = set(unsafe)
        for assignment in TOKEN_ASSIGNMENT.finditer(match.group(0)):
            if is_unsafe_assignment(assignment.group(2)):
                nested_unsafe.add(assignment.group(1))
            else:
                nested_unsafe.discard(assignment.group(1))
        if nested_unsafe:
            return True
    return False


def export_state(segment: str, current: set[str]) -> set[str]:
    """Return the exported-token state after one shell segment.

    `export VAR=value` updates the state for later segments (the last
    assignment of each variable wins, including in combined forms such as
    `export FOO=1 GH_TOKEN=...`); `unset VAR` clears only that variable.
    """
    tokens = segment.split()
    if not tokens:
        return current
    if tokens[0] == "unset":
        return {name for name in current if name not in tokens[1:]}
    if tokens[0] != "export":
        return current
    unsafe = set(current)
    for token in tokens[1:]:
        assignment = TOKEN_ASSIGNMENT.match(token)
        if assignment:
            if is_unsafe_assignment(assignment.group(2)):
                unsafe.add(assignment.group(1))
            else:
                unsafe.discard(assignment.group(1))
    return unsafe


def main() -> None:
    """Read the hook event on stdin and allow or deny the shell command."""
    event = json.loads(sys.stdin.read() or "{}")
    command = event.get("command") or ""

    # A token shape anywhere in the raw command (including heredoc data
    # destined for a commit message or comment) is a leak in waiting.
    denied = bool(GITHUB_TOKEN_SHAPE.search(command))

    # An export covers only commands after it, so track it per segment.
    exported_unsafe: set[str] = set()
    if not denied:
        for segment in SEGMENT_SPLIT.split(strip_heredocs(command)):
            if segment_has_unsafe_gh(segment, exported_unsafe):
                denied = True
                break
            exported_unsafe = export_state(segment, exported_unsafe)

    if denied:
        print(
            json.dumps(
                {
                    "permission": "deny",
                    "user_message": (
                        "Blocked: this command assigns a token variable an "
                        "empty value or a literal token, or contains a token "
                        "shape. Authenticate with `gh auth login`, or source "
                        "the token from an environment variable, e.g. "
                        'GH_TOKEN="$GIT_PERSONAL_TOKEN" gh ...'
                    ),
                    "agent_message": (
                        "This command assigns GH_TOKEN, GITHUB_TOKEN, "
                        "GH_ENTERPRISE_TOKEN or GITHUB_ENTERPRISE_TOKEN an "
                        "empty value or a long literal "
                        "token, or contains a GitHub token shape. Re-run it as "
                        "bare `gh` (using `gh auth login` keyring auth), or "
                        'prefix it with GH_TOKEN="$<token-variable>" gh ... '
                        "(or export it earlier in the same command string). "
                        "Do not print or embed the token value itself."
                    ),
                }
            )
        )
    else:
        print(json.dumps({"permission": "allow"}))


if __name__ == "__main__":
    main()
