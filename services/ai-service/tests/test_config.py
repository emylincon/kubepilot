"""Tests for loading and validating environment configuration."""

import pytest

from app.config import load_settings

ENV_VARS = ("AI_SERVICE_HOST", "AI_SERVICE_PORT", "APP_ENV", "LOG_LEVEL")


@pytest.fixture(autouse=True)
def clean_environment(monkeypatch: pytest.MonkeyPatch) -> None:
    """Remove service variables so the developer's shell cannot affect results."""
    for name in ENV_VARS:
        monkeypatch.delenv(name, raising=False)


def test_unset_environment_uses_defaults() -> None:
    settings = load_settings()

    assert settings.ai_service_host == "0.0.0.0"
    assert settings.ai_service_port == 8082
    assert settings.app_env == "development"
    assert settings.log_level == "info"


def test_environment_values_override_defaults(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("AI_SERVICE_HOST", "127.0.0.1")
    monkeypatch.setenv("AI_SERVICE_PORT", "9090")
    monkeypatch.setenv("APP_ENV", "production")
    monkeypatch.setenv("LOG_LEVEL", "debug")

    settings = load_settings()

    assert settings.ai_service_host == "127.0.0.1"
    assert settings.ai_service_port == 9090
    assert settings.app_env == "production"
    assert settings.log_level == "debug"


@pytest.mark.parametrize(("value", "expected"), [("1", 1), ("65535", 65535)])
def test_port_range_limits_are_accepted(
    monkeypatch: pytest.MonkeyPatch, value: str, expected: int
) -> None:
    monkeypatch.setenv("AI_SERVICE_PORT", value)

    assert load_settings().ai_service_port == expected


@pytest.mark.parametrize(
    ("value", "expected"),
    [
        ("debug", "debug"),
        ("DEBUG", "debug"),
        ("Info", "info"),
        ("eRRoR", "error"),
    ],
)
def test_log_level_is_normalised_to_lowercase(
    monkeypatch: pytest.MonkeyPatch, value: str, expected: str
) -> None:
    monkeypatch.setenv("LOG_LEVEL", value)

    assert load_settings().log_level == expected


@pytest.mark.parametrize("value", ["warn", "WARN", "warning", "Warning"])
def test_both_warning_spellings_are_accepted(monkeypatch: pytest.MonkeyPatch, value: str) -> None:
    monkeypatch.setenv("LOG_LEVEL", value)

    # The requirements do not say whether one spelling is canonical, so either is allowed.
    assert load_settings().log_level in {"warn", "warning"}


@pytest.mark.parametrize("name", ENV_VARS)
@pytest.mark.parametrize("value", ["", "   "], ids=["empty", "whitespace"])
def test_blank_value_is_rejected(monkeypatch: pytest.MonkeyPatch, name: str, value: str) -> None:
    monkeypatch.setenv(name, value)

    with pytest.raises(ValueError, match=f"(?i){name}"):
        load_settings()


@pytest.mark.parametrize("value", ["0", "-1", "65536", "abc", "8082.5"])
def test_invalid_port_is_rejected(monkeypatch: pytest.MonkeyPatch, value: str) -> None:
    monkeypatch.setenv("AI_SERVICE_PORT", value)

    with pytest.raises(ValueError, match="(?i)AI_SERVICE_PORT"):
        load_settings()


@pytest.mark.parametrize("value", ["verbose", "trace", "10"])
def test_unsupported_log_level_is_rejected(monkeypatch: pytest.MonkeyPatch, value: str) -> None:
    monkeypatch.setenv("LOG_LEVEL", value)

    with pytest.raises(ValueError, match="(?i)LOG_LEVEL"):
        load_settings()
