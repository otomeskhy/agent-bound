package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const network = "agent-bound"

// projectPath resolves path and refuses folders an agent must not be given.
func projectPath(path, home string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	project, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(project)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", project)
	}
	if !mountable(project) {
		return "", fmt.Errorf("%q: Docker cannot mount a path with a comma, double quote or control character", project)
	}

	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	// Compare files rather than names: macOS usually ignores letter case.
	homeInfo, err := os.Stat(home)
	if err != nil {
		return "", err
	}
	for dir := home; ; dir = filepath.Dir(dir) {
		dirInfo, err := os.Stat(dir)
		if err != nil {
			return "", err
		}
		if os.SameFile(info, dirInfo) {
			return "", errors.New("refusing to run on your home folder or a folder that contains it")
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	for dir := project; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		parentInfo, err := os.Stat(filepath.Dir(dir))
		if err != nil {
			return "", err
		}
		name := filepath.Base(dir)
		if os.SameFile(parentInfo, homeInfo) && (strings.HasPrefix(name, ".") || strings.EqualFold(name, "Library")) {
			return "", fmt.Errorf("refusing to run in ~/%s: it can hold private logins and keys", name)
		}
	}
	return spellingOnDisk(project), nil
}

// spellingOnDisk returns the path with the letter case and accents its folders
// were made with. macOS accepts others too, but the project's volume and
// credentials are found by its exact path. The path must be free of links.
func spellingOnDisk(path string) string {
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	result := filepath.Join(spellingOnDisk(parent), filepath.Base(path))
	entries, err := os.ReadDir(parent)
	if err != nil || slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == filepath.Base(path) }) {
		return result // when the parent cannot be listed, trust what was typed
	}
	info, err := os.Stat(path)
	if err != nil {
		return result
	}
	for _, e := range entries {
		if other, err := e.Info(); err == nil && os.SameFile(info, other) {
			return filepath.Join(filepath.Dir(result), e.Name())
		}
	}
	return result
}

// mountable is false for paths that would break up a --mount value. After a
// line break Docker even ignores the rest, such as readonly.
func mountable(path string) bool {
	return !strings.ContainsAny(path, `,"`) && !strings.ContainsFunc(path, unicode.IsControl)
}

type buildStep struct {
	tag, file string
	parent    string // the image to build on, when the Dockerfile takes one
}

func imageName(flavour, agent string) string {
	return "agent-bound/" + flavour + "-" + agent
}

func buildSteps(flavour, agent string) []buildStep {
	parent := "agent-bound/base"
	steps := []buildStep{{tag: parent, file: "images/base.Dockerfile"}}
	if flavour != "base" {
		parent = "agent-bound/flavour-" + flavour
		steps = append(steps, buildStep{tag: parent, file: "images/flavours/" + flavour + ".Dockerfile"})
	}
	return append(steps, buildStep{imageName(flavour, agent), "images/agents/" + agent + ".Dockerfile", parent})
}

// publicImages lists the images a Dockerfile takes from a registry. An image
// given through a variable is left out.
func publicImages(dockerfile string) []string {
	var result, stages []string
	for line := range strings.Lines(dockerfile) {
		f := strings.Fields(line)
		if len(f) == 0 || !strings.EqualFold(f[0], "FROM") {
			continue
		}
		f = slices.DeleteFunc(f[1:], func(s string) bool { return strings.HasPrefix(s, "--") })
		if len(f) == 0 {
			continue
		}
		image := f[0]
		if image != "scratch" && !strings.HasPrefix(image, "agent-bound/") && !strings.HasPrefix(image, "$") &&
			!slices.Contains(stages, image) && !slices.Contains(result, image) {
			result = append(result, image)
		}
		if len(f) == 3 && strings.EqualFold(f[1], "AS") {
			stages = append(stages, strings.ToLower(f[2])) // FROM only accepts it in lower case
		}
	}
	return result
}

// hashLabel is the image label holding the hash of its Dockerfiles.
const hashLabel = "agent-bound.dockerfiles"

