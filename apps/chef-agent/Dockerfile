FROM ghcr.io/astral-sh/uv:0.12.5@sha256:e85be844203885286c60ffad8a858d48afb6c5a5c237ca0e67f12e74b8f174b1 AS uv
FROM ghcr.io/tesserix/base-python-adk-3.14:20261219@sha256:42011db2802a166f2a05a297977e73b0cd5fff329882aa9735a925a8f6cab2db AS base
USER root
WORKDIR /app
FROM base AS build
# Build Pillow from the upstream ImageMath fix until a patched wheel ships.
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential libjpeg-dev libwebp-dev zlib1g-dev
COPY --from=uv /uv /bin/uv
ENV UV_PROJECT_ENVIRONMENT=/opt/adk-venv UV_PYTHON_DOWNLOADS=never
COPY pyproject.toml uv.lock ./
# The company image provides the private ADK. Never embed a GitHub credential.
RUN uv sync --frozen --no-dev --inexact --no-install-package tesserix-adk \
 && /opt/adk-venv/bin/python -c "from importlib.metadata import version; assert version('tesserix-adk') == '0.54.1'"
FROM base
RUN apt-get update && apt-get install -y --no-install-recommends \
    libjpeg62-turbo libwebp7 libwebpmux3 libwebpdemux2 zlib1g \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /opt/adk-venv /opt/adk-venv
# Neither package manager is needed at runtime. Drop pip's vendored build tooling.
RUN /opt/adk-venv/bin/python -m pip uninstall -y pip \
 && /usr/local/bin/python -m pip uninstall -y pip
COPY src ./src
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/opt/adk-venv/bin/uvicorn", "chef_agent.main:create_app", "--app-dir", "src", "--factory", "--host", "0.0.0.0", "--port", "8080", "--no-access-log"]
