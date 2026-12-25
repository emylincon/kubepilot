"""Tests for health, readiness, request correlation and the shared error format."""

import re
from collections.abc import Iterator
from datetime import UTC, datetime, timedelta
from uuid import UUID

import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient
from httpx2 import Response

from app.config import Settings, load_settings
from app.main import create_app

HEALTH_PATH = "/api/v1/health"
READY_PATH = "/api/v1/ready"
REQUEST_ID_HEADER = "X-Request-ID"
ENV_VARS = ("AI_SERVICE_HOST", "AI_SERVICE_PORT", "APP_ENV", "LOG_LEVEL")
RFC3339_UTC = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|\+00:00)")


@pytest.fixture
def settings(monkeypatch: pytest.MonkeyPatch) -> Settings:
    """Return default settings, independent of the developer's shell."""
    for name in ENV_VARS:
        monkeypatch.delenv(name, raising=False)
    return load_settings()


@pytest.fixture
def app(settings: Settings) -> FastAPI:
    """Return an application whose lifespan has not started."""
    return create_app(settings)


@pytest.fixture
def client(app: FastAPI) -> Iterator[TestClient]:
    """Return a client for an application that has completed startup."""
    with TestClient(app) as started_client:
        yield started_client


def assert_error(response: Response, status: int, code: str) -> None:
    """Assert that a response uses the shared error envelope and correlates its request ID."""
    assert response.status_code == status
    assert response.headers["content-type"].startswith("application/json")
    body = response.json()
    assert set(body) == {"error"}
    assert set(body["error"]) == {"code", "message", "request_id"}
    assert body["error"]["code"] == code
    assert isinstance(body["error"]["message"], str)
    assert body["error"]["message"].strip()
    assert body["error"]["request_id"] == response.headers[REQUEST_ID_HEADER]


@pytest.mark.parametrize(("path", "status"), [(HEALTH_PATH, "ok"), (READY_PATH, "ready")])
def test_started_service_reports_status(client: TestClient, path: str, status: str) -> None:
    # Timestamps may be truncated to whole seconds.
    earliest = datetime.now(UTC).replace(microsecond=0)
    response = client.get(path)
    latest = datetime.now(UTC)

    assert response.status_code == 200
    assert response.headers["content-type"].startswith("application/json")
    body = response.json()
    assert set(body) == {"status", "service", "timestamp"}
    assert body["status"] == status
    assert body["service"] == "ai-service"
    assert RFC3339_UTC.fullmatch(body["timestamp"])
    timestamp = datetime.fromisoformat(body["timestamp"])
    assert timestamp.utcoffset() == timedelta(0)
    assert earliest <= timestamp <= latest


def test_ready_returns_unavailable_before_startup(app: FastAPI) -> None:
    # Without a context manager, TestClient does not run the lifespan.
    response = TestClient(app).get(READY_PATH)

    assert_error(response, 503, "service_unavailable")


def test_ready_returns_unavailable_after_shutdown(app: FastAPI) -> None:
    with TestClient(app) as started_client:
        assert started_client.get(READY_PATH).status_code == 200

    response = TestClient(app).get(READY_PATH)

    assert_error(response, 503, "service_unavailable")


def test_health_reports_alive_when_not_ready(app: FastAPI) -> None:
    response = TestClient(app).get(HEALTH_PATH)

    assert response.status_code == 200
    assert response.json()["status"] == "ok"


def test_readiness_is_independent_between_applications(settings: Settings) -> None:
    with TestClient(create_app(settings)) as started_client:
        other_response = TestClient(create_app(settings)).get(READY_PATH)

        assert started_client.get(READY_PATH).status_code == 200
        assert_error(other_response, 503, "service_unavailable")


@pytest.mark.parametrize("request_id", ["a", "req-12345", "A.b_c-1", "a" * 128])
def test_valid_request_id_is_echoed(client: TestClient, request_id: str) -> None:
    response = client.get(HEALTH_PATH, headers={REQUEST_ID_HEADER: request_id})

    assert response.status_code == 200
    assert response.headers[REQUEST_ID_HEADER] == request_id


def test_missing_request_id_is_generated_per_request(client: TestClient) -> None:
    first = client.get(HEALTH_PATH).headers[REQUEST_ID_HEADER]
    second = client.get(HEALTH_PATH).headers[REQUEST_ID_HEADER]

    assert str(UUID(first)) == first
    assert str(UUID(second)) == second
    assert first != second


@pytest.mark.parametrize(
    "request_id",
    ["", "a" * 129, "abc def", "abc\ndef", "abc\n", 'abc"def', "réq"],
    ids=["empty", "too_long", "space", "newline", "trailing_newline", "quote", "non_ascii"],
)
def test_invalid_request_id_is_replaced(client: TestClient, request_id: str) -> None:
    # Bytes bypass the client's own ASCII check so the service sees the invalid value.
    headers = [(REQUEST_ID_HEADER.encode(), request_id.encode())]

    response = client.get(HEALTH_PATH, headers=headers)

    assert response.status_code == 200
    replacement = response.headers[REQUEST_ID_HEADER]
    assert str(UUID(replacement)) == replacement


@pytest.mark.parametrize("path", ["/", "/api/v1/unknown", "/health", "/ready"])
def test_unknown_path_returns_not_found_error(client: TestClient, path: str) -> None:
    assert_error(client.get(path), 404, "not_found")


@pytest.mark.parametrize("path", [HEALTH_PATH, READY_PATH])
@pytest.mark.parametrize("method", ["POST", "PUT", "PATCH", "DELETE"])
def test_unsupported_method_returns_error(client: TestClient, method: str, path: str) -> None:
    response = client.request(method, path)

    assert_error(response, 405, "method_not_allowed")
    assert "GET" in response.headers["allow"]


@pytest.mark.parametrize(
    ("method", "path", "status", "code"),
    [
        ("GET", "/api/v1/unknown", 404, "not_found"),
        ("POST", HEALTH_PATH, 405, "method_not_allowed"),
        ("GET", READY_PATH, 503, "service_unavailable"),
    ],
)
def test_error_uses_supplied_request_id(
    app: FastAPI, method: str, path: str, status: int, code: str
) -> None:
    response = TestClient(app).request(method, path, headers={REQUEST_ID_HEADER: "req-12345"})

    assert_error(response, status, code)
    assert response.headers[REQUEST_ID_HEADER] == "req-12345"


@pytest.mark.usefixtures("settings")
def test_invalid_environment_prevents_startup(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("AI_SERVICE_PORT", "abc")

    with pytest.raises(ValueError, match="(?i)AI_SERVICE_PORT"), TestClient(create_app()):
        pass


def test_supplied_settings_take_precedence_over_environment(
    settings: Settings, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setenv("AI_SERVICE_PORT", "abc")

    with TestClient(create_app(settings)) as started_client:
        assert started_client.get(READY_PATH).status_code == 200