// dockerfilesHash changes when any of the Dockerfiles in steps does.
func dockerfilesHash(files fs.FS, steps []buildStep) (string, error) {
	hash := sha256.New()
	for _, step := range steps {
		data, err := fs.ReadFile(files, step.file)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%s %d\n%s", step.file, len(data), data)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func buildArgs(s buildStep, rebuild bool, hash string) []string {
	args := []string{"build", "-t", s.tag}
	if s.parent != "" {
		args = append(args, "--build-arg", "PARENT="+s.parent)
	}
	if hash != "" {
		args = append(args, "--label", hashLabel+"="+hash)
	}
	if rebuild {
		args = append(args, "--no-cache")
	}
	return append(args, "-")
}

var notAllowedInVolume = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

// volumeName is unique per project and agent, so homes are never shared.
func volumeName(project, agent string) string {
	return "agent-bound-" + agent + "-" + projectID(project)
}

// projectID is readable, and differs for folders with the same name.
func projectID(project string) string {
	folder := notAllowedInVolume.ReplaceAllString(filepath.Base(project), "-")
	hash := sha256.Sum256([]byte(project))
	return fmt.Sprintf("%s-%x", folder, hash[:6])
}

// container is what one run needs.
type container struct {
	project, flavour, agent string
	agentArgs               []string
	gitName, gitEmail, zone string // empty when not known
	terminal                bool
	ports                   []port
	hide                    []string // files in the project to cover with the empty one
	empty                   string
	envFile                 bool   // read variables from file descriptor 3
	readOnlyGit             bool   // the agent can read the history, but not commit
	note                    string // file that tells the agent about readOnlyGit
	modules                 bool   // give the container its own node_modules
	pasted                  string // folder with pasted images, empty for none
}

// limits apply to every container.
var limits = []string{
	"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
	"--pids-limit", "4096", // stops a fork bomb, far above normal use
}

// checkGitFolder refuses what --read-only-git cannot protect, such as a
// worktree, which keeps its history somewhere else.
func checkGitFolder(project string) error {
	if info, err := os.Lstat(filepath.Join(project, ".git")); err != nil || !info.IsDir() {
		return fmt.Errorf("--read-only-git needs a .git folder in %s", project)
	}
	return nil
}

// readOnlyGitNote tells the agent, so that it does not first try and fail. A
// conversation keeps the note when it is resumed without the flag, hence the
// last line. The lines at the top are for agy, which needs them.
const readOnlyGitNote = `---
trigger: always_on
---
The project's .git folder is read-only, because the user started agent-bound with --read-only-git.
You can read the history, but commands that change it fail, such as git add, commit, switch and stash. Do not try to get around this.
When something should be committed, give the user the commands to run on their Mac.
If "test -w .git" succeeds, this no longer applies: the conversation was resumed without the flag.
`

// notePlaces is where an agent looks for instructions, in addition to the
// user's own. Other agents get no note.
var notePlaces = map[string]string{
	"claude": "/etc/claude-code/CLAUDE.md",
	"agy":    "/home/agent/.gemini/config/rules/agent-bound.md",
}

// modulesFolder is where the container's own node_modules is in the home volume.
const modulesFolder = ".agent-bound/node_modules"

// separateModules tells whether to give the container its own node_modules:
// native packages for macOS do not work on Linux, and the other way round.
func separateModules(project, flavour string) bool {
	if flavour != "node" {
		return false
	}
	if _, err := os.Stat(filepath.Join(project, "package.json")); err != nil {
		return false
	}
	info, err := os.Lstat(filepath.Join(project, "node_modules"))
	return errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir()
}

// homeFolders are the folders that must exist before the agent starts: Docker
// only mounts a modulesFolder that exists, and the one for the note would
// belong to root if Docker made it.
func homeFolders(c container) []string {
	var folders []string
	if c.modules {
		folders = append(folders, "/home/agent/"+modulesFolder)
	}
	if place := notePlaces[c.agent]; c.note != "" && strings.HasPrefix(place, "/home/agent/") {
		folders = append(folders, filepath.Dir(place))
	}
	return folders
}

// prepareArgs creates homeFolders. It uses the agent's image, so that a new
// volume is filled as usual.
func prepareArgs(c container) []string {
	args := append([]string{"run", "--rm"}, limits...)
	args = append(args, "--network", "none",
		"--mount", "type=volume,source="+volumeName(c.project, c.agent)+",target=/home/agent",
		"--entrypoint", "mkdir", imageName(c.flavour, c.agent), "-p")
	return append(args, homeFolders(c)...)
}

func runArgs(c container) []string {
	interactive := "-i"
	if c.terminal { // docker refuses -t without one
		interactive = "-it"
	}
	volume := "type=volume,source=" + volumeName(c.project, c.agent)
	args := append([]string{"run", "--rm", interactive, "--init"}, limits...)
	args = append(args,
		"--network", network,
		"--mount", "type=bind,source="+c.project+",target="+c.project,
		"--mount", volume+",target=/home/agent",
	)
	if c.modules {
		args = append(args, "--mount", volume+",target="+filepath.Join(c.project, "node_modules")+",volume-subpath="+modulesFolder)
	}
	if c.readOnlyGit {
		git := filepath.Join(c.project, ".git")
		args = append(args, "--mount", "type=bind,source="+git+",target="+git+",readonly")
	}
	if place := notePlaces[c.agent]; c.note != "" && place != "" {
		args = append(args, "--mount", "type=bind,source="+c.note+",target="+place+",readonly")
	}
	for _, name := range c.hide {
		args = append(args, "--mount", "type=bind,source="+c.empty+",target="+filepath.Join(c.project, name)+",readonly")
	}
	if c.pasted != "" {
		args = append(args, "--mount", "type=bind,source="+c.pasted+",target="+pastedFolder+",readonly")
	}
	args = append(args, "--workdir", c.project, "-e", "TERM", "-e", "COLORTERM")
	if c.gitName != "" {
		args = append(args, "-e", "GIT_AUTHOR_NAME="+c.gitName, "-e", "GIT_COMMITTER_NAME="+c.gitName)
	}
	if c.gitEmail != "" {
		args = append(args, "-e", "GIT_AUTHOR_EMAIL="+c.gitEmail, "-e", "GIT_COMMITTER_EMAIL="+c.gitEmail)
	}
	if c.zone != "" {
		args = append(args, "-e", "TZ="+c.zone)
	}
	if c.envFile {
		args = append(args, "--env-file", "/dev/fd/3")
	}
	for _, p := range c.ports {
		args = append(args, "-p", fmt.Sprintf("127.0.0.1:%d:%d", p.mac, p.container)) // only this Mac
	}
	args = append(args, imageName(c.flavour, c.agent))
	return append(args, c.agentArgs...)
}

// resumeHint corrects the resume command agents print on exit, which only
// works inside the container. Both agents take -c to continue the latest
// conversation, which is the one that just ended.
// It leaves out --allow-env, so that showing .env files stays a choice each time.
func resumeHint(project string, o options) string {
	quoted := "'" + strings.ReplaceAll(project, "'", `'\''`) + "'"
	flags := fmt.Sprintf("--flavour %s --agent %s", o.flavour, o.agent)
	for _, p := range o.ports {
		flags += " --port " + p.String()
	}
	if o.noImagePaste {
		flags += " --no-image-paste"
	}
	if o.readOnlyGit {
		flags += " --read-only-git"
	}
	return fmt.Sprintf("\nThe agent's own resume command only works inside the container.\n-----\nTo resume from your Mac, use:\n  agent-bound %s %s -- -c\n", quoted, flags)
}

// wantsHint is false for runs like -- --version or -- -p "question", which
// leave no conversation to go back to.
func wantsHint(agentArgs []string) bool {
	return len(agentArgs) == 0 || len(agentArgs) == 1 && (agentArgs[0] == "-c" || agentArgs[0] == "--continue")
}

// timeZone returns a name like Europe/Amsterdam: env if set, otherwise taken
// from the file /etc/localtime links to. It is empty if neither gives one.
func timeZone(env, link string) string {
	if env != "" {
		return env
	}
	_, zone, _ := strings.Cut(link, "/zoneinfo/")
	return zone
}
