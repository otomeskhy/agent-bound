// agent-bound runs a coding agent on a project folder inside a Docker container.
package main

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

//go:embed images
var images embed.FS

const usage = `Usage: agent-bound [PATH] [--flavour NAME] [--agent NAME] [--port PORT]... [--allow-env] [--read-only-git] [--no-image-paste] [--rebuild] [-- AGENT_ARGS...]
       agent-bound [PATH] --edit-env
       agent-bound --version

Runs a coding agent on a project folder inside a Docker container.
PATH defaults to the current folder. A missing flavour or agent is asked for.

  --flavour NAME    tools in the image: %s
  --agent NAME      agent to run: %s
  --rebuild         rebuild the image, which also updates the agent and tools
  --port PORT       open a port of the container on this Mac only: 3000, or
                    8081:8080 for 8081 on the Mac and 8080 in the container
  --allow-env       let the agent read the .env files in the project
  --edit-env        edit the variables that agents get in this project
  --read-only-git   let the agent read the git history, but not commit
  --no-image-paste  turn off pasting images
  -v, --version     show the version of agent-bound
  -- AGENT_ARGS     passed to the agent, for example: -- --continue
`

func main() {
	code, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-bound:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func run(args []string) (int, error) {
	flavours := append([]string{"base"}, names(images, "images/flavours")...)
	agents := names(images, "images/agents")

	o, err := parseArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Printf(usage, strings.Join(flavours, ", "), strings.Join(agents, ", "))
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if o.version {
		version := "(unknown)"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
			version = info.Main.Version // the tag it was installed from
		}
		fmt.Println("agent-bound", version)
		return 0, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	project, err := projectPath(o.path, home)
	if err != nil {
		return 0, err
	}

	configDir := filepath.Join(home, ".config", "agent-bound")
	if err := checkConfigDir(project, configDir); err != nil {
		return 0, err
	}
	credentials := credentialsFile(configDir, project)
	if o.editEnv {
		return 0, editEnv(credentials)
	}
	if o.readOnlyGit {
		if err := checkGitFolder(project); err != nil {
			return 0, err
		}
	}
	data, err := os.ReadFile(credentials)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	envNames, env, err := parseEnv(string(data))
	if err != nil {
		return 0, fmt.Errorf("%s: %w", credentials, err)
	}

	if err := checkName("flavour", o.flavour, flavours); err != nil {
		return 0, err
	}
	if err := checkName("agent", o.agent, agents); err != nil {
		return 0, err
	}
	in := bufio.NewReader(os.Stdin)
	if o.flavour, err = askIfMissing(in, "flavour", o.flavour, flavours, "base"); err != nil {
		return 0, err
	}
	if o.agent, err = askIfMissing(in, "agent", o.agent, agents, "claude"); err != nil {
		return 0, err
	}

	if err := checkDocker(); err != nil {
		return 0, err
	}

	steps := buildSteps(o.flavour, o.agent)
	hash, err := dockerfilesHash(images, steps)
	if err != nil {
		return 0, err
	}
	if o.rebuild || !imageCurrent(imageName(o.flavour, o.agent), hash) {
		if err := build(steps, hash, o.rebuild); err != nil {
			return 0, err
		}
	}
	if hint := oldImageHint(imageName(o.flavour, o.agent), time.Now()); hint != "" {
		fmt.Fprintln(os.Stderr, hint)
	}
	if err := ensureNetwork(network); err != nil {
		return 0, err
	}
	if len(envNames) > 0 {
		fmt.Fprintln(os.Stderr, "Passing", strings.Join(envNames, ", "))
	}
	return runAgent(project, configDir, env, o)
}

// ensureNetwork creates the network if it is missing. Containers on it reach
// the internet but not each other.
func ensureNetwork(name string) error {
	const icc = "com.docker.network.bridge.enable_icc"
	out, err := exec.Command("docker", "network", "inspect", "--format", `{{index .Options "`+icc+`"}}`, name).Output()
	if err == nil {
		if strings.TrimSpace(string(out)) != "false" {
			return fmt.Errorf("the Docker network %q lets containers reach each other; remove it with 'docker network rm %s' and try again", name, name)
		}
		return nil
	}
	cmd := exec.Command("docker", "network", "create", "-o", icc+"=false", name)
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("creating the Docker network: %w", err)
	}
	return nil
}

