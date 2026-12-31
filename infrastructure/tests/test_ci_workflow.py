#!/usr/bin/env python3
"""Tests for the pull request CI workflow, run with the standard library only.

The workflow is parsed statically, except for the Go formatting step, which runs against a fake
`gofmt` because the real one exits successfully even when it finds unformatted files.

Run from the repository root with:

    python3 -m unittest discover -s infrastructure/tests -p "test_ci_workflow.py"
"""

import re
import textwrap
import unittest
from dataclasses import dataclass
from pathlib import PurePosixPath

from test_local_infra import REPO_ROOT, FakeToolsTestCase, read_required, yaml_children

WORKFLOW_FILE = REPO_ROOT / ".github/workflows/test.yml"
GO_DIR = "services/kubernetes-service"
PYTHON_DIR = "services/ai-service"
FRONTEND_DIR = "frontend"
IMAGE_CONTEXTS = {GO_DIR, PYTHON_DIR, FRONTEND_DIR}
BUILD_ACTION = "docker/build-push-action"

# Prevents `npm run lint` from matching a different script such as `npm run lint:fix`.
END_OF_WORD = r"(?![\w:-])"

FAKE_GOFMT = """#!/bin/bash
if [ -n "$FAKE_UNFORMATTED" ]; then echo "$FAKE_UNFORMATTED"; fi
exit 0
"""


def scalar(value: str) -> str:
    """Return a single-line YAML value without surrounding quotes."""
    return value.strip().strip("\"'")


def normalise_path(value: str) -> str:
    """Return a repository path without quotes, a leading `./` or a trailing slash."""
    return str(PurePosixPath(scalar(value)))


@dataclass
class Step:
    """One workflow step and the directory it runs in."""

    settings: dict[str, str]
    default_directory: str

    @property
    def action(self) -> str:
        """Return the action name without its version, or an empty string."""
        return scalar(self.settings.get("uses", "")).partition("@")[0]

    @property
    def inputs(self) -> dict[str, str]:
        """Return the action inputs."""
        return yaml_children(self.settings.get("with", ""))

    @property
    def directory(self) -> str:
        """Return the effective working directory of a command or action."""
        if self.action:
            return normalise_path(self.inputs.get("working-directory", "."))
        return normalise_path(self.settings.get("working-directory", self.default_directory))

    @property
    def script(self) -> str:
        """Return the shell script with its YAML block marker and indentation removed."""
        run = re.sub(r"\A[|>][+-]?\n", "", self.settings.get("run", ""))
        return textwrap.dedent(run)

    @property
    def commands(self) -> list[str]:
        """Return the script lines, joining backslash continuations."""
        return re.sub(r"\\\n\s*", " ", self.script).splitlines()


@dataclass
class Job:
    """One workflow job."""

    settings: dict[str, str]

    @property
    def steps(self) -> list[Step]:
        """Return the job's steps in order."""
        defaults = yaml_children(self.settings.get("defaults", ""))
        default_directory = yaml_children(defaults.get("run", "")).get("working-directory", ".")
        block = self.settings.get("steps", "")
        marker = re.match(r" *- ", block)
        if marker is None:
            return []
        items = re.split(rf"(?m)^{re.escape(marker[0])}", block)[1:]
        padding = " " * len(marker[0])
        return [Step(yaml_children(padding + item), default_directory) for item in items]


def workflow() -> dict[str, str]:
    """Return the top-level workflow settings."""
    return yaml_children(read_required(WORKFLOW_FILE))


def jobs() -> dict[str, Job]:
    """Return every workflow job by its identifier."""
    blocks = yaml_children(workflow().get("jobs", ""))
    return {name: Job(yaml_children(block)) for name, block in blocks.items()}


def require_job(name: str) -> Job:
    """Return a job, failing the test clearly when it is missing."""
    job = jobs().get(name)
    if job is None:
        raise AssertionError(f"workflow has no {name!r} job")
    return job


