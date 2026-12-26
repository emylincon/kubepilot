#!/usr/bin/env python3
"""Tests for the local development infrastructure, run with the standard library only.

No Docker daemon, cluster or network is used: configuration is parsed statically, and scripts run
against fake `kind`, `kubectl` and `docker` binaries.

Run from the repository root with:

    python3 -m unittest discover -s infrastructure/tests -p "test_*.py"
"""

import os
import re
import shutil
import subprocess
import tempfile
import unittest
from dataclasses import dataclass, field
from pathlib import Path
from urllib.parse import urlsplit

REPO_ROOT = Path(__file__).resolve().parents[2]
COMPOSE_FILE = REPO_ROOT / "docker-compose.yml"
ENV_EXAMPLE = REPO_ROOT / ".env.example"
MAKEFILE = REPO_ROOT / "Makefile"
NGINX_CONF = REPO_ROOT / "infrastructure/local/proxy/nginx.conf"
KIND_DIR = REPO_ROOT / "infrastructure/local/kind"

DOCKERFILES = (
    "services/kubernetes-service/Dockerfile",
    "services/ai-service/Dockerfile",
    "frontend/Dockerfile",
)
KIND_SCRIPTS = ("create.sh", "delete.sh", "status.sh")
DEFAULT_CLUSTER = "kubepilot"
SYSTEM_PATH = "/usr/bin:/bin"
COMMAND_TIMEOUT_SECONDS = 20
FIRST_UNPRIVILEGED_PORT = 1024

# Mimics the kind behaviour the scripts depend on: creating an existing cluster fails, and
# listing no clusters succeeds with a message on stderr.
FAKE_KIND = r"""#!/bin/bash
state="$FAKE_STATE_DIR/clusters"
echo "$*" >> "$FAKE_STATE_DIR/kind.log"
touch "$state"
action="$1 $2"
name="${KIND_CLUSTER_NAME:-kind}"
config=""
while [ $# -gt 0 ]; do
  case "$1" in
    --name|-n) name="$2"; shift ;;
    --name=*) name="${1#*=}" ;;
    --config) config="$2"; shift ;;
    --config=*) config="${1#*=}" ;;
  esac
  shift
done
case "$action" in
  "get clusters")
    if [ -s "$state" ]; then cat "$state"; else echo "No kind clusters found." >&2; fi ;;
  "get nodes") echo "$name-control-plane" ;;
  "create cluster")
    if [ -n "$FAKE_KIND_CREATE_FAILS" ]; then echo "ERROR: create failed" >&2; exit 1; fi
    if grep -Fxq -- "$name" "$state"; then echo "ERROR: already exists" >&2; exit 1; fi
    if [ ! -f "$config" ]; then echo "ERROR: config not found: '$config'" >&2; exit 1; fi
    echo "$name" >> "$state" ;;
  "delete cluster")
    grep -Fxv -- "$name" "$state" > "$state.new"
    mv "$state.new" "$state" ;;
esac
exit 0
"""

FAKE_TOOL = """#!/bin/bash
exit 0
"""


def read_required(path: Path) -> str:
    """Return the text of a required file, failing the test clearly when it is missing."""
    if not path.is_file():
        raise AssertionError(f"required file is missing: {path.relative_to(REPO_ROOT)}")
    return path.read_text(encoding="utf-8")


def is_pinned(image: str) -> bool:
    """Report whether an image reference has a digest or a versioned, non-latest tag."""
    if re.search(r"@sha256:[0-9a-f]{64}$", image):
        return True
    _, separator, tag = image.rsplit("/", 1)[-1].partition(":")
    return bool(separator) and "latest" not in tag and re.search(r"\d", tag) is not None


# --- Dockerfile parsing ---------------------------------------------------------------------------


@dataclass
class Stage:
    """One Dockerfile build stage."""

    base: str
    name: str
    user: str | None = None
    copy_sources: list[str] = field(default_factory=list)


