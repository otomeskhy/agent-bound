package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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
	if strings.ContainsAny(project, `,"`) {
		return "", fmt.Errorf("%s: Docker cannot mount a path with a comma or double quote", project)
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
	return project, nil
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

// publicImages lists the images a Dockerfile takes from a registry.
func publicImages(dockerfile string) []string {
	var result []string
	for line := range strings.Lines(dockerfile) {
		f := strings.Fields(line)
		if len(f) > 1 && f[0] == "FROM" && !strings.HasPrefix(f[1], "agent-bound/") && !strings.HasPrefix(f[1], "$") {
			result = append(result, f[1])
		}
	}
	return result
}

func buildArgs(s buildStep, rebuild bool) []string {
	args := []string{"build", "-t", s.tag}
	if s.parent != "" {
		args = append(args, "--build-arg", "PARENT="+s.parent)
	}
	if rebuild {
		args = append(args, "--no-cache")
	}
	return append(args, "-")
}

var notAllowedInVolume = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

// volumeName is unique per project and agent, so homes are never shared.
func volumeName(project, agent string) string {
	folder := notAllowedInVolume.ReplaceAllString(filepath.Base(project), "-")
	hash := sha256.Sum256([]byte(project))
	return fmt.Sprintf("agent-bound-%s-%s-%x", agent, folder, hash[:6])
}

func runArgs(project, flavour, agent, gitName, gitEmail string, terminal bool, agentArgs []string) []string {
	interactive := "-i"
	if terminal { // docker refuses -t without one
		interactive = "-it"
	}
	args := []string{
		"run", "--rm", interactive, "--init",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--network", network,
		"--mount", "type=bind,source=" + project + ",target=" + project,
		"--mount", "type=volume,source=" + volumeName(project, agent) + ",target=/home/agent",
		"--workdir", project,
		"-e", "TERM", "-e", "COLORTERM",
	}
	if gitName != "" {
		args = append(args, "-e", "GIT_AUTHOR_NAME="+gitName, "-e", "GIT_COMMITTER_NAME="+gitName)
	}
	if gitEmail != "" {
		args = append(args, "-e", "GIT_AUTHOR_EMAIL="+gitEmail, "-e", "GIT_COMMITTER_EMAIL="+gitEmail)
	}
	args = append(args, imageName(flavour, agent))
	return append(args, agentArgs...)
}

// resumeHint corrects the resume command agents print on exit, which only
// works inside the container. Both agents take -c to continue the latest
// conversation, which is the one that just ended.
func resumeHint(project, flavour, agent string) string {
	quoted := "'" + strings.ReplaceAll(project, "'", `'\''`) + "'"
	return fmt.Sprintf("\nTo resume from your Mac, use:\n  agent-bound %s --flavour %s --agent %s -- -c\n", quoted, flavour, agent)
}
