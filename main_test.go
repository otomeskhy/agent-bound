package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRun checks that the parts are connected, with a docker command that
// logs its arguments and the variables it is given.
func TestRun(t *testing.T) {
	home := fakeHome(t)
	project := filepath.Join(home, "shop")
	write(t, filepath.Join(project, ".env"), "SECRET=x")
	write(t, credentialsFile(filepath.Join(home, ".config", "agent-bound"), project), "export TOKEN='abc'\n")
	start := func(t *testing.T, args ...string) (string, error) {
		log := fakeDocker(t, "exit 1; elif [ -e /dev/fd/3 ]; then cat <&3 >> \"$(dirname \"$0\")/log\"")
		t.Setenv("HOME", home)
		_, err := run(append([]string{"--flavour", "base", "--agent", "claude"}, args...))
		data, _ := os.ReadFile(log)
		return string(data), err
	}
	cover := "target=" + filepath.Join(project, ".env") + ",readonly"

	log, err := start(t, project, "--port", "3000")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{cover, "--env-file /dev/fd/3", "\nTOKEN=abc\n", "-p 127.0.0.1:3000:3000"} {
		if !strings.Contains(log, want) {
			t.Errorf("docker did not get %q:\n%s", want, log)
		}
	}
	if log, _ := start(t, project, "--allow-env"); !strings.Contains(log, "\nrun ") || strings.Contains(log, cover) {
		t.Errorf("--allow-env: the file is still covered, or nothing ran:\n%s", log)
	}

	write(t, filepath.Join(project, "package.json"), "{}")
	write(t, filepath.Join(project, "node_modules", "x", "keys"), "KEY=x")
	symlink(t, "node_modules/x/keys", filepath.Join(project, ".env.x"))
	inModules := "target=" + filepath.Join(project, "node_modules", "x")
	if log, _ := start(t, project); !strings.Contains(log, inModules) {
		t.Errorf("a file in the shared node_modules is not covered:\n%s", log)
	}
	log, _ = start(t, project, "--flavour", "node")
	if strings.Contains(log, inModules) {
		t.Errorf("covers a file in the Mac's node_modules, which the container does not see:\n%s", log)
	}
	if prepare, agent := strings.Index(log, "--entrypoint mkdir"), strings.Index(log, "volume-subpath"); prepare < 0 || agent < prepare {
		t.Errorf("the folder for node_modules is not made before it is mounted:\n%s", log)
	}

	mkdir(t, filepath.Join(home, "dotfiles"))
	if err := os.Rename(filepath.Join(home, ".config"), filepath.Join(home, "dotfiles", "config")); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(home, "dotfiles", "config"), filepath.Join(home, ".config"))
	if log, err := start(t, filepath.Join(home, "dotfiles")); err == nil || strings.Contains(log, "run ") {
		t.Errorf("ran on a folder with the credentials: %v\n%s", err, log)
	}
}