def parse_dockerfile(text: str) -> list[Stage]:
    """Parse the build stages, expanding defaults of ARGs declared before the first FROM."""
    without_comments = re.sub(r"(?m)^\s*#.*\n?", "", text)
    joined = re.sub(r"\\\s*\n", " ", without_comments)
    global_args: dict[str, str] = {}
    stages: list[Stage] = []

    def expand(value: str) -> str:
        return re.sub(r"\$\{?(\w+)\}?", lambda match: global_args.get(match[1], match[0]), value)

    for line in joined.splitlines():
        instruction, _, rest = line.strip().partition(" ")
        words = [word for word in rest.split() if not word.startswith("--platform")]
        match instruction.upper():
            case "ARG" if not stages and "=" in rest:
                key, _, value = rest.strip().partition("=")
                global_args[key] = value.strip("\"'")
            case "FROM":
                name = words[2] if len(words) == 3 else str(len(stages))
                stages.append(Stage(base=expand(words[0]), name=name.lower()))
            case "USER" if stages:
                stages[-1].user = rest.strip()
            case "COPY" if stages:
                stages[-1].copy_sources += re.findall(r"--from=(\S+)", expand(rest))
    return stages


def external_images(stages: list[Stage]) -> list[str]:
    """Return the images pulled from a registry, excluding `scratch` and earlier stages."""
    internal = {"scratch"} | {stage.name for stage in stages}
    internal |= {str(index) for index in range(len(stages))}
    references = [stage.base for stage in stages]
    references += [source for stage in stages for source in stage.copy_sources]
    return [reference for reference in references if reference.lower() not in internal]


def runtime_user(stages: list[Stage]) -> str | None:
    """Return the USER of the final stage, following stages it is built from."""
    by_name = {stage.name: stage for stage in stages}
    stage: Stage | None = stages[-1]
    while stage is not None:
        if stage.user is not None:
            return stage.user
        parent = by_name.get(stage.base.lower())
        stage = parent if parent is not stage else None
    return None


# --- Compose parsing ------------------------------------------------------------------------------


def yaml_children(block: str) -> dict[str, str]:
    """Split block-style YAML into its outermost keys and their raw values.

    This covers only the mapping structure the tests need; the standard library has no YAML parser.
    """
    lines = [re.sub(r"(^|\s)#.*$", "", line).rstrip() for line in block.splitlines()]
    lines = [line for line in lines if line and line != "---"]
    if not lines:
        return {}
    indent = len(lines[0]) - len(lines[0].lstrip())
    children: dict[str, list[str]] = {}
    current: list[str] = []
    for line in lines:
        match = re.match(rf" {{{indent}}}([\w.-]+):(?:\s+(.*))?$", line)
        if match:
            current = children.setdefault(match[1], [])
            if match[2]:
                current.append(match[2])
        else:
            current.append(line)
    return {key: "\n".join(value) for key, value in children.items()}


def compose_services() -> dict[str, dict[str, str]]:
    """Return each Compose service with its raw settings."""
    services = yaml_children(read_required(COMPOSE_FILE)).get("services", "")
    return {name: yaml_children(block) for name, block in yaml_children(services).items()}


# --- Nginx parsing --------------------------------------------------------------------------------


@dataclass
class Directive:
    """One nginx directive and, for blocks, its children."""

    name: str
    args: list[str]
    children: list["Directive"] = field(default_factory=list)

    def named(self, name: str) -> list["Directive"]:
        """Return direct children with the given name."""
        return [child for child in self.children if child.name == name]


@dataclass
class Route:
    """Where nginx forwards a request, and the block chain (outermost first) that decided it."""

    host: str
    path: str
    chain: list[Directive]

    def setting(self, name: str) -> str | None:
        """Return an inherited single-value setting, innermost first."""
        for block in reversed(self.chain):
            if found := block.named(name):
                return found[-1].args[0]
        return None

    def headers(self) -> dict[str, str]:
        """Return forwarded headers; nginx inherits them only if the inner block sets none."""
        for block in reversed(self.chain):
            if found := block.named("proxy_set_header"):
                return {item.args[0].lower(): item.args[1] for item in found}
        return {}


def parse_nginx(text: str) -> Directive:
    """Parse nginx configuration into a tree under a synthetic root."""
    token_pattern = re.compile(
        r"""\#[^\n]*|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[{};]|(?:\$\{\w+\}|[^\s{};"'])+"""
    )
    root = Directive("root", [])
    stack = [root]
    words: list[str] = []
    for token in token_pattern.findall(text):
        if token.startswith("#"):
            continue
        if token in ("{", ";"):
            if not words:
                raise AssertionError(f"nginx.conf has an unexpected {token!r}")
            directive = Directive(words[0], words[1:])
            stack[-1].children.append(directive)
            if token == "{":
                stack.append(directive)
            words = []
        elif token == "}":
            if words or len(stack) == 1:
                raise AssertionError("nginx.conf has a missing ';' or an unbalanced '}'")
            stack.pop()
        else:
            words.append(token[1:-1] if token[0] in "\"'" else token)
    if words or len(stack) != 1:
        raise AssertionError("nginx.conf ends inside a directive or block")
    return root


