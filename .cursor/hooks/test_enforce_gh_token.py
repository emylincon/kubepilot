#!/usr/bin/env python3
"""Tests for enforce-gh-token.py, run with the standard library only.

Run from the repository root with:

    python3 -m unittest discover -s .cursor/hooks -p "test_*.py"
"""

import json
import re
import subprocess
import sys
import unittest
from pathlib import Path

HOOKS_DIR = Path(__file__).resolve().parent
HOOK = HOOKS_DIR / "enforce-gh-token.py"
HOOKS_JSON = HOOKS_DIR.parent / "hooks.json"

# Not a real credential; just a string longer than the hook's literal limit.
LONG_LITERAL = "ghp_" + "x" * 24


def run_hook_raw(stdin_text: str) -> subprocess.CompletedProcess[str]:
    """Run the hook on raw stdin and return the completed process."""
    return subprocess.run(
        [sys.executable, str(HOOK)],
        input=stdin_text,
        capture_output=True,
        text=True,
        check=False,
        timeout=10,
    )


def run_hook(command: str) -> str:
    """Run the hook on one shell command and return its permission verdict."""
    completed = run_hook_raw(json.dumps({"command": command}))
    if completed.returncode != 0:
        raise AssertionError(f"hook failed for {command!r}: {completed.stderr}")
    return json.loads(completed.stdout)["permission"]


def load_matcher() -> re.Pattern[str]:
    """Load the beforeShellExecution matcher regex from hooks.json."""
    config = json.loads(HOOKS_JSON.read_text(encoding="utf-8"))
    return re.compile(config["hooks"]["beforeShellExecution"][0]["matcher"])


