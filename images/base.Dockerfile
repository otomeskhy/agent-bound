FROM debian:trixie-slim
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN apt-get update \
 && apt-get install -y --no-install-recommends bash ca-certificates curl git jq ripgrep \
 && rm -rf /var/lib/apt/lists/*
RUN useradd --create-home --uid 1000 --shell /bin/bash agent \
 && git config --system safe.directory '*'
# Login shells must keep the PATH set by the images, so drop Debian's own.
RUN sed -i '/^if \[ "$(id -u)" -eq 0 \]/,/^export PATH/d' /etc/profile \
 && ! grep -E '^[[:space:]]*(export[[:space:]]+)?PATH=' /etc/profile
ENV LANG=C.UTF-8
USER agent