def match_location(server: Directive, path: str) -> Directive:
    """Select a location using nginx precedence: exact, `^~`, regex, then longest prefix."""
    best: Directive | None = None
    regexes: list[Directive] = []
    for location in server.named("location"):
        modifier = location.args[0] if len(location.args) == 2 else ""
        pattern = location.args[-1]
        if modifier == "=":
            if path == pattern:
                return location
        elif modifier in ("~", "~*"):
            if re.search(pattern, path, re.IGNORECASE if modifier == "~*" else 0):
                regexes.append(location)
        elif path.startswith(pattern) and (best is None or len(pattern) > len(best.args[-1])):
            best = location
    if regexes and not (best and best.args[0] == "^~"):
        return regexes[0]
    if best is None:
        raise AssertionError(f"no nginx location matches {path}")
    return best


def resolve_route(path: str) -> Route:
    """Resolve the service and upstream path that nginx.conf gives a request path."""
    root = parse_nginx(read_required(NGINX_CONF))
    outer = [root, *root.named("http")]
    servers = [(block, server) for block in outer for server in block.named("server")]
    if len(servers) != 1:
        raise AssertionError(f"nginx.conf must define exactly one server, found {len(servers)}")
    parent, server = servers[0]
    location = match_location(server, path)
    chain = [parent, server, location]

    variables = {
        item.args[0].lstrip("$"): item.args[1] for block in chain for item in block.named("set")
    }
    targets = location.named("proxy_pass")
    if not targets:
        raise AssertionError(f"nginx location for {path} has no proxy_pass")
    raw_target = targets[0].args[0]
    target = re.sub(r"\$\{?(\w+)\}?", lambda match: variables.get(match[1], match[0]), raw_target)
    parsed = re.match(r"https?://([\w.-]+)(?::(?:\d+|\$\{\w+\}))?(.*)$", target)
    if parsed is None:
        raise AssertionError(f"cannot interpret proxy_pass {raw_target!r}")
    host, uri = parsed[1], parsed[2]

    for block in outer:
        for upstream in block.named("upstream"):
            if upstream.args == [host]:
                host = upstream.named("server")[0].args[0].split(":")[0]
                break

    for rewrite in location.named("rewrite"):
        replacement = re.sub(r"\$(\d)", r"\\\1", rewrite.args[1])
        rewritten, count = re.subn(rewrite.args[0], replacement, path, count=1)
        if count:
            return Route(host, rewritten, chain)
    if uri in ("", "$request_uri", "$uri"):
        forwarded = path
    elif "$" in raw_target:
        forwarded = uri
    else:
        forwarded = uri + path[len(location.args[-1]) :]
    return Route(host, forwarded, chain)


# --- Script sandbox -------------------------------------------------------------------------------