// names lists the Dockerfiles in dir, without their extension.
func names(files fs.FS, dir string) []string {
	entries, err := fs.ReadDir(files, dir) // sorted by name
	if err != nil {
		panic(err) // the folder is compiled in
	}
	var result []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".Dockerfile"); ok && !e.IsDir() {
			result = append(result, name)
		}
	}
	return result
}

func checkName(kind, name string, valid []string) error {
	if name == "" || slices.Contains(valid, name) {
		return nil
	}
	return fmt.Errorf("unknown %s %q; choose from: %s", kind, name, strings.Join(valid, ", "))
}

func askIfMissing(in *bufio.Reader, kind, value string, valid []string, def string) (string, error) {
	if value != "" {
		return value, nil
	}
	// -isig: choose handles Ctrl-C itself, so the terminal is always restored.
	restore, err := rawTerminal("-icanon", "-echo", "-isig", "min", "1", "time", "0")
	if err != nil {
		return "", fmt.Errorf("--%s is required when not running in a terminal", kind)
	}
	defer restore()
	return choose(in, os.Stderr, strings.ToUpper(kind[:1])+kind[1:], valid, def)
}

func isTerminal(f *os.File) bool {
	cmd := exec.Command("stty", "-g") // fails without a terminal, also for /dev/null
	cmd.Stdin = f
	return cmd.Run() == nil
}

func checkDocker() error {
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("docker is not installed")
	}
	var stderr strings.Builder
	cmd := exec.Command("docker", "version")
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker is not answering; is Docker Desktop started? %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}

// imageCurrent reports whether the image exists and was built from the
// Dockerfiles with this hash.
func imageCurrent(image, hash string) bool {
	out, err := exec.Command("docker", "image", "inspect", "--format", `{{index .Config.Labels "`+hashLabel+`"}}`, image).Output()
	return err == nil && strings.TrimSpace(string(out)) == hash
}

// oldImageHint suggests --rebuild when the image is a week old, and is empty
// otherwise. Docker keeps the date when it builds from its cache, so this is
// the age of what is installed.
func oldImageHint(image string, now time.Time) string {
	out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Created}}", image).Output()
	if err != nil {
		return ""
	}
	created, err := time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
	if err != nil || created.Year() < 2000 { // some builders leave the date out
		return ""
	}
	days := int(now.Sub(created).Hours() / 24)
	if days < 7 {
		return ""
	}
	return fmt.Sprintf("This image is %d days old; add --rebuild to update the agent and tools", days)
}

// build runs the steps and labels the last image, the one that is run.
func build(steps []buildStep, hash string, rebuild bool) error {
	for i, step := range steps {
		dockerfile, err := images.ReadFile(step.file)
		if err != nil {
			return err
		}
		if rebuild {
			// docker build --pull would also look for our own images online.
			for _, image := range publicImages(string(dockerfile)) {
				cmd := exec.Command("docker", "pull", image)
				cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
				if err := cmd.Run(); err != nil {
					return fmt.Errorf("updating %s: %w", image, err)
				}
			}
		}
		label := ""
		if i == len(steps)-1 {
			label = hash
		}
		cmd := exec.Command("docker", buildArgs(step, rebuild, label)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(dockerfile), os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("building %s: %w", step.tag, err)
		}
	}
	return nil
}