class TestEnforceGhToken(unittest.TestCase):
    """Behaviour of the shared `gh` token hook."""

    def test_bare_gh_is_allowed_for_keyring_auth(self) -> None:
        self.assertEqual(run_hook("gh pr list"), "allow")

    def test_gh_token_from_any_env_var_is_allowed(self) -> None:
        for variable in ("GIT_PERSONAL_TOKEN", "GH_TOKEN", "GITHUB_TOKEN", "MY_TOKEN"):
            with self.subTest(variable=variable):
                command = f'GH_TOKEN="${variable}" gh pr list'
                self.assertEqual(run_hook(command), "allow")

    def test_gh_token_from_embedded_env_var_is_allowed(self) -> None:
        command = 'GH_TOKEN="prefix_$MY_TOKEN" gh pr list'
        self.assertEqual(run_hook(command), "allow")

    def test_gh_token_from_command_substitution_is_allowed(self) -> None:
        command = 'GH_TOKEN="$(cat-token-file)" gh pr list'
        self.assertEqual(run_hook(command), "allow")

    def test_empty_gh_token_is_denied(self) -> None:
        self.assertEqual(run_hook('GH_TOKEN="" gh pr list'), "deny")
        self.assertEqual(run_hook("GH_TOKEN= gh pr list"), "deny")

    def test_empty_github_token_is_denied(self) -> None:
        self.assertEqual(run_hook('GITHUB_TOKEN="" gh pr list'), "deny")
        self.assertEqual(run_hook('GITHUB_ENTERPRISE_TOKEN="" gh pr list'), "deny")

    def test_env_flag_prefix_with_empty_token_is_denied(self) -> None:
        self.assertEqual(run_hook('env -i GH_TOKEN="" gh pr list'), "deny")

    def test_exported_empty_gh_token_is_denied_for_later_segment(self) -> None:
        command = 'export GH_TOKEN=""; gh pr list'
        self.assertEqual(run_hook(command), "deny")

    def test_exported_token_from_env_var_allows_later_segment(self) -> None:
        command = 'export GH_TOKEN="$MY_TOKEN"; gh pr list'
        self.assertEqual(run_hook(command), "allow")

    def test_unset_clears_exported_empty_token(self) -> None:
        command = 'export GH_TOKEN=""; unset GH_TOKEN; gh pr list'
        self.assertEqual(run_hook(command), "allow")

    def test_unset_of_other_variable_keeps_unsafe_export(self) -> None:
        command = 'export GH_TOKEN=""; unset GITHUB_TOKEN; gh pr list'
        self.assertEqual(run_hook(command), "deny")

    def test_safe_other_variable_does_not_hide_unsafe_export(self) -> None:
        command = 'export GH_TOKEN="" GITHUB_TOKEN="$MY_TOKEN"; gh pr list'
        self.assertEqual(run_hook(command), "deny")

    def test_long_literal_gh_token_is_denied(self) -> None:
        self.assertEqual(run_hook(f"GH_TOKEN={LONG_LITERAL} gh pr list"), "deny")

    def test_long_literal_github_token_is_denied(self) -> None:
        self.assertEqual(run_hook(f"GITHUB_TOKEN={LONG_LITERAL} gh pr list"), "deny")

    def test_token_shape_anywhere_is_denied(self) -> None:
        self.assertEqual(run_hook(f"echo {LONG_LITERAL}"), "deny")
        self.assertEqual(run_hook(f"export GH_TOKEN={LONG_LITERAL}"), "deny")

    def test_literal_length_boundary(self) -> None:
        self.assertEqual(run_hook(f"GH_TOKEN={'x' * 19} gh pr list"), "allow")
        self.assertEqual(run_hook(f"GH_TOKEN={'x' * 20} gh pr list"), "deny")

    def test_short_literal_gh_token_is_allowed_for_tests(self) -> None:
        self.assertEqual(run_hook("GH_TOKEN=test gh pr list"), "allow")

    def test_safe_assignment_repairs_unsafe_export(self) -> None:
        command = 'export GH_TOKEN=""; GH_TOKEN="$MY_TOKEN" gh pr list'
        self.assertEqual(run_hook(command), "allow")

    def test_non_gh_command_mentioning_gh_is_allowed(self) -> None:
        self.assertEqual(run_hook("rg gh README.md"), "allow")

    def test_heredoc_mentioning_unsafe_assignment_is_allowed(self) -> None:
        command = "cat <<'EOF'\nGH_TOKEN=\"\" gh pr list\nEOF"
        self.assertEqual(run_hook(command), "allow")

    def test_herestring_does_not_swallow_later_lines(self) -> None:
        command = 'cat <<< foo\nGH_TOKEN="" gh pr list'
        self.assertEqual(run_hook(command), "deny")

    def test_bit_shift_does_not_swallow_later_lines(self) -> None:
        command = 'echo $((1<<2))\nGH_TOKEN="" gh pr list'
        self.assertEqual(run_hook(command), "deny")

    def test_second_bare_gh_segment_is_allowed(self) -> None:
        command = 'GH_TOKEN="$MY_TOKEN" gh pr list && gh issue list'
        self.assertEqual(run_hook(command), "allow")

    def test_nested_gh_with_empty_token_is_denied(self) -> None:
        command = 'echo $(GH_TOKEN="" gh pr list)'
        self.assertEqual(run_hook(command), "deny")

    def test_nested_gh_with_sourced_token_is_allowed(self) -> None:
        command = 'echo $(GH_TOKEN="$MY_TOKEN" gh pr list)'
        self.assertEqual(run_hook(command), "allow")

    def test_absolute_path_gh_with_empty_token_is_denied(self) -> None:
        command = 'GH_TOKEN="" /opt/homebrew/bin/gh pr list'
        self.assertEqual(run_hook(command), "deny")

    def test_missing_command_is_allowed(self) -> None:
        completed = run_hook_raw("{}")
        self.assertEqual(completed.returncode, 0)
        self.assertEqual(json.loads(completed.stdout)["permission"], "allow")

    def test_malformed_json_exits_nonzero_for_fail_open(self) -> None:
        # hooks.json sets failClosed to false, so a crashing hook lets the
        # command through to `gh`, which reports any authentication problem.
        completed = run_hook_raw("not json")
        self.assertNotEqual(completed.returncode, 0)


class TestHooksJsonMatcher(unittest.TestCase):
    """The hooks.json matcher must trigger on every denied command form."""

    def test_matcher_triggers_on_denied_forms(self) -> None:
        matcher = load_matcher()
        denied_commands = [
            'GH_TOKEN="" gh pr list',
            f"GH_TOKEN={LONG_LITERAL} gh pr list",
            f"GITHUB_TOKEN={LONG_LITERAL} gh pr list",
            f"export GH_TOKEN={LONG_LITERAL}",
            'GH_TOKEN="" /opt/homebrew/bin/gh pr list',
            'echo $(GH_TOKEN="" gh pr list)',
        ]
        for command in denied_commands:
            with self.subTest(command=command):
                self.assertIsNotNone(matcher.search(command))

    def test_matcher_triggers_on_plain_gh(self) -> None:
        self.assertIsNotNone(load_matcher().search("gh pr list"))


if __name__ == "__main__":
    unittest.main()
