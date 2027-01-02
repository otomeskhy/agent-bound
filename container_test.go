package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRealContainer checks what agent-bound promises, in a real container. A
// shell takes the place of the agent, which needs a login.
func TestRealContainer(t *testing.T) {
	if os.Getenv("AGENT_BOUND_DOCKER") != "1" {
		t.Skip("set AGENT_BOUND_DOCKER=1 to run it; it builds the node image")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	// Docker takes the last --entrypoint, so this one is only a default. Its
	// own settings are in the real home folder.
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nexport HOME='%s'\nif [ \"$1\" = run ]; then shift; exec '%s' run --entrypoint sh \"$@\"; fi\nexec '%s' \"$@\"\n", os.Getenv("HOME"), docker, docker)
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	home := fakeHome(t)
	t.Setenv("HOME", home)
	project := filepath.Join(home, "shop")
	write(t, filepath.Join(project, ".env"), "KEY=secret\n")
	write(t, filepath.Join(project, ".env.example"), "KEY=example\n")
	write(t, filepath.Join(project, "package.json"), "{}")
	write(t, credentialsFile(filepath.Join(home, ".config", "agent-bound"), project), "TOKEN='abc def'\n")
	// On Linux the container's user is not the one running this test. Let it
	// write to the covering file, so that only the mount can stop it.
	empty := filepath.Join(home, ".config", "agent-bound", "empty")
	write(t, empty, "")
	os.Chmod(empty, 0o666)
	os.Chmod(project, 0o755)
	for _, name := range []string{".env", ".env.example", "package.json"} {
		os.Chmod(filepath.Join(project, name), 0o644)
	}
	t.Cleanup(func() {
		if out, err := exec.Command(docker, "volume", "rm", volumeName(project, "claude")).CombinedOutput(); err != nil {
			t.Errorf("removing the volume: %v %s", err, out)
		}
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mac := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	// The server stops by itself after one answer, or after a minute.
	answer := make(chan string, 1)
	go func() {
		for range 600 {
			if r, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d", mac)); err == nil {
				body, err := io.ReadAll(r.Body)
				r.Body.Close()
				if err == nil {
					answer <- string(body)
					return
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		answer <- "no answer"
	}()
	out := inContainer(t, project, `
echo "env: [$(cat .env)]"
(echo x > .env) 2>/dev/null && echo "env: written"
cat .env.example
echo "token: [$TOKEN]"
echo kept > node_modules/marker && echo "modules: written"
node -e 'const s = require("http").createServer((q, r) => { r.setHeader("connection", "close"); r.end("hello"); s.close() }).listen(8080, "0.0.0.0"); setTimeout(() => process.exit(1), 60000).unref()'
`, "--port", fmt.Sprintf("%d:8080", mac))
	if want := "env: []\nKEY=example\ntoken: [abc def]\nmodules: written\n"; out != want {
		t.Errorf("got\n%swant\n%s", out, want)
	}
	if got := <-answer; got != "hello" {
		t.Errorf("port: got %q", got)
	}

	if data, err := os.ReadFile(filepath.Join(project, ".env")); err != nil || string(data) != "KEY=secret\n" {
		t.Errorf("the real .env changed: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(filepath.Join(project, "node_modules")); err != nil || len(entries) > 0 {
		t.Errorf("the real node_modules is not empty: %v, %v", entries, err)
	}
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", project, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "one")
	// On Linux the container's user is not the one running this test. Let it
	// write, so that only the mount can stop it.
	if out, err := exec.Command("chmod", "-R", "a+rwX", filepath.Join(project, ".git")).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	os.Chmod(project, 0o777)
	before := git("rev-parse", "HEAD")
	out = inContainer(t, project, `
git log --format=%s
git status > /dev/null && echo "status works"
for name in .GIT .git; do
  (echo x > $name/hooks/pre-commit) 2>/dev/null && echo "$name: changed a hook"
  GIT_DIR=$name git -c user.name=a -c user.email=a@a commit -q --no-verify --allow-empty -m two 2>/dev/null && echo "$name: committed"
done
echo x > file && echo "project: written"; rm -f file
grep -c "read-only" /etc/claude-code/CLAUDE.md
`, "--read-only-git")
	if want := "one\nstatus works\nproject: written\n1\n"; out != want || git("rev-parse", "HEAD") != before {
		t.Errorf("read-only git: got\n%swant\n%s", out, want)
	}

	// What the real xclip says, as agents may look for it.
	none := func(target string) string { return "Error: target " + target + " not available\n 1\n" }
	// The clipboard itself exists only on a Mac, so a server takes its place.
	out = inContainer(t, project, `
node -e 'require("http").createServer((q, r) => { if (q.url != "/image") r.statusCode = 404; r.end(q.url == "/image" ? "png" : "") }).listen(8099); setTimeout(() => process.exit(), 30000)' &
until curl -s http://127.0.0.1:8099/; do sleep 0.1; done
ask() { xclip -selection clipboard -o -t "$1" 2>&1; echo " $?"; }
other() { xclip -t "$1" -selection clipboard -out 2>&1; echo " $?"; }
export AGENT_BOUND_CLIPBOARD=http://127.0.0.1:8099/image
ask TARGETS; ask image/png; ask text/plain
other TARGETS; other image/png
echo text | xclip -selection clipboard; echo " $?"
export AGENT_BOUND_CLIPBOARD=http://127.0.0.1:8099/none
ask TARGETS; ask image/png
unset AGENT_BOUND_CLIPBOARD
ask TARGETS; ask image/png
`)
	if want := "image/png\n 0\npng 0\n" + none("text/plain") + "image/png\n 0\npng 0\n 1\n" + strings.Repeat(none("TARGETS")+none("image/png"), 2); out != want {
		t.Errorf("xclip: got\n%swant\n%s", out, want)
	}
	if out := inContainer(t, project, "cat node_modules/marker"); out != "kept\n" {
		t.Errorf("node_modules in the next container: got %q", out)
	}
}

// inContainer runs a shell script the way an agent is run.
func inContainer(t *testing.T, project, script string, flags ...string) string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	stdout := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = stdout }()

	args := append([]string{project, "--flavour", "node", "--agent", "claude"}, flags...)
	if code, err := run(append(args, "--", "-c", script)); err != nil || code != 0 {
		t.Errorf("exit code %d, %v", code, err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
