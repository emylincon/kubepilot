#!/usr/bin/env python3
"""Tests for the read-only Kubernetes RBAC manifests, run with the standard library only.

The manifest is parsed statically: no Docker daemon, cluster or network is used.

Run from the repository root with:

    python3 -m unittest infrastructure/tests/test_rbac_manifests.py
"""

import re
import unittest
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
RBAC_MANIFEST = REPO_ROOT / "infrastructure/local/manifests/rbac.yaml"

NAMESPACE = "kubepilot"
SERVICE_ACCOUNT = "kubepilot-kubernetes-service"
CLUSTER_ROLE = "kubepilot-kubernetes-service-readonly"
RBAC_API_GROUP = "rbac.authorization.k8s.io"

EXPECTED_API_VERSIONS = {
    "Namespace": "v1",
    "ServiceAccount": "v1",
    "ClusterRole": f"{RBAC_API_GROUP}/v1",
    "ClusterRoleBinding": f"{RBAC_API_GROUP}/v1",
}

# Mirrors the permissions table in docs/development/kubernetes-service.md.
EXPECTED_PERMISSIONS = {
    ("", "pods"): {"list", "watch"},
    ("", "nodes"): {"list", "watch"},
    ("", "events"): {"list", "watch"},
    ("", "namespaces"): {"list"},
    ("", "services"): {"list"},
    ("", "endpoints"): {"get"},
    ("", "pods/log"): {"get"},
    ("apps", "deployments"): {"list", "watch"},
    ("apps", "replicasets"): {"list"},
}
READ_ONLY_VERBS = {"get", "list", "watch"}
RULE_FIELDS = {"apiGroups", "resources", "verbs"}

MAPPING_ENTRY = re.compile(r"([\w./-]+):(?:\s+(.*))?$")


def read_required(path: Path) -> str:
    """Return the text of a required file, failing the test clearly when it is missing."""
    if not path.is_file():
        raise AssertionError(f"required file is missing: {path.relative_to(REPO_ROOT)}")
    return path.read_text(encoding="utf-8")


# --- YAML parsing ---------------------------------------------------------------------------------
#
# The standard library has no YAML parser. This covers the block mappings, block sequences and
# single-line flow sequences that manifests need. Anything else fails the test, because silently
# ignoring syntax could hide a permission from the security checks.


def strip_comments(text: str) -> str:
    """Remove YAML comments."""
    return re.sub(r"(?m)(^|\s)#.*$", "", text)


def parse_scalar(raw: str) -> Any:
    """Parse a plain or quoted string, or a single-line flow sequence."""
    raw = raw.strip()
    if raw.startswith("[") and raw.endswith("]"):
        inner = raw[1:-1].strip().removesuffix(",")
        return [parse_scalar(item) for item in inner.split(",")] if inner else []
    if len(raw) >= 2 and raw[0] in "\"'" and raw[-1] == raw[0]:
        return raw[1:-1]
    if not raw or raw[0] in "\"'[]{}&*!|>%@`":
        raise AssertionError(f"unsupported YAML value: {raw!r}")
    return raw


def parse_node(lines: list[tuple[int, str]]) -> Any:
    """Consume and return the node that starts at the first (indent, content) line."""
    indent, content = lines[0]
    if content.startswith("- "):
        items = []
        while lines and lines[0][0] == indent and lines[0][1].startswith("- "):
            content = lines[0][1]
            rest = content[1:].lstrip()
            # Treat the text after the dash as the first line of a more deeply indented node.
            lines[0] = (indent + len(content) - len(rest), rest)
            items.append(parse_node(lines))
        return items

    if not MAPPING_ENTRY.match(content):
        lines.pop(0)
        return parse_scalar(content)

    mapping: dict[str, Any] = {}
    while lines and lines[0][0] == indent and (entry := MAPPING_ENTRY.match(lines[0][1])):
        lines.pop(0)
        key, value = entry[1], entry[2]
        if key in mapping:
            raise AssertionError(f"duplicate YAML key: {key}")
        if value:
            mapping[key] = parse_scalar(value)
        elif lines and (
            lines[0][0] > indent or (lines[0][0] == indent and lines[0][1].startswith("- "))
        ):
            mapping[key] = parse_node(lines)
        else:
            mapping[key] = None
    return mapping


def parse_documents(text: str) -> list[dict[str, Any]]:
    """Parse every non-empty document in a YAML stream."""
    documents = []
    for block in re.split(r"(?m)^---[ \t]*$", strip_comments(text)):
        lines = [
            (len(line) - len(line.lstrip()), line.strip())
            for line in block.splitlines()
            if line.strip()
        ]
        if not lines:
            continue
        document = parse_node(lines)
        if lines:
            raise AssertionError(f"cannot parse YAML at: {lines[0][1]!r}")
        if not isinstance(document, dict):
            raise AssertionError(f"YAML document is not a mapping: {document!r}")
        documents.append(document)
    return documents


# --- Tests ----------------------------------------------------------------------------------------


