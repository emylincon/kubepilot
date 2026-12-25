"""Tests for structured JSON logging, request log levels and unhandled 500 errors."""

import json
import logging

import pytest
from fastapi.testclient import TestClient

from app.config import Settings
from app.main import REQUEST_ID_HEADER, _JsonFormatter, create_app


def test_json_formatter_escapes_quotes_and_newlines() -> None:
    formatter = _JsonFormatter()
    record = logging.LogRecord(
        name="kubepilot.ai_service",
        level=logging.INFO,
        pathname=__file__,
        lineno=1,
        msg='bad "input"\nforged line',
        args=(),
        exc_info=None,
    )
    record.request_id = "req-123"

    rendered = formatter.format(record)

    assert "\n" not in rendered
    parsed = json.loads(rendered)
    assert parsed["service"] == "ai-service"
    assert parsed["level"] == "info"
    assert parsed["request_id"] == "req-123"
    assert parsed["message"] == 'bad "input"\nforged line'


def test_successful_probes_log_at_debug_with_request_fields(
    caplog: pytest.LogCaptureFixture,
) -> None:
    app = create_app(Settings())

    with (
        caplog.at_level(logging.DEBUG, logger="kubepilot.ai_service"),
        TestClient(app) as client,
    ):
        response = client.get("/api/v1/health", headers={REQUEST_ID_HEADER: "probe-1"})

    assert response.status_code == 200
    request_records = [r for r in caplog.records if r.getMessage() == "http_request"]
    assert len(request_records) == 1
    record = request_records[0]
    assert record.levelno == logging.DEBUG
    assert getattr(record, "request_id", None) == "probe-1"
    assert getattr(record, "method", None) == "GET"
    assert getattr(record, "path", None) == "/api/v1/health"
    assert getattr(record, "status_code", None) == 200
    assert isinstance(getattr(record, "duration_ms", None), float)


def test_failed_readiness_probe_logs_at_info(caplog: pytest.LogCaptureFixture) -> None:
    app = create_app(Settings())

    with caplog.at_level(logging.DEBUG, logger="kubepilot.ai_service"):
        response = TestClient(app).get("/api/v1/ready", headers={REQUEST_ID_HEADER: "probe-503"})

    assert response.status_code == 503
    request_records = [r for r in caplog.records if r.getMessage() == "http_request"]
    assert len(request_records) == 1
    assert request_records[0].levelno == logging.INFO
    assert getattr(request_records[0], "status_code", None) == 503


def test_unhandled_exception_returns_safe_envelope_and_logs_request_id(
    caplog: pytest.LogCaptureFixture,
) -> None:
    app = create_app(Settings())

    @app.get("/api/v1/boom")
    async def boom() -> dict[str, str]:
        raise RuntimeError("secret internal failure")

    with (
        caplog.at_level(logging.DEBUG, logger="kubepilot.ai_service"),
        TestClient(app, raise_server_exceptions=False) as client,
    ):
        response = client.get("/api/v1/boom", headers={REQUEST_ID_HEADER: "err-500"})

    assert response.status_code == 500
    assert response.headers[REQUEST_ID_HEADER] == "err-500"
    body = response.json()
    assert body == {
        "error": {
            "code": "internal_error",
            "message": "An internal error occurred.",
            "request_id": "err-500",
        }
    }
    assert "secret internal failure" not in response.text

    error_records = [r for r in caplog.records if r.getMessage() == "unhandled_exception"]
    assert len(error_records) == 1
    assert getattr(error_records[0], "request_id", None) == "err-500"

    request_records = [r for r in caplog.records if r.getMessage() == "http_request"]
    assert len(request_records) == 1
    assert getattr(request_records[0], "status_code", None) == 500
    assert getattr(request_records[0], "request_id", None) == "err-500"