class FakeToolsTestCase(unittest.TestCase):
    """Base case that runs commands with fake tools and a temporary home directory."""

    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.work_dir = Path(temporary.name)
        self.bin_dir = self.work_dir / "bin"
        self.bin_dir.mkdir()
        self.install_tool("kind", FAKE_KIND)
        self.install_tool("kubectl", FAKE_TOOL)
        self.install_tool("docker", FAKE_TOOL)

    def install_tool(self, name: str, script: str) -> None:
        """Install an executable fake on the sandboxed PATH."""
        tool = self.bin_dir / name
        tool.write_text(script, encoding="utf-8")
        tool.chmod(0o755)

    def remove_kind(self) -> None:
        """Make `kind` unavailable to the script under test."""
        (self.bin_dir / "kind").unlink()
        if shutil.which("kind", path=SYSTEM_PATH):
            self.skipTest("a real kind binary in a system directory cannot be hidden")

    def set_clusters(self, *names: str) -> None:
        """Set the clusters that the fake kind reports."""
        (self.work_dir / "clusters").write_text(
            "".join(f"{name}\n" for name in names), encoding="utf-8"
        )

    def clusters(self) -> list[str]:
        """Return the clusters that exist in the fake kind."""
        state = self.work_dir / "clusters"
        return state.read_text(encoding="utf-8").split() if state.exists() else []

    def kind_calls(self) -> str:
        """Return the arguments of every fake kind call, one call per line."""
        log = self.work_dir / "kind.log"
        return log.read_text(encoding="utf-8") if log.exists() else ""

    def run_command(self, *command: str, **extra_env: str) -> subprocess.CompletedProcess[str]:
        """Run a command outside the repository so scripts cannot rely on the caller's cwd."""
        env = {
            "PATH": f"{self.bin_dir}:{SYSTEM_PATH}",
            "HOME": str(self.work_dir),
            "KUBECONFIG": str(self.work_dir / "kubeconfig"),
            "FAKE_STATE_DIR": str(self.work_dir),
            **extra_env,
        }
        return subprocess.run(
            command,
            cwd=self.work_dir,
            env=env,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            check=False,
            timeout=COMMAND_TIMEOUT_SECONDS,
        )

    def run_script(self, name: str, **extra_env: str) -> subprocess.CompletedProcess[str]:
        """Run a Kind script directly, which also requires its executable bit and shebang."""
        script = KIND_DIR / name
        read_required(script)
        self.assertTrue(os.access(script, os.X_OK), f"{name} is not executable")
        return self.run_command(str(script), **extra_env)

    def assert_succeeded(self, completed: subprocess.CompletedProcess[str]) -> None:
        """Assert a zero exit code, showing output on failure."""
        self.assertEqual(completed.returncode, 0, completed.stdout + completed.stderr)


# --- Tests ----------------------------------------------------------------------------------------


class TestDockerfiles(unittest.TestCase):
    """Service images are pinned and do not run as root."""

    def test_all_pulled_images_are_pinned(self) -> None:
        for dockerfile in DOCKERFILES:
            with self.subTest(dockerfile=dockerfile):
                stages = parse_dockerfile(read_required(REPO_ROOT / dockerfile))
                self.assertTrue(stages, "Dockerfile has no FROM instruction")
                for image in external_images(stages):
                    self.assertTrue(is_pinned(image), f"image is not pinned: {image}")

    def test_final_stage_runs_as_explicit_non_root_user(self) -> None:
        for dockerfile in DOCKERFILES:
            with self.subTest(dockerfile=dockerfile):
                stages = parse_dockerfile(read_required(REPO_ROOT / dockerfile))
                self.assertTrue(stages, "Dockerfile has no FROM instruction")
                user = runtime_user(stages)
                self.assertIsNotNone(user, "final stage does not set USER")
                self.assertNotIn(str(user).split(":")[0], ("", "root", "0"))


class TestDockerCompose(unittest.TestCase):
    """Compose defines the local stack with pinned images behind one proxy port."""

    def test_required_services_are_defined(self) -> None:
        required = {"postgres", "proxy", "kubernetes-service", "ai-service", "frontend"}
        self.assertEqual(required - set(compose_services()), set())

    def test_every_image_is_pinned(self) -> None:
        images = {
            name: service["image"].strip("\"'")
            for name, service in compose_services().items()
            # A service with `build` uses `image` only to name its local build output.
            if "image" in service and "build" not in service
        }
        self.assertTrue(images, "no service uses a registry image")
        for name, image in images.items():
            with self.subTest(service=name):
                self.assertTrue(is_pinned(image), f"image is not pinned: {image}")

    def test_postgres_uses_agreed_pgvector_image(self) -> None:
        image = compose_services().get("postgres", {}).get("image", "").strip("\"'")
        self.assertEqual(image, "pgvector/pgvector:0.8.0-pg17")

    def test_proxy_uses_unprivileged_nginx_image(self) -> None:
        image = compose_services().get("proxy", {}).get("image", "").strip("\"'")
        self.assertRegex(image, r"^(docker\.io/)?nginxinc/nginx-unprivileged[:@]")

    def test_application_services_are_built_from_their_directories(self) -> None:
        services = compose_services()
        for dockerfile in DOCKERFILES:
            directory = str(Path(dockerfile).parent)
            name = Path(directory).name
            with self.subTest(service=name):
                self.assertIn(directory, services.get(name, {}).get("build", ""))

    def test_proxy_port_is_configurable_and_targets_nginx_listener(self) -> None:
        ports = compose_services().get("proxy", {}).get("ports", "")
        published = re.search(r"\$\{PROXY_PORT:-3000\}:(\d+)", ports)
        if published is None and re.search(r"published:\s*\"?\$\{PROXY_PORT:-3000\}", ports):
            published = re.search(r"target:\s*(\d+)", ports)
        self.assertIsNotNone(published, f"proxy does not publish PROXY_PORT: {ports!r}")
        assert published is not None

        listeners = re.findall(r"(?m)^\s*listen\s+(?:\S*:)?(\d+)", read_required(NGINX_CONF))
        self.assertIn(published[1], listeners)
        self.assertGreaterEqual(int(published[1]), FIRST_UNPRIVILEGED_PORT)

    def test_proxy_mounts_repository_nginx_config(self) -> None:
        volumes = compose_services().get("proxy", {}).get("volumes", "")
        self.assertIn("infrastructure/local/proxy", volumes)


