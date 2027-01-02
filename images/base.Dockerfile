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
image() { [ "$AGENT_BOUND_CLIPBOARD" ] && curl -fs --noproxy '*' --max-time 30 "$AGENT_BOUND_CLIPBOARD"; }
out= target=
while [ $# -gt 0 ]; do
  case "$1" in
    -o | -out) out=yes ;;
    -t | -target) target=$2; shift ;;
  esac
  shift
done
[ "$out" ] || exit 1 # copying
case "$target" in
  TARGETS) image > /dev/null && echo image/png && exit ;;
  image/png) image && exit ;;
esac
echo "Error: target ${target:-STRING} not available" >&2 # as the real one says
exit 1
EOF
ENV LANG=C.UTF-8
USER agent
