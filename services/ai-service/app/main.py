"""FastAPI application factory and entrypoint for the KubePilot AI service."""

import json
import logging
import re
import sys
import time
from collections.abc import AsyncIterator, Awaitable, Callable
from contextlib import asynccontextmanager
from datetime import UTC, datetime
from uuid import uuid4

import uvicorn
from fastapi import FastAPI, Request, Response, status
from fastapi.responses import JSONResponse
from starlette.exceptions import HTTPException as StarletteHTTPException

from app.api.health import SERVICE_NAME
from app.api.health import router as health_router
from app.config import Settings, load_settings
from app.models import ErrorDetail, ErrorResponse

REQUEST_ID_HEADER = "X-Request-ID"
_REQUEST_ID_PATTERN = re.compile(r"^[A-Za-z0-9._-]{1,128}$")
_PROBE_PATHS = frozenset({"/api/v1/health", "/api/v1/ready"})
_GRACEFUL_SHUTDOWN_TIMEOUT_SECONDS = 20

_HTTP_ERROR_CODES: dict[int, tuple[str, str]] = {
    status.HTTP_404_NOT_FOUND: ("not_found", "The requested resource was not found."),
    status.HTTP_405_METHOD_NOT_ALLOWED: (
        "method_not_allowed",
        "The request method is not allowed for this resource.",
    ),
}

_logger = logging.getLogger("kubepilot.ai_service")


class _JsonFormatter(logging.Formatter):
    """Render log records as single-line JSON with safe escaping."""

    def format(self, record: logging.LogRecord) -> str:
        payload: dict[str, object] = {
            "time": datetime.fromtimestamp(record.created, tz=UTC)
            .isoformat()
            .replace("+00:00", "Z"),
            "level": record.levelname.lower(),
            "service": SERVICE_NAME,
            "logger": record.name,
            "message": record.getMessage(),
        }
        for field in ("request_id", "method", "path", "status_code", "duration_ms"):
            value = getattr(record, field, None)
            if value is not None:
                payload[field] = value
        if record.exc_info:
            payload["exception"] = self.formatException(record.exc_info)
        return json.dumps(payload, ensure_ascii=True)


def _resolve_request_id(header_value: str | None) -> str:
    """Return a validated request ID or generate a new UUID."""
    if header_value is not None and _REQUEST_ID_PATTERN.fullmatch(header_value):
        return header_value
    return str(uuid4())


def _configure_logging(level_name: str) -> None:
    """Configure structured JSON logging on stdout for the AI service."""
    level = getattr(logging, level_name.upper(), logging.INFO)
    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(_JsonFormatter())
    root = logging.getLogger()
    root.handlers.clear()
    root.addHandler(handler)
    root.setLevel(level)


def create_app(settings: Settings | None = None) -> FastAPI:
    """Create and configure the FastAPI application instance.

    Args:
        settings: Optional pre-loaded settings. When omitted, settings are loaded and
            validated from environment variables.
    """
    resolved_settings = settings if settings is not None else load_settings()

    @asynccontextmanager
    async def lifespan(application: FastAPI) -> AsyncIterator[None]:
        application.state.is_ready = True
        try:
            yield
        finally:
            application.state.is_ready = False

    application = FastAPI(
        title="KubePilot AI Service",
        version="0.1.0",
        lifespan=lifespan,
    )
    application.state.settings = resolved_settings
    application.state.is_ready = False

    @application.middleware("http")
    async def request_id_middleware(
        request: Request,
        call_next: Callable[[Request], Awaitable[Response]],
    ) -> Response:
        request_id = _resolve_request_id(request.headers.get(REQUEST_ID_HEADER))
        request.state.request_id = request_id
        started = time.perf_counter()
        try:
            response = await call_next(request)
        except Exception as exc:
            _logger.exception(
                "unhandled_exception",
                exc_info=exc,
                extra={
                    "request_id": request_id,
                    "method": request.method,
                    "path": request.url.path,
                },
            )
            payload = ErrorResponse(
                error=ErrorDetail(
                    code="internal_error",
                    message="An internal error occurred.",
                    request_id=request_id,
                )
            )
            response = JSONResponse(
                status_code=status.HTTP_500_INTERNAL_SERVER_ERROR,
                content=payload.model_dump(),
            )
        duration_ms = round((time.perf_counter() - started) * 1000, 2)
        response.headers[REQUEST_ID_HEADER] = request_id

        is_successful_probe = (
            request.url.path in _PROBE_PATHS and response.status_code < status.HTTP_400_BAD_REQUEST
        )
        log_level = logging.DEBUG if is_successful_probe else logging.INFO
        _logger.log(
            log_level,
            "http_request",
            extra={
                "request_id": request_id,
                "method": request.method,
                "path": request.url.path,
                "status_code": response.status_code,
                "duration_ms": duration_ms,
            },
        )
        return response

    @application.exception_handler(StarletteHTTPException)
    async def http_exception_handler(
        request: Request,
        exc: StarletteHTTPException,
    ) -> JSONResponse:
        request_id = str(getattr(request.state, "request_id", _resolve_request_id(None)))
        code, default_message = _HTTP_ERROR_CODES.get(
            exc.status_code,
            ("http_error", "The request could not be processed."),
        )
        payload = ErrorResponse(
            error=ErrorDetail(
                code=code,
                message=default_message,
                request_id=request_id,
            )
        )
        headers: dict[str, str] = {REQUEST_ID_HEADER: request_id}
        if exc.headers:
            for key, value in exc.headers.items():
                headers[key] = value
        return JSONResponse(
            status_code=exc.status_code,
            content=payload.model_dump(),
            headers=headers,
        )

    @application.exception_handler(Exception)
    async def unhandled_exception_handler(
        request: Request,
        exc: Exception,
    ) -> JSONResponse:
        request_id = str(getattr(request.state, "request_id", _resolve_request_id(None)))
        _logger.exception(
            "unhandled_exception",
            exc_info=exc,
            extra={
                "request_id": request_id,
                "method": request.method,
                "path": request.url.path,
            },
        )
        payload = ErrorResponse(
            error=ErrorDetail(
                code="internal_error",
                message="An internal error occurred.",
                request_id=request_id,
            )
        )
        return JSONResponse(
            status_code=status.HTTP_500_INTERNAL_SERVER_ERROR,
            content=payload.model_dump(),
            headers={REQUEST_ID_HEADER: request_id},
        )

    application.include_router(health_router)
    return application


def main() -> None:
    """Run the AI service using Uvicorn."""
    settings = load_settings()
    _configure_logging(settings.log_level)
    uvicorn.run(
        create_app(settings),
        host=settings.ai_service_host,
        port=settings.ai_service_port,
        log_level=settings.log_level,
        log_config=None,
        access_log=False,
        timeout_graceful_shutdown=_GRACEFUL_SHUTDOWN_TIMEOUT_SECONDS,
    )


if __name__ == "__main__":
    main()