class TestReverseProxy(unittest.TestCase):
    """Nginx routes each path to its owning service."""

    def assert_routes(self, cases: dict[str, tuple[str, str]]) -> None:
        """Assert the target service and forwarded path for each request path."""
        for path, expected in cases.items():
            with self.subTest(path=path):
                route = resolve_route(path)
                self.assertEqual((route.host, route.path), expected)

    def test_ai_resources_route_to_ai_service_with_path_unchanged(self) -> None:
        paths = (
            "/api/v1/investigations",
            "/api/v1/investigations/42/events",
            "/api/v1/conversations",
            "/api/v1/conversations/42",
            "/api/v1/chat",
        )
        self.assert_routes({path: ("ai-service", path) for path in paths})

    def test_ai_probes_are_rewritten_to_service_paths(self) -> None:
        self.assert_routes(
            {
                "/api/v1/ai/health": ("ai-service", "/api/v1/health"),
                "/api/v1/ai/ready": ("ai-service", "/api/v1/ready"),
            }
        )

    def test_kubernetes_probes_are_rewritten_to_service_paths(self) -> None:
        self.assert_routes(
            {
                "/api/v1/k8s/health": ("kubernetes-service", "/api/v1/health"),
                "/api/v1/k8s/ready": ("kubernetes-service", "/api/v1/ready"),
            }
        )

    def test_other_api_paths_route_to_kubernetes_service(self) -> None:
        paths = ("/api/v1/pods", "/api/v1/namespaces/payments/pods", "/api/v1/unknown")
        self.assert_routes({path: ("kubernetes-service", path) for path in paths})

    def test_non_api_paths_route_to_frontend(self) -> None:
        paths = ("/", "/investigations/42", "/assets/index.js")
        self.assert_routes({path: ("frontend", path) for path in paths})

    def test_streaming_routes_disable_buffering(self) -> None:
        for path in ("/api/v1/investigations/42/events", "/api/v1/conversations", "/api/v1/chat"):
            with self.subTest(path=path):
                route = resolve_route(path)
                self.assertEqual(route.setting("proxy_buffering"), "off")
                self.assertEqual(route.setting("proxy_http_version"), "1.1")
                self.assertEqual(route.headers().get("connection"), "")


