"""Shared HTTP response schemas."""

from typing import Literal

from pydantic import BaseModel


class HealthResponse(BaseModel):
    """Response payload for liveness probes."""

    status: Literal["ok"]
    service: str
    timestamp: str


class ReadinessResponse(BaseModel):
    """Response payload for readiness probes."""

    status: Literal["ready"]
    service: str
    timestamp: str


class ErrorDetail(BaseModel):
    """Machine-readable error detail."""

    code: str
    message: str
    request_id: str


class ErrorResponse(BaseModel):
    """Standard error response envelope shared across endpoints."""

    error: ErrorDetail
