# =============================================================
# Stage 1 - Build the maintained Watchtower fork from an immutable commit
# =============================================================
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder

ARG WATCHTOWER_VERSION=v1.25.0
ARG WATCHTOWER_COMMIT=5dedd4170f98e98ca0a0ecd08af9a721aa83a4e3

RUN apk add --no-cache ca-certificates git

WORKDIR /src
RUN git clone --branch "${WATCHTOWER_VERSION}" --depth 1 \
        https://github.com/nicholas-fedor/watchtower.git . \
    && test "$(git rev-parse HEAD)" = "${WATCHTOWER_COMMIT}" \
    && test "$(git describe --tags --exact-match)" = "${WATCHTOWER_VERSION}" \
    && go mod verify

# Manual update policy and guarded Compose recovery after a failed rollback.
COPY watchtower/overlay/ ./
COPY watchtower/*.patch /tmp/
RUN git apply --check /tmp/manual-update.patch \
    && git apply /tmp/manual-update.patch /tmp/compose-recovery.patch \
    && gofmt -w internal/update/restart/compose_recovery*.go internal/api/routes/manual_update.go internal/api/routes/manual_update_test.go \
        internal/settings/config/update/manual_update.go internal/settings/config/update/update.go \
        internal/container/manual_update_test.go internal/container/metadata.go internal/container/client/client.go \
    && CGO_ENABLED=0 go test ./internal/update/restart ./internal/api/routes ./internal/container ./internal/container/client ./internal/settings/config/update \
    && CGO_ENABLED=0 go build \
        -trimpath \
        -buildvcs=false \
        -ldflags="-s -w -X github.com/nicholas-fedor/watchtower/internal/meta.Version=${WATCHTOWER_VERSION}" \
        -o /watchtower .

# =============================================================
# Stage 2 - Final image: Python + Watchtower + Dashboard
# =============================================================
FROM python:3.15.3-alpine@sha256:f45f653bdb4fe612ace86462b88f185fbcd54d2a000bff80be87fc09e1605732

RUN apk add --no-cache ca-certificates tzdata

# Watchtower binary
COPY --from=builder /watchtower /usr/local/bin/watchtower
RUN chmod +x /usr/local/bin/watchtower

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PIP_NO_CACHE_DIR=1

# Dashboard dependencies
WORKDIR /app
COPY dashboard/requirements.txt ./requirements.txt
RUN pip install --require-hashes -r requirements.txt

# Dashboard code - copy each file explicitly
COPY dashboard/app.py ./app.py
COPY dashboard/docker_helpers.py ./docker_helpers.py
COPY dashboard/nextcloud_hooks.py ./nextcloud_hooks.py
COPY dashboard/nextcloud_post_update.py ./nextcloud_post_update.py
COPY dashboard/settings.py ./settings.py
COPY dashboard/watchtower_api.py ./watchtower_api.py
COPY dashboard/templates/ ./templates/

# Supervisor and entrypoint configs
COPY supervisord.conf /etc/supervisor/conf.d/supervisord.conf
COPY start_watchtower.py /usr/local/bin/start_watchtower.py
RUN chmod +x /usr/local/bin/start_watchtower.py

LABEL org.opencontainers.image.source="https://github.com/Turiko313/DOCKER-watchtower" \
      org.opencontainers.image.description="Maintained Watchtower fork + secured dashboard" \
      org.opencontainers.image.version="1.5.5"

EXPOSE 5000

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD supervisorctl -c /etc/supervisor/conf.d/supervisord.conf status watchtower | grep -q RUNNING \
        && supervisorctl -c /etc/supervisor/conf.d/supervisord.conf status dashboard | grep -q RUNNING \
        && supervisorctl -c /etc/supervisor/conf.d/supervisord.conf status nextcloud-post-update | grep -q RUNNING \
        || exit 1

CMD ["supervisord", "-c", "/etc/supervisor/conf.d/supervisord.conf"]
