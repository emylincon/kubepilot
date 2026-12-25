"""Health and readiness routes for the AI service."""

from datetime import UTC, datetime

from fastapi import APIRouter, Request, status
from fastapi.responses import JSONResponse

from app.models import ErrorDetail, ErrorResponse, HealthResponse, ReadinessResponse

SERVICE_NAME = "ai-service"

router = APIRouter(prefix="/api/v1", tags=["health"])


def _utc_timestamp() -> str:
    """Return the current UTC time formatted as RFC 3339."""
    return datetime.now(UTC).isoformat().replace("+00:00", "Z")


@router.get("/health", response_model=HealthResponse)
async def get_health() -> HealthResponse:
    """Report whether the AI service process is alive."""
    return HealthResponse(
        status="ok",
        service=SERVICE_NAME,
        timestamp=_utc_timestamp(),
    )


@router.get(
    "/ready",
    response_model=ReadinessResponse,
    responses={status.HTTP_503_SERVICE_UNAVAILABLE: {"model": ErrorResponse}},
)
async def get_readiness(request: Request) -> ReadinessResponse | JSONResponse:
    """Report whether the AI service is ready to accept traffic."""
    is_ready = bool(getattr(request.app.state, "is_ready", False))
    if not is_ready:
        request_id = str(getattr(request.state, "request_id", ""))
        payload = ErrorResponse(
            error=ErrorDetail(
                code="service_unavailable",
                message="Service is not ready to accept traffic.",
                request_id=request_id,
            )
        )
        return JSONResponse(
            status_code=status.HTTP_503_SERVICE_UNAVAILABLE,
            content=payload.model_dump(),
        )

    return ReadinessResponse(
        status="ready",
        service=SERVICE_NAME,
        timestamp=_utc_timestamp(),
    )
