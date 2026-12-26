FROM ghcr.io/astral-sh/uv:0.6.6 AS uv

FROM python:3.13.2-slim-bookworm AS builder

COPY --from=uv /uv /uvx /usr/local/bin/

WORKDIR /app

ENV UV_COMPILE_BYTECODE=1 \
    UV_LINK_MODE=copy

COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project

COPY app ./app
RUN uv sync --frozen --no-dev

FROM python:3.13.2-slim-bookworm

RUN groupadd --system --gid 10001 kubepilot \
    && useradd --system --uid 10001 --gid kubepilot --no-create-home kubepilot

WORKDIR /app

COPY --from=builder --chown=10001:10001 /app/.venv /app/.venv
COPY --from=builder --chown=10001:10001 /app/app /app/app

ENV PATH="/app/.venv/bin:${PATH}" \
    PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1

USER 10001:10001

EXPOSE 8082

CMD ["python", "-m", "app.main"]