def matrix_values(job: Job, key: str) -> set[str]:
    """Return a matrix key's values from an inline list, a block list or `include` entries."""
    strategy = job.settings.get("strategy", "")
    values: set[str] = set()
    pattern = rf"(?m)^[ -]*{re.escape(key)}:[ ]*(?:\[([^\]]*)\]|(\S+)|((?:\n\s*- [^:\n]+$)+))"
    for inline, single, block in re.findall(pattern, strategy):
        values.update(item for item in inline.split(",") if item.strip())
        values.update(re.findall(r"- (.+)", block))
        if single:
            values.add(single)
    return values


def build_contexts(job: Job, step: Step) -> set[str]:
    """Return the directories an image build step uses, expanding a matrix expression."""
    context = scalar(step.inputs.get("context", "."))
    expression = re.search(r"\$\{\{\s*matrix\.([\w-]+)\s*\}\}", context)
    if expression is None:
        return {normalise_path(context)}
    return {
        normalise_path(context.replace(expression[0], scalar(value)))
        for value in matrix_values(job, expression[1])
    }


class TestWorkflowSettings(unittest.TestCase):
    """The workflow runs for every pull request with read-only access."""

    def test_runs_on_every_pull_request(self) -> None:
        triggers = yaml_children(workflow().get("on", ""))
        self.assertIn("pull_request", triggers)
        self.assertEqual(triggers["pull_request"], "", "pull requests must not be filtered")

    def test_runs_on_push_to_main_only(self) -> None:
        triggers = yaml_children(workflow().get("on", ""))
        branches = yaml_children(triggers.get("push", "")).get("branches", "")
        self.assertEqual(re.findall(r"[\w./*-]*\w[\w./*-]*", branches), ["main"])

    def test_token_can_only_read_contents(self) -> None:
        self.assertEqual(yaml_children(workflow().get("permissions", "")), {"contents": "read"})

    def test_no_job_requests_write_access(self) -> None:
        for name, job in jobs().items():
            with self.subTest(job=name):
                self.assertNotIn("write", job.settings.get("permissions", ""))

    def test_superseded_pull_request_runs_are_cancelled(self) -> None:
        concurrency = yaml_children(workflow().get("concurrency", ""))
        self.assertIn("github.ref", concurrency.get("group", ""))
        self.assertRegex(concurrency.get("cancel-in-progress", ""), r"true|pull_request")

    def test_required_jobs_are_defined(self) -> None:
        required = {"go", "python", "frontend", "docker", "contracts", "infrastructure"}
        self.assertEqual(required - set(jobs()), set())

    def test_failures_are_not_ignored(self) -> None:
        for name, job in jobs().items():
            with self.subTest(job=name):
                self.assertNotIn("continue-on-error", job.settings)
                for step in job.steps:
                    self.assertNotIn("continue-on-error", step.settings)
                    self.assertNotRegex(step.script, r"\|\|\s*(true|:)(\s|$)")