class TestEnvExample(unittest.TestCase):
    """The example environment documents every variable with safe local defaults."""

    def setUp(self) -> None:
        self.assignments = re.findall(r"(?m)^([A-Z][A-Z0-9_]*)=(.*)$", read_required(ENV_EXAMPLE))
        self.values = {key: value.strip().strip("\"'") for key, value in self.assignments}

    def test_required_variables_are_documented(self) -> None:
        required = {
            "APP_ENV",
            "PROXY_PORT",
            "K8S_SERVICE_PORT",
            "AI_SERVICE_PORT",
            "POSTGRES_USER",
            "POSTGRES_PASSWORD",
            "POSTGRES_DB",
            "DATABASE_URL",
            "AI_PROVIDER",
            "OPENAI_API_KEY",
            "OPENAI_MODEL",
            "OLLAMA_BASE_URL",
            "OLLAMA_MODEL",
            "KUBERNETES_MODE",
            "PROMETHEUS_URL",
            "LOKI_URL",
            "LOG_LEVEL",
            "KIND_CLUSTER_NAME",
        }
        self.assertEqual(required - set(self.values), set())

    def test_variables_are_defined_once(self) -> None:
        names = [key for key, _ in self.assignments]
        self.assertEqual(sorted(names), sorted(set(names)))

    def test_openai_api_key_is_present_but_empty(self) -> None:
        self.assertEqual(self.values.get("OPENAI_API_KEY"), "")

    def test_defaults_match_compose_and_kind_scripts(self) -> None:
        self.assertEqual(self.values.get("PROXY_PORT"), "3000")
        self.assertEqual(self.values.get("KIND_CLUSTER_NAME"), DEFAULT_CLUSTER)

    def test_database_url_matches_postgres_credentials(self) -> None:
        raw_url = self.values.get("DATABASE_URL", "")
        url = urlsplit(re.sub(r"\$\{(\w+)\}", lambda match: self.values.get(match[1], ""), raw_url))
        self.assertTrue(url.scheme.startswith("postgresql"), f"unexpected URL: {raw_url!r}")
        self.assertEqual(
            (url.username, url.password, url.path.lstrip("/")),
            tuple(
                self.values.get(key)
                for key in ("POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB")
            ),
        )


class TestKindFiles(unittest.TestCase):
    """Static requirements for the Kind configuration and scripts."""

    def test_cluster_config_is_a_kind_cluster_with_a_control_plane(self) -> None:
        text = read_required(KIND_DIR / "cluster-config.yaml")
        config = yaml_children(text)
        self.assertEqual(config.get("kind"), "Cluster")
        self.assertEqual(config.get("apiVersion"), "kind.x-k8s.io/v1alpha4")
        self.assertRegex(config.get("nodes", ""), r"role:\s*control-plane")
        self.assertNotIn("\t", text, "YAML must not contain tabs")

    def test_cluster_config_node_images_are_pinned(self) -> None:
        text = read_required(KIND_DIR / "cluster-config.yaml")
        for image in re.findall(r"(?m)^[\s-]*image:\s*[\"']?([^\s\"']+)", text):
            with self.subTest(image=image):
                self.assertTrue(is_pinned(image))

    def test_scripts_are_executable_and_use_strict_mode(self) -> None:
        for name in KIND_SCRIPTS:
            with self.subTest(script=name):
                text = read_required(KIND_DIR / name)
                self.assertTrue(os.access(KIND_DIR / name, os.X_OK), "not executable")
                self.assertRegex(text, r"\A#!.*\bbash\b")
                self.assertRegex(text, r"(?m)^set -euo pipefail$")


