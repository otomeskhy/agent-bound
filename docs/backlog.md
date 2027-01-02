# Backlog

Ideas that are not planned yet, with what was decided about them. Updated 2027-01-02. What is being built now is in the newest file in [specs](specs).

## Next, from using it

| Idea | Why | Notes |
|---|---|---|
| Cmd+V for images | Some terminals, such as Rex, save a copied image as a temporary file and type its path. Claude Code on the Mac opens that file; in the container it does not exist | Must work without setting up the terminal. To try: notice a pasted path of an image on the Mac, and pass on that image. Could also make dragging an image into the terminal work |

## Next, if others are going to use it

| Idea | Why | Notes |
|---|---|---|
| Another agent (Codex or OpenCode) | Useful to more people | One Dockerfile, plus testing that sign-in works and is kept |
| Homebrew | Install without setting up Go | |
| Linux and WSL | Only macOS is supported today | GitHub already builds and starts everything on Linux. Missing: file ownership (the container always uses user ID 1000), the editor for `--edit-env`, testing by hand |

## Later, with a clear reason

| Idea | Why | Notes |
|---|---|---|
| GitHub CLI, pushing from the container | The agent could open pull requests | Pushing from the Mac is also the moment to check the work |
| Limiting network access | Harder to leak a key or code | Probably the hardest |
| `sbx` | Stronger isolation than containers | Could replace much of how agent-bound works |
| Separate `node_modules` deeper in a project | Native packages in npm workspaces | See the limits in [v0.4](specs/v0.4.md) |

## Not now

| Idea | Why not |
|---|---|
| Ports for servers that listen only on `localhost` | Tried and works, but needs an extra package and script; `--host` solves it |
| Remembering flavour, agent and ports | The resume command covers most of it |
| Combining flavours, such as node and go | Nobody needed it yet |
| Hiding more files than `.env`, by a list | Too complicated for what it adds. Files such as `application.yml` mix secrets with settings the agent needs |
| Sharing a screenshots folder with the container | An ugly workaround: saving each screenshot there is not pasting |
