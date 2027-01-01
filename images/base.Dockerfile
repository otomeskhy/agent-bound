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
# Claude Code runs xclip to paste an image. This one asks agent-bound on the Mac,
# which only ever gives images.
COPY --chmod=755 <<'EOF' /usr/local/bin/xclip
#!/bin/sh
[ -n "$AGENT_BOUND_CLIPBOARD" ] || exit 1
image() { curl -fs --noproxy '*' --max-time 30 "$AGENT_BOUND_CLIPBOARD"; }
case " $* " in
  *" -o "*" TARGETS "*) image > /dev/null && echo image/png || exit 1 ;;
  *" -o "*" image/png "*) image || exit 1 ;;
  *) exit 1 ;;
esac
EOF
ENV LANG=C.UTF-8
USER agent
