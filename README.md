# agent-bound

> Coding agents are helpful, and sometimes they help themselves to files you never mentioned. agent-bound gives them one project folder and nothing else from your computer.

Runs a coding agent on a project folder inside a Docker container. The agent works without permission prompts, and can only see that project, not the rest of your Mac.

Agents: Claude Code (`claude`) and Antigravity (`agy`). Flavours: `base`, `node`, `go` and `jvm` (JDK 21, for projects that bring their own `gradlew`).

## Install

You need macOS, Docker Desktop with Docker Engine 26 or newer, and Go 1.24 or newer.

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

`agent-bound --version` shows which version you have.

Without a terminal, for example in a script, give both flags and use the agent's own one-shot mode: `-- -p "question"`.

The first run builds the image. Agents do not update themselves in the container. After 7 days, agent-bound reminds you at each start to update with `--rebuild`, which keeps your login and history. You sign in to an agent once per project.

## Credentials

Files named `.env` or `.env.<something>` look empty to the agent. Your real files stay as they are, and apps on your Mac keep reading them. Examples such as `.env.example` stay readable. `--allow-env` shows the agent everything for one run.

- For a `.env` that is a link, the file it leads to is hidden, and the start shows that name.
- Exit the agent before you change a `.env`. A program that replaces the file instead of editing it makes it readable for the running agent; agent-bound warns you about that at exit.
- A `.env` you create while an agent runs is readable until the next start.
- If git tracks your `.env`, the agent can still find it in the history, and git shows the file as emptied in the container. Check that the agent does not commit that, or use `--allow-env`.
- `.env` files in folders named `.git`, `node_modules` or `vendor` inside the project are not hidden.
- Credentials in other files, such as `.envrc`, are not hidden.
- This keeps agents from coming across your keys. One that looks for them on purpose can get around it, for example by reading `.ENV`, which is the same file on most Macs.

To give agents credentials of their own in a project:

```
agent-bound --edit-env        # opens a file with NAME=value lines, kept outside the project
```

Every agent you run on that project gets these as environment variables, Claude Code and Antigravity alike. Apps in the container get them too, which helps those that miss their `.env`. The agent can use them without asking, so pass only what you can afford to lose: made for the agent, with few rights and an end date.

## Ports

```
agent-bound --flavour node --agent claude --port 3000             # localhost:3000 on your Mac
agent-bound --flavour node --agent claude --port 8081:8080        # localhost:8081 leads to 8080 in the container
```

Only your Mac can connect. The server in the container must listen on all addresses (`0.0.0.0`), for example `vite --host`; otherwise you get an empty reply. While a port is open, agents in other projects can reach it too, through `host.docker.internal`.

## Pasting images

Copy an image or screenshot on your Mac and press Ctrl+V in Claude Code or Antigravity. Files copied in Finder do not work this way.

Pasting the path of an image on your Mac works too: agent-bound gives the container a copy, until the agent exits. So you can drag an image into the terminal, one at a time. Cmd+V works if your terminal pastes a path for a copied image, as Rex does; many paste nothing.

Only images reach the container, never text from the clipboard. But with Ctrl+V switched on, the agent can ask for the image at any time while it runs, not only when you press the keys, so it could also see a screenshot of a password. `--no-image-paste` turns off all pasting of images for one run.

## What is kept

The container is deleted when the agent exits. Two things stay: your project folder, and a Docker volume with that agent's login, settings and history for that project. Tools the agent installs with `npm install -g`, `pnpm add -g` or `go install` are kept in the volume too. Volumes are never shared between projects or agents. Your Mac's own `~/.claude` is not used.

```
docker volume ls --filter name=agent-bound-    # list them
docker volume rm <name>                        # forget one: login and history are gone
```

Moving or renaming a project starts a new volume. The old one stays until you remove it.

## Node projects

Packages with native parts differ between macOS and Linux. In the `node` flavour, a project with a `package.json` therefore gets its own `node_modules` in the container, kept in the volume. Your Mac's folder stays as it is. Install packages once on each side.

- Exit the agent before you delete `node_modules` on your Mac. Otherwise the container uses your Mac's folder until the next start. `npm install` and `npm ci` are fine.
- In the container the folder can be emptied but not removed, so `rm -rf node_modules` ends with an error. Use `npm ci` for a clean install.
- The choice is made at the start. If the agent creates the `package.json`, start again and install packages on each side.
- If git tracks your `node_modules`, it shows as deleted in the container. Check that the agent does not commit that.
- Only the top folder is separate. In a pnpm workspace that is enough. With npm, packages in a `node_modules` deeper in the project are shared with your Mac.
- If `node_modules` is a link, it is not separated.
- Flavours you add yourself do not get this.

## Add a flavour or agent

In a clone of this repo, add one file and run `go install .` again:

- `images/flavours/<name>.Dockerfile` starts from `agent-bound/base`.
- `images/agents/<name>.Dockerfile` starts from the `PARENT` build argument and sets `ENTRYPOINT` to the agent's start command.

Copy an existing one. Install as `root` and outside `/home/agent`, which the volume covers, and end with `USER agent`. To install an agent with npm, use `npm install -g --prefix /usr/local`: the `node` flavour otherwise installs into the volume. Files from this repo cannot be copied into an image.

## Limits

agent-bound protects your Mac from an agent's mistakes. It is not built to contain deliberately malicious code.

- Changes to the project are real. The agent can alter git hooks or scripts that you later run on your Mac.
- The agent has full internet access. It can reach services on your Mac, including local databases that need no password, and Docker itself if you switched on its TCP port. It can read its own login, the credentials you pass and any secrets in the project that are not in a `.env`.
- Running on a folder that contains several projects gives the agent the files of all of them.
- Two runs of the same agent on the same project share history and login. Different agents on the same project share only the project files.
- It refuses your home folder, `~/Library`, hidden folders in your home, such as `~/.ssh`, and any folder that holds agent-bound's own credentials.
- The agent can commit, using your git name and email, but has no SSH keys. Push from your Mac. With `--read-only-git` it can read the history, but not commit, switch branches or change git hooks; Claude Code and Antigravity are told so, and give you the commands instead. This covers the `.git` folder of the project itself, not other repositories inside it.
- Other dependencies with native binaries, such as a Python `.venv`, differ between macOS and Linux. You may need to reinstall them when switching.
- Do not run Gradle on your Mac and in the container at the same time: they share the project's `build` and `.gradle` folders.
- Git worktrees whose main repository is outside the project folder do not work.

## License

[MIT](LICENSE)
