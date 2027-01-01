ARG PARENT=agent-bound/base
FROM ${PARENT}
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
USER root
# Anthropic's apt repository: https://code.claude.com/docs/en/setup
RUN apt-get update \
 && apt-get install -y --no-install-recommends gnupg \
 && curl -fsSL https://downloads.claude.ai/keys/claude-code.asc -o /etc/apt/keyrings/claude-code.asc \
 && gpg --show-keys --with-colons /etc/apt/keyrings/claude-code.asc | grep -q '^fpr:.*:31DDDE24DDFAB679F42D7BD2BAA929FF1A7ECACE:' \
 && echo 'deb [signed-by=/etc/apt/keyrings/claude-code.asc] https://downloads.claude.ai/claude-code/apt/latest latest main' > /etc/apt/sources.list.d/claude-code.list \
 && apt-get update \
 && apt-get install -y --no-install-recommends claude-code \
 && apt-get purge -y --auto-remove gnupg \
 && rm -rf /var/lib/apt/lists/* /root/.gnupg
ENV DISABLE_AUTOUPDATER=1
USER agent
ENTRYPOINT ["claude", "--dangerously-skip-permissions"]
