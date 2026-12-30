FROM node:lts-trixie-slim AS node

FROM agent-bound/base
USER root
RUN apt-get update \
 && apt-get install -y --no-install-recommends libatomic1 libstdc++6 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/include/node /usr/local/include/node
COPY --from=node /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
 && npm install -g pnpm
# From here on, global installs go to the home volume. Its folders come last on
# the PATH, so they cannot replace the agent or the tools above. Not ~/.local, which
# Debian's ~/.profile puts first.
ENV NPM_CONFIG_PREFIX=/home/agent/.npm-global \
    PNPM_HOME=/home/agent/.local/share/pnpm
ENV PATH=$PATH:/home/agent/.npm-global/bin:/home/agent/.local/share/pnpm/bin
USER agent
