ARG PARENT=agent-bound/base
FROM ${PARENT}
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
USER root
RUN curl -fsSL https://antigravity.google/cli/install.sh | bash -s -- --dir /usr/local/bin
ENV AGY_CLI_DISABLE_AUTO_UPDATE=true
USER agent
ENTRYPOINT ["agy", "--dangerously-skip-permissions"]