class RBACManifestTestCase(unittest.TestCase):
    """Base case that loads the manifest under test."""

    def setUp(self) -> None:
        self.text = read_required(RBAC_MANIFEST)
        self.documents = parse_documents(self.text)

    def document(self, kind: str) -> dict[str, Any]:
        """Return the only document of a kind."""
        matching = [item for item in self.documents if item.get("kind") == kind]
        self.assertEqual(len(matching), 1, f"expected exactly one {kind}")
        return matching[0]

    def rules(self) -> list[dict[str, Any]]:
        """Return the ClusterRole rules, requiring at least one so checks cannot pass vacuously."""
        rules = self.document("ClusterRole").get("rules")
        self.assertIsInstance(rules, list, "ClusterRole has no rules")
        self.assertTrue(rules, "ClusterRole has no rules")
        return rules


class TestRBACManifestStructure(RBACManifestTestCase):
    """The manifest defines the agreed identity and binds it to the read-only role."""

    def test_manifest_contains_no_tabs(self) -> None:
        self.assertNotIn("\t", self.text, "YAML must not contain tabs")

    def test_manifest_defines_exactly_the_expected_objects(self) -> None:
        kinds = [str(item.get("kind")) for item in self.documents]
        self.assertEqual(sorted(kinds), sorted(EXPECTED_API_VERSIONS))

    def test_objects_use_stable_api_versions(self) -> None:
        for kind, api_version in EXPECTED_API_VERSIONS.items():
            with self.subTest(kind=kind):
                self.assertEqual(self.document(kind).get("apiVersion"), api_version)

    def test_namespace_is_defined_before_its_service_account(self) -> None:
        # `kubectl apply -f` creates objects in file order.
        kinds = [item.get("kind") for item in self.documents]
        self.assertIn("Namespace", kinds)
        self.assertIn("ServiceAccount", kinds)
        self.assertLess(kinds.index("Namespace"), kinds.index("ServiceAccount"))

    def test_namespace_has_agreed_name(self) -> None:
        self.assertEqual(self.document("Namespace")["metadata"]["name"], NAMESPACE)

    def test_service_account_has_agreed_name_and_namespace(self) -> None:
        metadata = self.document("ServiceAccount")["metadata"]
        self.assertEqual(metadata.get("name"), SERVICE_ACCOUNT)
        self.assertEqual(metadata.get("namespace"), NAMESPACE)

    def test_cluster_role_has_agreed_name(self) -> None:
        self.assertEqual(self.document("ClusterRole")["metadata"]["name"], CLUSTER_ROLE)

    def test_binding_references_the_read_only_cluster_role(self) -> None:
        binding = self.document("ClusterRoleBinding")
        self.assertEqual(binding["metadata"]["name"], CLUSTER_ROLE)
        self.assertEqual(
            binding.get("roleRef"),
            {"apiGroup": RBAC_API_GROUP, "kind": "ClusterRole", "name": CLUSTER_ROLE},
        )

    def test_binding_grants_access_only_to_the_service_account(self) -> None:
        subjects = self.document("ClusterRoleBinding").get("subjects") or []
        self.assertEqual(
            [(item.get("kind"), item.get("name"), item.get("namespace")) for item in subjects],
            [("ServiceAccount", SERVICE_ACCOUNT, NAMESPACE)],
        )


class TestRBACPermissions(RBACManifestTestCase):
    """The ClusterRole grants the documented read-only permissions and nothing more."""

    def test_cluster_role_grants_exactly_the_documented_permissions(self) -> None:
        granted: dict[tuple[str, str], set[str]] = {}
        for rule in self.rules():
            for group in rule["apiGroups"]:
                for resource in rule["resources"]:
                    granted.setdefault((group, resource), set()).update(rule["verbs"])
        self.assertEqual(granted, EXPECTED_PERMISSIONS)

    def test_rules_only_use_resource_permissions(self) -> None:
        for rule in self.rules():
            with self.subTest(rule=rule):
                self.assertEqual(set(rule), RULE_FIELDS)

    def test_cluster_role_does_not_aggregate_other_roles(self) -> None:
        self.assertNotIn("aggregationRule", self.document("ClusterRole"))

    def test_secrets_are_never_granted(self) -> None:
        for rule in self.rules():
            for resource in rule["resources"]:
                with self.subTest(resource=resource):
                    self.assertNotEqual(resource.split("/")[0].lower(), "secrets")

    def test_rules_contain_no_wildcards(self) -> None:
        for rule in self.rules():
            for name, values in rule.items():
                for value in values:
                    with self.subTest(field=name, value=value):
                        self.assertNotIn("*", value)

    def test_rules_contain_only_read_verbs(self) -> None:
        # An allowlist also rejects escalate, bind and impersonate, not only the write verbs.
        for rule in self.rules():
            with self.subTest(resources=rule["resources"]):
                self.assertEqual(set(rule["verbs"]) - READ_ONLY_VERBS, set())

    def test_cluster_admin_is_never_referenced(self) -> None:
        self.assertNotIn("cluster-admin", strip_comments(self.text))


if __name__ == "__main__":
    unittest.main()
