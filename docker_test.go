package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// fakeHome returns a resolved home folder inside a temporary parent.
func fakeHome(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "parent", "Home")
	mkdir(t, home)
	return home
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestProjectPathAccepts(t *testing.T) {
	home := fakeHome(t)
	outside := filepath.Join(filepath.Dir(home), "elsewhere")
	for _, dir := range []string{
		filepath.Join(home, "code", "shop"),
		filepath.Join(home, "my shop"),
		filepath.Join(home, "code", ".dotfiles"),
		outside,
	} {
		mkdir(t, dir)
		if got, err := projectPath(dir, home); err != nil || got != dir {
			t.Errorf("projectPath(%q) = %q, %v", dir, got, err)
		}
	}

	link := filepath.Join(home, "link")
	target := filepath.Join(home, "code", "shop")
	symlink(t, target, link)
	if got, err := projectPath(link, home); err != nil || got != target {
		t.Errorf("symlink: got %q, %v; want %q", got, err, target)
	}
}

func TestProjectPathRefuses(t *testing.T) {
	home := fakeHome(t)
	for _, dir := range []string{".ssh", "Library", ".config/nvim", "a,b", "a\nb"} {
		mkdir(t, filepath.Join(home, dir))
	}
	file := filepath.Join(home, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	homeLink := filepath.Join(filepath.Dir(home), "homelink")
	symlink(t, home, homeLink)
	sshLink := filepath.Join(home, "sshlink")
	symlink(t, filepath.Join(home, ".ssh"), sshLink)

	tests := map[string]string{ // path: expected part of the error
		home:                                "home folder",
		filepath.Dir(home):                  "home folder",
		"/":                                 "home folder",
		homeLink:                            "home folder",
		filepath.Join(home, ".ssh"):         "private",
		sshLink:                             "private",
		filepath.Join(home, ".config/nvim"): "private",
		filepath.Join(home, "Library"):      "private",
		filepath.Join(home, "missing"):      "no such file",
		file:                                "not a folder",
		filepath.Join(home, "a,b"):          "comma",
		filepath.Join(home, "a\nb"):         "comma",
	}
	// Only meaningful when the filesystem ignores letter case, as on most Macs.
	otherCase := filepath.Join(filepath.Dir(home), "hOME")
	if _, err := os.Stat(otherCase); err == nil {
		tests[otherCase] = "home folder"
		tests[filepath.Join(otherCase, "library")] = "private"
	}
	for path, want := range tests {
		got, err := projectPath(path, home)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("projectPath(%q) = %q, %v; want error with %q", path, got, err, want)
		}
	}
}

func TestBuildSteps(t *testing.T) {
	want := []buildStep{
		{"agent-bound/base", "images/base.Dockerfile", ""},
		{"agent-bound/flavour-node", "images/flavours/node.Dockerfile", ""},
		{"agent-bound/node-claude", "images/agents/claude.Dockerfile", "agent-bound/flavour-node"},
	}
	if got := buildSteps("node", "claude"); !reflect.DeepEqual(got, want) {
		t.Errorf("node, claude: got %v", got)
	}
	want = []buildStep{
		{"agent-bound/base", "images/base.Dockerfile", ""},
		{"agent-bound/base-agy", "images/agents/agy.Dockerfile", "agent-bound/base"},
	}
	if got := buildSteps("base", "agy"); !reflect.DeepEqual(got, want) {
		t.Errorf("base, agy: got %v", got)
	}
}

func TestBuildArgs(t *testing.T) {
	base := buildSteps("base", "agy")[0]
	agent := buildSteps("base", "agy")[1]
	tests := []struct {
		step    buildStep
		rebuild bool
		hash    string
		want    string
	}{
		{base, false, "", "build -t agent-bound/base -"},
		{base, true, "", "build -t agent-bound/base --no-cache -"},
		{agent, false, "abc", "build -t agent-bound/base-agy --build-arg PARENT=agent-bound/base --label agent-bound.dockerfiles=abc -"},
		{agent, true, "abc", "build -t agent-bound/base-agy --build-arg PARENT=agent-bound/base --label agent-bound.dockerfiles=abc --no-cache -"},
	}
	for _, tt := range tests {
		if got := strings.Join(buildArgs(tt.step, tt.rebuild, tt.hash), " "); got != tt.want {
			t.Errorf("got  %s\nwant %s", got, tt.want)
		}
	}
}