func runAgent(project, configDir, env string, o options) (int, error) {
	link, _ := os.Readlink("/etc/localtime") // empty if it is not a link
	c := container{
		project: project, flavour: o.flavour, agent: o.agent, agentArgs: o.agentArgs,
		gitName: gitConfig(project, "user.name"), gitEmail: gitConfig(project, "user.email"),
		zone:        timeZone(os.Getenv("TZ"), link),
		terminal:    isTerminal(os.Stdin) && isTerminal(os.Stdout),
		ports:       o.ports,
		envFile:     env != "",
		modules:     separateModules(project, o.flavour),
		readOnlyGit: o.readOnlyGit,
	}
	if !o.allowEnv {
		hide, unread, err := findEnvFiles(project)
		if err != nil {
			return 0, err
		}
		if c.modules { // the container does not see the Mac's
			hide = slices.DeleteFunc(hide, func(name string) bool { return strings.HasPrefix(name, "node_modules/") })
		}
		c.hide = hide
		if len(hide) > 0 {
			if c.empty, err = writeFile(configDir, "empty", ""); err != nil {
				return 0, err
			}
			fmt.Fprintln(os.Stderr, "Hiding", strings.Join(hide, ", "))
		}
		if len(unread) > 0 {
			fmt.Fprintf(os.Stderr, "Warning: could not look for .env files in %q\n", unread)
		}
	}
	covered, err := statAll(project, c.hide)
	if err != nil {
		return 0, err
	}
	for _, p := range c.ports {
		fmt.Fprintf(os.Stderr, "Opening localhost:%d on your Mac, port %d in the container\n", p.mac, p.container)
	}
	if c.readOnlyGit {
		if c.note, err = writeFile(configDir, "read-only-git.md", readOnlyGitNote); err != nil {
			return 0, err
		}
	}
	if len(homeFolders(c)) > 0 {
		prepare := exec.Command("docker", prepareArgs(c)...)
		prepare.Stderr = os.Stderr
		if err := prepare.Run(); err != nil {
			return 0, fmt.Errorf("preparing the home folder: %w", err)
		}
	}
	if c.modules {
		fmt.Fprintln(os.Stderr, "Using a separate node_modules; install packages in the container too")
	}
	if c.terminal && !o.noImagePaste { // nobody can press Ctrl+V in a script
		address, stop, err := startClipboard(func(ctx context.Context) []byte { return clipboardImage(ctx, "") })
		if err != nil {
			fmt.Fprintln(os.Stderr, "Warning: pasting images will not work:", err)
		} else {
			defer stop()
			env += clipboardVariable + "=" + address + "\n"
			c.envFile = true
		}
		if c.pasted, err = os.MkdirTemp("", "agent-bound-"); err != nil {
			return 0, err
		}
		defer os.RemoveAll(c.pasted)
	}
	cmd := exec.Command("docker", runArgs(c)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	// Leave Ctrl-C to the agent. Catching it, unlike ignoring it, does not
	// carry over to the docker process.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)

	if c.envFile {
		r, err := pipe(env)
		if err != nil {
			return 0, err
		}
		defer r.Close()
		cmd.ExtraFiles = []*os.File{r} // becomes file descriptor 3
	}

	restore := func() {}
	if c.pasted != "" {
		terminal, stop, err := watchPastes(func(paste string) string { return pastedImage(paste, project, c.pasted) })
		if err != nil {
			fmt.Fprintln(os.Stderr, "Warning: pasting the path of an image will not work:", err)
		} else {
			cmd.Stdin, restore = terminal, stop
		}
	}
	err = cmd.Run()
	restore()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, err
	}
	code := cmd.ProcessState.ExitCode()
	if c.terminal && code != 125 && wantsHint(o.agentArgs) { // 125: docker could not start the container
		fmt.Fprint(os.Stderr, resumeHint(project, o))
	}
	if names := replaced(project, covered); len(names) > 0 {
		fmt.Fprintf(os.Stderr, "\nWarning: %s was replaced while the agent ran, which made it readable. Replace its keys if that matters.\n", strings.Join(names, ", "))
	}
	return code, nil
}

// gitConfig reads the value git would use in the project, which may differ
// from the global one.
func gitConfig(project, key string) string {
	out, err := exec.Command("git", "-C", project, "config", key).Output()
	if err != nil {
		return "" // not set
	}
	return strings.TrimSpace(string(out))
}