class TestKindScripts(FakeToolsTestCase):
    """Behaviour of the Kind scripts against a fake `kind`."""

    def test_create_makes_default_cluster_when_absent(self) -> None:
        self.assert_succeeded(self.run_script("create.sh"))
        self.assertEqual(self.clusters(), [DEFAULT_CLUSTER])

    def test_create_uses_repository_cluster_config(self) -> None:
        self.assert_succeeded(self.run_script("create.sh"))
        self.assertIn("cluster-config.yaml", self.kind_calls())

    def test_create_uses_cluster_name_from_environment(self) -> None:
        self.assert_succeeded(self.run_script("create.sh", KIND_CLUSTER_NAME="custom"))
        self.assertEqual(self.clusters(), ["custom"])

    def test_create_is_idempotent_when_cluster_exists(self) -> None:
        self.set_clusters(DEFAULT_CLUSTER)
        self.assert_succeeded(self.run_script("create.sh"))
        self.assertEqual(self.clusters(), [DEFAULT_CLUSTER])
        self.assertNotIn("create cluster", self.kind_calls())
        self.assertNotIn("delete cluster", self.kind_calls())

    def test_create_ignores_clusters_with_similar_names(self) -> None:
        self.set_clusters("kubepilot-old", "my-kubepilot")
        self.assert_succeeded(self.run_script("create.sh"))
        self.assertIn(DEFAULT_CLUSTER, self.clusters())

    def test_create_fails_when_kind_cannot_create_cluster(self) -> None:
        completed = self.run_script("create.sh", FAKE_KIND_CREATE_FAILS="1")
        self.assertNotEqual(completed.returncode, 0)

    def test_delete_removes_only_the_named_cluster(self) -> None:
        self.set_clusters("kubepilot-old", DEFAULT_CLUSTER)
        self.assert_succeeded(self.run_script("delete.sh"))
        self.assertEqual(self.clusters(), ["kubepilot-old"])

    def test_delete_uses_cluster_name_from_environment(self) -> None:
        self.set_clusters(DEFAULT_CLUSTER, "custom")
        self.assert_succeeded(self.run_script("delete.sh", KIND_CLUSTER_NAME="custom"))
        self.assertEqual(self.clusters(), [DEFAULT_CLUSTER])

    def test_delete_is_idempotent_when_cluster_is_absent(self) -> None:
        self.assert_succeeded(self.run_script("delete.sh"))
        self.assertEqual(self.clusters(), [])

    def test_status_reports_existing_cluster(self) -> None:
        self.set_clusters(DEFAULT_CLUSTER)
        completed = self.run_script("status.sh")
        self.assert_succeeded(completed)
        self.assertIn(DEFAULT_CLUSTER, completed.stdout)

    def test_status_fails_when_cluster_is_absent(self) -> None:
        completed = self.run_script("status.sh")
        self.assertNotEqual(completed.returncode, 0)
        self.assertIn(DEFAULT_CLUSTER, completed.stdout + completed.stderr)

    def test_status_fails_when_only_similar_names_exist(self) -> None:
        self.set_clusters("kubepilot-old")
        self.assertNotEqual(self.run_script("status.sh").returncode, 0)

    def test_scripts_fail_clearly_when_kind_is_missing(self) -> None:
        self.remove_kind()
        for name in KIND_SCRIPTS:
            with self.subTest(script=name):
                completed = self.run_script(name)
                self.assertNotEqual(completed.returncode, 0)
                self.assertRegex(completed.stderr, r"\bkind\b")
                # Bash's own error means the script did not check for the dependency.
                self.assertNotRegex(completed.stderr, r"line \d+: kind: ")


class TestMakefile(FakeToolsTestCase):
    """Make targets exist, are documented and do real work."""

    def run_make(self, *args: str) -> subprocess.CompletedProcess[str]:
        """Run make from the repository root with the fake tools."""
        read_required(MAKEFILE)
        make = shutil.which("make")
        if make is None:
            self.fail("make is required to test the Makefile")
        # A command-line variable overrides any name set in a developer's own .env file.
        return self.run_command(
            make, "-C", str(REPO_ROOT), *args, f"KIND_CLUSTER_NAME={DEFAULT_CLUSTER}"
        )

    def test_help_lists_every_required_target(self) -> None:
        completed = self.run_make("help")
        self.assert_succeeded(completed)
        for target in (
            "help",
            "cluster-create",
            "cluster-delete",
            "cluster-status",
            "build",
            "test",
            "lint",
            "dev",
        ):
            with self.subTest(target=target):
                self.assertRegex(completed.stdout, rf"(?m)^\s*{target}\s")

    def test_workflow_targets_have_commands_to_run(self) -> None:
        for target in ("build", "test", "lint", "dev"):
            with self.subTest(target=target):
                completed = self.run_make("--dry-run", target)
                self.assert_succeeded(completed)
                commands = [
                    line
                    for line in completed.stdout.splitlines()
                    if not re.match(r"\s*(make(\[\d+\])?:|echo\b|true\b|:|$)", line)
                ]
                self.assertTrue(commands, f"{target} does nothing")

    def test_cluster_create_creates_the_cluster(self) -> None:
        self.assert_succeeded(self.run_make("cluster-create"))
        self.assertEqual(self.clusters(), [DEFAULT_CLUSTER])

    def test_cluster_delete_deletes_the_cluster(self) -> None:
        self.set_clusters(DEFAULT_CLUSTER)
        self.assert_succeeded(self.run_make("cluster-delete"))
        self.assertEqual(self.clusters(), [])

    def test_cluster_status_reports_existing_cluster(self) -> None:
        self.set_clusters(DEFAULT_CLUSTER)
        completed = self.run_make("cluster-status")
        self.assert_succeeded(completed)
        self.assertIn("get clusters", self.kind_calls())

    def test_cluster_status_propagates_failure_when_cluster_is_absent(self) -> None:
        self.assertNotEqual(self.run_make("cluster-status").returncode, 0)
        self.assertIn("get clusters", self.kind_calls())


if __name__ == "__main__":
    unittest.main()