func TestVolumeName(t *testing.T) {
	shop := volumeName("/Users/me/code/shop", "claude")
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("/Users/me/code/shop")))[:12]
	if want := "agent-bound-claude-shop-" + hash; shop != want {
		t.Errorf("got %q, want %q", shop, want)
	}
	if shop != volumeName("/Users/me/code/shop", "claude") {
		t.Error("the same project and agent must keep their volume")
	}
	if shop == volumeName("/Users/me/work/shop", "claude") {
		t.Error("projects with the same folder name share a volume")
	}
	if shop == volumeName("/Users/me/code/shop", "agy") {
		t.Error("different agents share a volume")
	}
	odd := volumeName("/Users/me/my shop é", "claude")
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`).MatchString(odd) {
		t.Errorf("Docker does not accept the name %q", odd)
	}
}

func TestRunArgs(t *testing.T) {
	const project = "/Users/me/my shop"
	got := runArgs(container{
		project: project, flavour: "node", agent: "claude", agentArgs: []string{"--continue"},
		gitName: "Me", gitEmail: "me@example.com", zone: "Europe/Amsterdam", terminal: true,
		ports: []port{{3000, 3000}, {8081, 8080}},
		empty: "/Users/me/.config/agent-bound/empty", hide: []string{".env", "apps/web/.env"},
		envFile: true,
	})
	want := []string{
		"run", "--rm", "-it", "--init",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "4096",
		"--network", "agent-bound",
		"--mount", "type=bind,source=/Users/me/my shop,target=/Users/me/my shop",
		"--mount", "type=volume,source=" + volumeName(project, "claude") + ",target=/home/agent",
		"--mount", "type=bind,source=/Users/me/.config/agent-bound/empty,target=/Users/me/my shop/.env,readonly",
		"--mount", "type=bind,source=/Users/me/.config/agent-bound/empty,target=/Users/me/my shop/apps/web/.env,readonly",
		"--workdir", "/Users/me/my shop",
		"-e", "TERM", "-e", "COLORTERM",
		"-e", "GIT_AUTHOR_NAME=Me", "-e", "GIT_COMMITTER_NAME=Me",
		"-e", "GIT_AUTHOR_EMAIL=me@example.com", "-e", "GIT_COMMITTER_EMAIL=me@example.com",
		"-e", "TZ=Europe/Amsterdam",
		"--env-file", "/dev/fd/3",
		"-p", "127.0.0.1:3000:3000", "-p", "127.0.0.1:8081:8080",
		"agent-bound/node-claude", "--continue",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	plain := strings.Join(runArgs(container{project: project, flavour: "node", agent: "claude"}), " ")
	for _, unwanted := range []string{"GIT_", "TZ", " -p ", "-it", "--env-file"} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("%s passed without being asked for: %s", unwanted, plain)
		}
	}
	if !strings.Contains(plain, " -i ") {
		t.Errorf("no -i without a terminal: %s", plain)
	}
}

func TestIsTerminalIsFalseForFiles(t *testing.T) {
	for _, path := range []string{os.DevNull, filepath.Join(t.TempDir(), "out.txt")} {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if isTerminal(f) {
			t.Errorf("%s counted as a terminal", path)
		}
	}
}

func TestTimeZone(t *testing.T) {
	tests := []struct{ env, link, want string }{
		{"Asia/Tbilisi", "/var/db/timezone/zoneinfo/Europe/Amsterdam", "Asia/Tbilisi"},
		{"", "/var/db/timezone/zoneinfo/Europe/Amsterdam", "Europe/Amsterdam"},
		{"", "/var/db/timezone/tz/2026f.1.0/zoneinfo/America/New_York", "America/New_York"},
		{"", "/etc/other", ""},
		{"", "", ""},
	}
	for _, tt := range tests {
		if got := timeZone(tt.env, tt.link); got != tt.want {
			t.Errorf("timeZone(%q, %q) = %q, want %q", tt.env, tt.link, got, tt.want)
		}
	}
}

func TestCheckDocker(t *testing.T) {
	for _, tt := range []struct{ name, script, want string }{
		{"working", "exit 0", ""},
		{"failing", "echo 'permission denied' >&2; exit 1", "permission denied"},
		{"silent", "exit 1", "Docker Desktop"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\n"+tt.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			err := checkDocker()
			if tt.want == "" {
				if err != nil {
					t.Errorf("got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "Docker Desktop") {
				t.Errorf("got %v, want %q and advice to start Docker Desktop", err, tt.want)
			}
		})
	}
	t.Run("not installed", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if err := checkDocker(); err == nil || !strings.Contains(err.Error(), "not installed") {
			t.Errorf("got %v", err)
		}
	})
}

func TestWantsHint(t *testing.T) {
	for args, want := range map[string]bool{
		"": true, "-c": true, "--continue": true,
		"--version": false, "-p x": false, "-c -p x": false,
	} {
		if got := wantsHint(strings.Fields(args)); got != want {
			t.Errorf("%q: got %v, want %v", args, got, want)
		}
	}
}

// fakeDocker puts a docker command on the PATH that logs its arguments and
// answers "network inspect" with the given shell code.
func fakeDocker(t *testing.T, inspect string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\nif [ \"$2\" = inspect ]; then " + inspect + "; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return log
}

func TestEnsureNetwork(t *testing.T) {
	tests := []struct {
		name, inspect   string
		created, wantOK bool
	}{
		{"missing", "exit 1", true, true},
		{"isolated", "echo false", false, true},
		{"option not set", "echo", false, false},
		{"not isolated", "echo true", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := fakeDocker(t, tt.inspect)
			err := ensureNetwork("agent-bound")
			if (err == nil) != tt.wantOK {
				t.Errorf("got error %v, want success: %v", err, tt.wantOK)
			}
			if err != nil && !strings.Contains(err.Error(), "docker network rm agent-bound") {
				t.Errorf("error does not say how to fix it: %v", err)
			}
			calls, _ := os.ReadFile(log)
			if got := strings.Contains(string(calls), "network create"); got != tt.created {
				t.Errorf("network created: %v, want %v", got, tt.created)
			}
		})
	}
}

func TestResumeHint(t *testing.T) {
	lines := "\nThe agent's own resume command only works inside the container.\n-----\nTo resume from your Mac, use:\n  agent-bound "
	if got := resumeHint("/p", options{flavour: "node", agent: "claude"}); !strings.HasPrefix(got, lines) {
		t.Errorf("got %q, want it to start with %q", got, lines)
	}
	want := "agent-bound '/Users/me/my shop' --flavour node --agent claude -- -c\n"
	if got := resumeHint("/Users/me/my shop", options{flavour: "node", agent: "claude"}); !strings.Contains(got, want) {
		t.Errorf("got %q, want it to contain %q", got, want)
	}
	if got := resumeHint("/Users/me/it's", options{flavour: "node", agent: "claude"}); !strings.Contains(got, `'/Users/me/it'\''s'`) {
		t.Errorf("quote in path not escaped: %q", got)
	}
	want = "--agent claude --port 3000 --port 8081:8080 -- -c\n"
	if got := resumeHint("/p", options{flavour: "node", agent: "claude", ports: []port{{3000, 3000}, {8081, 8080}}}); !strings.Contains(got, want) {
		t.Errorf("got %q, want it to contain %q", got, want)
	}
	want = "--agent claude --no-image-paste --read-only-git -- -c\n"
	if got := resumeHint("/p", options{flavour: "node", agent: "claude", noImagePaste: true, readOnlyGit: true}); !strings.Contains(got, want) {
		t.Errorf("got %q, want it to contain %q", got, want)
	}
}