class TestJobCommands(unittest.TestCase):
    """Each job runs its required checks in the directory of the service it validates."""

    def assert_runs(self, job_name: str, directory: str, checks: dict[str, str]) -> None:
        """Assert that a command matching each pattern runs in the directory."""
        steps = require_job(job_name).steps
        commands = [
            command for step in steps if step.directory == directory for command in step.commands
        ]
        for check, pattern in checks.items():
            with self.subTest(check=check):
                self.assertTrue(
                    any(re.search(pattern, command) for command in commands),
                    f"{job_name!r} job does not run {check} in {directory}; found {commands}",
                )

    def test_go_job_vets_tests_with_race_detector_and_builds(self) -> None:
        self.assert_runs(
            "go",
            GO_DIR,
            {
                "go vet": r"\bgo vet (?:-tags=\S+\s+)?\./\.\.\.",
                "go test -race": r"\bgo test (?=.*-race\b).*\./\.\.\.",
                "go build": r"\bgo build\b",
            },
        )

    def test_go_job_runs_golangci_lint(self) -> None:
        linters = [
            step
            for step in require_job("go").steps
            if step.action == "golangci/golangci-lint-action"
            or any(re.search(r"\bgolangci-lint\b.* run\b", line) for line in step.commands)
        ]
        self.assertTrue(linters, "'go' job does not run golangci-lint")
        self.assertEqual({step.directory for step in linters}, {GO_DIR})

    def test_python_job_runs_lint_format_type_and_unit_checks(self) -> None:
        self.assert_runs(
            "python",
            PYTHON_DIR,
            {
                "ruff check": r"\bruff check\b",
                "ruff format --check": r"\bruff format\b.*--check\b",
                "mypy --strict": r"\bmypy\b.*--strict\b",
                "pytest": r"\bpytest\b",
            },
        )

    def test_frontend_job_runs_format_lint_type_unit_and_build_checks(self) -> None:
        self.assert_runs(
            "frontend",
            FRONTEND_DIR,
            {
                "Prettier": rf"\bnpm run format:check{END_OF_WORD}|\bprettier --check\b",
                "ESLint": rf"\bnpm run lint{END_OF_WORD}|\beslint \.",
                "TypeScript": rf"\bnpm run typecheck{END_OF_WORD}|\btsc --noEmit\b",
                "Vitest": rf"\bnpm (run )?test{END_OF_WORD}|\bvitest run\b",
                "Vite build": rf"\bnpm run build{END_OF_WORD}|\bvite build\b",
            },
        )

    def test_contracts_job_still_validates_openapi(self) -> None:
        self.assert_runs("contracts", ".", {"OpenAPI validation": r"openapi-spec-validator"})

    def test_infrastructure_job_still_runs_tests_and_validates_compose(self) -> None:
        self.assert_runs(
            "infrastructure",
            ".",
            {
                "infrastructure tests": r"unittest discover -s infrastructure/tests",
                "Compose validation": r"docker compose\b.* config\b",
            },
        )


class TestGoFormattingStep(FakeToolsTestCase):
    """The Go formatting step fails the job when files need formatting."""

    def setUp(self) -> None:
        super().setUp()
        for tool in ("go", "golangci-lint"):
            self.install_tool(tool, "#!/bin/bash\nexit 0\n")
        self.install_tool("gofmt", FAKE_GOFMT)
        steps = [
            step
            for step in require_job("go").steps
            if any(re.search(r"\bgofmt\b.* -l\b", line) for line in step.commands)
        ]
        self.assertTrue(steps, "'go' job does not run gofmt -l")
        self.assertEqual({step.directory for step in steps}, {GO_DIR})
        self.script = self.work_dir / "format-step.sh"
        self.script.write_text(steps[0].script, encoding="utf-8")

    def test_formatted_code_passes(self) -> None:
        self.assert_succeeded(self.run_command("bash", "-e", str(self.script)))

    def test_unformatted_code_fails_and_names_the_file(self) -> None:
        unformatted = "cmd/server/main.go"
        completed = self.run_command("bash", "-e", str(self.script), FAKE_UNFORMATTED=unformatted)
        self.assertNotEqual(completed.returncode, 0, "unformatted files do not fail the step")
        self.assertIn(unformatted, completed.stdout + completed.stderr)


class TestDockerJob(unittest.TestCase):
    """The Docker job builds every service image without publishing it."""

    def setUp(self) -> None:
        self.job = require_job("docker")
        self.builds = [step for step in self.job.steps if step.action == BUILD_ACTION]

    def test_every_service_image_is_built(self) -> None:
        contexts = {path for step in self.builds for path in build_contexts(self.job, step)}
        self.assertEqual(contexts, IMAGE_CONTEXTS)

    def test_image_builds_never_push(self) -> None:
        self.assertTrue(self.builds, f"'docker' job does not use {BUILD_ACTION}")
        for step in self.builds:
            with self.subTest(step=step.settings.get("name")):
                self.assertEqual(scalar(step.inputs.get("push", "")), "false")
                self.assertNotRegex(step.inputs.get("outputs", ""), r"push=true|type=registry")

    def test_job_does_not_log_in_or_push_with_commands(self) -> None:
        for step in self.job.steps:
            with self.subTest(step=step.settings.get("name")):
                self.assertNotEqual(step.action, "docker/login-action")
                self.assertNotRegex(step.script, r"\bdocker\b.*\b(login|push)\b|--push\b")


if __name__ == "__main__":
    unittest.main()
