"""Environment-backed configuration models for the AI service."""

import os
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, field_validator

LogLevel = Literal["debug", "info", "warning", "error"]

_LOG_LEVEL_MAP: dict[str, LogLevel] = {
    "debug": "debug",
    "info": "info",
    "warn": "warning",
    "warning": "warning",
    "error": "error",
}

_ENV_DEFAULTS: dict[str, str] = {
    "AI_SERVICE_HOST": "0.0.0.0",
    "AI_SERVICE_PORT": "8082",
    "APP_ENV": "development",
    "LOG_LEVEL": "info",
}


class Settings(BaseModel):
    """Validated runtime configuration for the AI service."""

    model_config = ConfigDict(frozen=True)

    ai_service_host: str = Field(default="0.0.0.0")
    ai_service_port: int = Field(default=8082, ge=1, le=65535)
    app_env: str = Field(default="development")
    log_level: LogLevel = Field(default="info")

    @field_validator("ai_service_host", "app_env")
    @classmethod
    def _validate_non_blank(cls, value: str) -> str:
        stripped = value.strip()
        if not stripped:
            raise ValueError("must not be blank")
        return stripped


def _read_env(name: str) -> str:
    """Read an environment variable, rejecting explicitly set blank values."""
    if name in os.environ:
        raw = os.environ[name]
        if not raw.strip():
            raise ValueError(f"{name} must not be blank")
        return raw.strip()
    return _ENV_DEFAULTS[name]


def _parse_port(raw: str) -> int:
    """Parse AI_SERVICE_PORT as a strict integer within the valid TCP port range."""
    try:
        port = int(raw)
    except ValueError as err:
        raise ValueError(f"AI_SERVICE_PORT must be an integer, got {raw!r}") from err
    if port < 1 or port > 65535:
        raise ValueError(f"AI_SERVICE_PORT must be between 1 and 65535, got {port}")
    return port


def _parse_log_level(raw: str) -> LogLevel:
    """Normalise and validate LOG_LEVEL."""
    normalised = _LOG_LEVEL_MAP.get(raw.lower())
    if normalised is None:
        allowed = ", ".join(sorted(_LOG_LEVEL_MAP))
        raise ValueError(f"LOG_LEVEL must be one of {allowed}, got {raw!r}")
    return normalised


def load_settings() -> Settings:
    """Load and validate AI service settings from environment variables.

    Raises:
        ValueError: If any configured environment variable is blank or invalid.
    """
    host = _read_env("AI_SERVICE_HOST")
    port = _parse_port(_read_env("AI_SERVICE_PORT"))
    app_env = _read_env("APP_ENV")
    log_level = _parse_log_level(_read_env("LOG_LEVEL"))

    return Settings(
        ai_service_host=host,
        ai_service_port=port,
        app_env=app_env,
        log_level=log_level,
    )