func TestSeparateModules(t *testing.T) {
	for name, tt := range map[string]struct {
		flavour, pkg string // pkg: where to put a package.json
		modules      string
		want         bool
	}{
		"not installed yet": {"node", "package.json", "", true},
		"installed":         {"node", "package.json", "folder", true},
		"link":              {"node", "package.json", "link", false},
		"file":              {"node", "package.json", "file", false},
		"no package.json":   {"node", "app/package.json", "", false},
		"other flavour":     {"go", "package.json", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			write(t, filepath.Join(project, tt.pkg), "{}")
			modules := filepath.Join(project, "node_modules")
			switch tt.modules {
			case "folder":
				mkdir(t, modules)
			case "link":
				symlink(t, t.TempDir(), modules)
			case "file":
				write(t, modules, "")
			}
			if got := separateModules(project, tt.flavour); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunArgsWithSeparateModules(t *testing.T) {
	c := container{project: "/p", flavour: "node", agent: "claude", modules: true}
	home := "type=volume,source=" + volumeName("/p", "claude")
	mount := "--mount " + home + ",target=/p/node_modules,volume-subpath=.agent-bound/node_modules "
	if got := strings.Join(runArgs(c), " "); !strings.Contains(got, mount) {
		t.Errorf("got %s, want %s", got, mount)
	}

	got := strings.Join(prepareArgs(c), " ")
	want := "run --rm --cap-drop ALL --security-opt no-new-privileges --pids-limit 4096 --network none" +
		" --mount " + home + ",target=/home/agent --entrypoint mkdir agent-bound/node-claude -p /home/agent/.agent-bound/node_modules"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestRunArgsWithPastedImages(t *testing.T) {
	const mount = "target=/pasted"
	c := container{project: "/Users/me/shop", flavour: "base", agent: "claude"}
	if got := strings.Join(runArgs(c), " "); strings.Contains(got, mount) {
		t.Errorf("mounted without a folder: %s", got)
	}
	c.pasted = "/tmp/x"
	if got, want := strings.Join(runArgs(c), " "), "--mount type=bind,source=/tmp/x,"+mount+",readonly "; !strings.Contains(got, want) {
		t.Errorf("got %s\nwant it to contain %s", got, want)
	}
}

func TestRunArgsWithReadOnlyGit(t *testing.T) {
	const mount = "--mount type=bind,source=/Users/me/shop/.git,target=/Users/me/shop/.git,readonly"
	c := container{project: "/Users/me/shop", flavour: "base", agent: "claude"}
	if got := strings.Join(runArgs(c), " "); strings.Contains(got, ".git") {
		t.Errorf("read-only without being asked for: %s", got)
	}
	c.readOnlyGit = true
	if got := strings.Join(runArgs(c), " "); !strings.Contains(got, mount) {
		t.Errorf("got %s\nwant it to contain %s", got, mount)
	}
}

func TestReadOnlyGitNote(t *testing.T) {
	for agent, want := range map[string]struct{ mount, folder string }{
		"claude": {"--mount type=bind,source=/c/note.md,target=/etc/claude-code/CLAUDE.md,readonly ", ""},
		"agy":    {"--mount type=bind,source=/c/note.md,target=/home/agent/.gemini/config/rules/agent-bound.md,readonly ", "/home/agent/.gemini/config/rules"},
		"other":  {"", ""},
	} {
		c := container{project: "/p", flavour: "base", agent: agent, readOnlyGit: true, note: "/c/note.md"}
		got := strings.Join(runArgs(c), " ")
		if !strings.Contains(got, want.mount) || want.mount == "" && strings.Contains(got, "note.md") {
			t.Errorf("%s: got %s\nwant %q", agent, got, want.mount)
		}
		// A folder that Docker makes itself belongs to root.
		if got := strings.Join(homeFolders(c), " "); got != want.folder {
			t.Errorf("%s: makes folders %q, want %q", agent, got, want.folder)
		}
		c.readOnlyGit, c.note = false, ""
		if got := strings.Join(runArgs(c), " "); strings.Contains(got, "CLAUDE.md") || strings.Contains(got, "agent-bound.md") || len(homeFolders(c)) > 0 {
			t.Errorf("%s: a note without being asked for: %s", agent, got)
		}
	}
}

func TestCheckGitFolder(t *testing.T) {
	home := fakeHome(t)
	repo, worktree, link, none := filepath.Join(home, "repo"), filepath.Join(home, "worktree"), filepath.Join(home, "link"), filepath.Join(home, "none")
	mkdir(t, filepath.Join(repo, ".git"))
	write(t, filepath.Join(worktree, ".git"), "gitdir: ../repo/.git/worktrees/x")
	mkdir(t, link)
	symlink(t, filepath.Join(repo, ".git"), filepath.Join(link, ".git"))
	mkdir(t, none)
	if err := checkGitFolder(repo); err != nil {
		t.Error(err)
	}
	for _, project := range []string{worktree, link, none} {
		if err := checkGitFolder(project); err == nil || !strings.Contains(err.Error(), "--read-only-git") {
			t.Errorf("%s: got %v", project, err)
		}
	}
}

func TestNames(t *testing.T) {
	if got, want := names(images, "images/agents"), []string{"agy", "claude"}; !slices.Equal(got, want) {
		t.Errorf("agents: got %v, want %v", got, want)
	}
	if got, want := names(images, "images/flavours"), []string{"go", "jvm", "node"}; !slices.Equal(got, want) {
		t.Errorf("flavours: got %v, want %v", got, want)
	}
}

func TestNamesSkipsOtherFiles(t *testing.T) {
	files := fstest.MapFS{
		"x/rust.Dockerfile":     {},
		"x/README.md":           {},
		"x/old.Dockerfile/note": {}, // a folder
	}
	if got, want := names(files, "x"), []string{"rust"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestProjectPathRefusesParentOfSymlinkedHome(t *testing.T) {
	home := fakeHome(t)
	link := filepath.Join(t.TempDir(), "homelink")
	symlink(t, home, link)
	if got, err := projectPath(filepath.Dir(home), link); err == nil {
		t.Errorf("got %q, want an error", got)
	}
}

func TestPublicImages(t *testing.T) {
	tests := []struct{ dockerfile, want string }{
		{"FROM node:lts AS node\nCOPY --from=node a b\n", "node:lts"},
		{"from node:lts as node\n", "node:lts"},
		{"FROM --platform=linux/arm64 node:lts\n", "node:lts"},
		{"FROM scratch\n", ""},
		{"FROM node:lts AS Builder\nFROM builder\n", "node:lts"},
		{"FROM node:lts AS a\nFROM node:lts AS b\n", "node:lts"},
		{"FROM node:lts\nFROM golang:1\n", "node:lts golang:1"},
		{"ARG PARENT=x\nFROM ${PARENT}\n", ""},
		{"FROM agent-bound/base\n", ""},
		{"# FROM node:lts\nRUN echo FROM x\n", ""},
	}
	for _, tt := range tests {
		if got := strings.Join(publicImages(tt.dockerfile), " "); got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.dockerfile, got, tt.want)
		}
	}
}

func TestDockerfilesHash(t *testing.T) {
	steps := []buildStep{{file: "a"}, {file: "b"}}
	hash := func(a, b string) string {
		t.Helper()
		got, err := dockerfilesHash(fstest.MapFS{"a": {Data: []byte(a)}, "b": {Data: []byte(b)}}, steps)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if hash("one", "two") != hash("one", "two") {
		t.Error("the same files give different hashes")
	}
	if hash("one", "two") == hash("one", "changed") {
		t.Error("a changed file gives the same hash")
	}
	if hash("one", "two") == hash("onet", "wo") {
		t.Error("text moved between files gives the same hash")
	}
	if _, err := dockerfilesHash(fstest.MapFS{}, steps); err == nil {
		t.Error("missing file: got no error")
	}
}

func TestBuildLabelsOnlyTheLastImage(t *testing.T) {
	log := fakeDocker(t, "exit 1")
	if err := build(buildSteps("node", "claude"), "abc", false); err != nil {
		t.Fatal(err)
	}
	imageCurrent("agent-bound/node-claude", "abc")
	calls, _ := os.ReadFile(log)
	want := `build -t agent-bound/base -
build -t agent-bound/flavour-node -
build -t agent-bound/node-claude --build-arg PARENT=agent-bound/flavour-node --label agent-bound.dockerfiles=abc -
image inspect --format {{index .Config.Labels "agent-bound.dockerfiles"}} agent-bound/node-claude
`
	if string(calls) != want {
		t.Errorf("got\n%swant\n%s", calls, want)
	}
}

func TestImageCurrent(t *testing.T) {
	for name, tt := range map[string]struct {
		inspect string
		want    bool
	}{
		"missing":     {"exit 1", false},
		"no label":    {"echo", false},
		"other label": {"echo old", false},
		"same label":  {"echo new", true},
	} {
		t.Run(name, func(t *testing.T) {
			fakeDocker(t, tt.inspect)
			if got := imageCurrent("agent-bound/base-agy", "new"); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGitConfigPrefersTheProject(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, "global")
	if err := os.WriteFile(global, []byte("[user]\n\temail = work@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	plain, repo := filepath.Join(dir, "plain"), filepath.Join(dir, "repo")
	mkdir(t, plain)
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "config", "user.email", "me@example.com"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	if got := gitConfig(repo, "user.email"); got != "me@example.com" {
		t.Errorf("repo with its own email: got %q", got)
	}
	if got := gitConfig(plain, "user.email"); got != "work@example.com" {
		t.Errorf("folder without a repo: got %q", got)
	}
	if got := gitConfig(plain, "user.name"); got != "" {
		t.Errorf("name not set: got %q", got)
	}
}

// Otherwise the same folder gets a second volume and credentials file.
func TestProjectPathUsesTheSpellingOnDisk(t *testing.T) {
	home := fakeHome(t)
	want := filepath.Join(home, "Code", "Café")
	mkdir(t, want)
	for _, typed := range []string{"code/Café", "Code/café", "CODE/CAFÉ", "Code/Cafe\u0301"} {
		path := filepath.Join(home, typed)
		if _, err := os.Stat(path); err != nil {
			t.Skip("this filesystem tells the spellings apart")
		}
		if got, err := projectPath(path, home); err != nil || got != want {
			t.Errorf("projectPath(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
}

func TestProjectPathBelowAFolderThatCannotBeListed(t *testing.T) {
	home := fakeHome(t)
	closed := filepath.Join(home, "closed")
	want := filepath.Join(closed, "shop")
	mkdir(t, want)
	os.Chmod(closed, 0o100)
	defer os.Chmod(closed, 0o700)
	if got, err := projectPath(want, home); err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestOldImageHint(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	for name, tt := range map[string]struct{ inspect, want string }{
		"6 days":     {"echo 2026-12-24T12:00:00.123456789Z", ""},
		"7 days":     {"echo 2026-12-24T12:00:00Z", "7 days old"},
		"missing":    {"exit 1", ""},
		"unreadable": {"echo", ""},
		"no date":    {"echo 0001-01-01T00:00:00Z", ""},
	} {
		t.Run(name, func(t *testing.T) {
			fakeDocker(t, tt.inspect)
			got := oldImageHint("agent-bound/base-agy", now)
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if got != "" && !strings.Contains(got, "--rebuild") {
				t.Errorf("%q does not say how to update", got)
			}
		})
	}
}
