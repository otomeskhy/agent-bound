# agent-bound

> Coding agents are helpful, and sometimes they help themselves to files you never mentioned. agent-bound gives them one project folder and nothing else from your computer.

Runs a coding agent on a project folder inside a Docker container. The agent works without permission prompts, and can only see that project, not the rest of your Mac.

Agents: Claude Code (`claude`) and Antigravity (`agy`). Flavours: `base`, `node` and `go`.

## Install

You need macOS, Docker Desktop and Go 1.24 or newer.

```
go install github.com/otomeskhy/agent-bound@latest
```

Or run `go install .` in a clone of this repo. Either way, this puts `agent-bound` in `~/go/bin`, which must be on your PATH. If `agent-bound` is not found, add it:

```
echo 'export PATH="$HOME/go/bin:$PATH"' >> ~/.zshrc    # then open a new terminal
```

## Use

```
agent-bound                                          # current folder; asks for flavour and agent
agent-bound ~/code/shop --flavour node --agent claude
agent-bound --flavour node --agent claude -- -c    # continue the last conversation; everything after -- goes to the agent
agent-bound --flavour node --agent claude --rebuild        # update the agent and tools
```

Without a terminal, for example in a script, give both flags and use the agent's own one-shot mode: `-- -p "question"`.

The first run builds the image. You sign in to an agent once per project.

## What is kept

The container is deleted when the agent exits. Two things stay: your project folder, and a Docker volume with that agent's login, settings and history for that project. Tools the agent installs with `npm install -g`, `pnpm add -g` or `go install` are kept in the volume too. Volumes are never shared between projects or agents. Your Mac's own `~/.claude` is not used.

```
docker volume ls --filter name=agent-bound-    # list them
docker volume rm <name>                        # forget one: login and history are gone
```

Moving or renaming a project starts a new volume. The old one stays until you remove it.

## Add a flavour or agent

In a clone of this repo, add one file and run `go install .` again:

- `images/flavours/<name>.Dockerfile` starts from `agent-bound/base`.
- `images/agents/<name>.Dockerfile` starts from the `PARENT` build argument and sets `ENTRYPOINT` to the agent's start command.

Copy an existing one. Install as `root` and outside `/home/agent`, which the volume covers, and end with `USER agent`. To install an agent with npm, use `npm install -g --prefix /usr/local`: the `node` flavour otherwise installs into the volume. Files from this repo cannot be copied into an image.

## Limits

agent-bound protects your Mac from an agent's mistakes. It is not built to contain deliberately malicious code.

- Changes to the project are real. The agent can alter git hooks or scripts that you later run on your Mac.
- The agent has full internet access. It can reach services on your Mac, including local databases that need no password, and Docker itself if you switched on its TCP port. It can read its own login and any secrets in the project.
- Running on a folder that contains several projects gives the agent the files of all of them.
- Two runs of the same agent on the same project share history and login. Different agents on the same project share only the project files.
- It refuses your home folder, `~/Library` and hidden folders in your home, such as `~/.ssh`.
- The agent can commit, using your git name and email, but has no SSH keys. Push from your Mac.
- Ports are not published, so you cannot open a dev server from the container in your browser.
- Dependencies with native binaries, such as some in `node_modules`, differ between macOS and Linux. You may need to reinstall them when switching.
- Git worktrees whose main repository is outside the project folder do not work.

## License

[MIT](LICENSE)
