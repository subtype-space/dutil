package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// gets set by the CI process, otherwise defaults to 'dev'
var (
	Version = "dev"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	arg := ""
	if len(os.Args) > 2 {
		arg = os.Args[2]
	}
	extra := []string{}
	if len(os.Args) > 3 {
		extra = os.Args[3:]
	}

	switch cmd {
	case "-v", "--version", "version":
		fmt.Println(Version)
		return
	case "build":
		build(arg, extra...)
	case "cmd", "command":
		command(arg, extra...)
	case "down":
		runCompose(arg, "down", extra...)
	case "log", "logs":
		log(arg, extra...)
	case "inspect":
		key := ""
		if len(os.Args) > 3 {
			key = os.Args[3]
		}
		inspect(arg, key)
	case "net", "network", "networks":
		network()
	case "ps", "psg":
		runPS(arg)
	case "prune":
		prune(arg)
	case "pull":
		pull(arg, extra...)
	case "rebuild":
		rebuild(arg)
	case "reload":
		reload(arg)
	case "self-update":
		if err := selfUpdate(); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			if errors.Is(err, os.ErrPermission) {
				fmt.Fprintf(os.Stderr, "try running with sudo\n")
			}
			os.Exit(1)
		}
	case "shell", "sh", "bash":
		shell(arg)
	case "up":
		runCompose(arg, "up", extra...)
	case "upd":
		runCompose(arg, "upd", extra...)
	case "upgrade":
		upgrade(arg)
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", cmd)
		usage()
		os.Exit(1)
	}
}

// ==================================================================
// composeArgs builds the shared `docker compose [-f file]` prefix.
func composeArgs(file string) []string {
	args := []string{"compose"}
	if file != "" {
		args = append(args, "-f", file)
	}
	return args
}

// requireComposePlugin exits gracefully if the docker compose v2 plugin
// isn't installed, since these commands don't support the legacy
// docker-compose v1 binary.
func requireComposePlugin() {
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		fmt.Fprintf(os.Stderr, "docker compose (v2 plugin) not found; install it to use this command\n")
		os.Exit(1)
	}
}

// generic run function to execute docker commands to CLI
func run(name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// ============================================================
// self update section
func selfUpdate() error {
	tag, err := getLatestRelease()
	if err != nil {
		return fmt.Errorf("unable to check for latest release: %w", err)
	}
	if tag == Version {
		fmt.Fprintf(os.Stdout, "Already running the latest version: %s\n", Version)
		return nil
	}

	fmt.Fprintf(os.Stdout, "Updating dutil from %s to %s...\n", Version, tag)
	url := fmt.Sprintf("https://github.com/subtype-space/dutil/releases/download/%s", tag)
	// get system architecture
	goos := runtime.GOOS
	goarch := runtime.GOARCH
	assetName := fmt.Sprintf("dutil-%s-%s", goos, goarch)
	fullURL := fmt.Sprintf("%s/%s", url, assetName)

	client := &http.Client{
		Timeout: 2 * time.Minute,
	}
	resp, err := client.Get(fullURL)
	if err != nil {
		return fmt.Errorf("unable to download latest release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download latest release: %s", resp.Status)
	}

	// get path of current installation release
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("unable to get current executable path: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return fmt.Errorf("unable to evaluate symlinks for executable path: %w", err)
	}

	out, err := os.CreateTemp(filepath.Dir(exe), "dutil-update-*")
	if err != nil {
		return fmt.Errorf("unable to create temporary file: %w", err)
	}
	// does nothing after a successful rename, the temp file is gone by then
	defer os.Remove(out.Name())
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	if err != nil {
		return fmt.Errorf("unable to write to temporary file: %w", err)
	}

	err = os.Chmod(out.Name(), 0755)
	if err != nil {
		return fmt.Errorf("unable to set executable permission: %w", err)
	}

	err = os.Rename(out.Name(), exe)
	if err != nil {
		return fmt.Errorf("unable to replace current binary: %w", err)
	}

	fmt.Fprintf(os.Stdout, "Successfully updated dutil to version %s\n", tag)
	return nil
}

func getLatestRelease() (string, error) {
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	url := fmt.Sprintf("https://github.com/subtype-space/dutil/releases/latest")
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		return "", fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	location := resp.Header.Get("Location")
	if location == "" {
		return "", fmt.Errorf("no Location header in response")
	}

	parts := strings.Split(location, "/")
	if len(parts) == 0 {
		return "", fmt.Errorf("invalid Location header: %s", location)
	}

	return parts[len(parts)-1], nil
}

//============================================================

func build(file string, extra ...string) {
	requireComposePlugin()
	args := append(composeArgs(file), "build")
	args = append(args, extra...)
	run("docker", args...)
}

// inspectFormat maps a shorthand inspect key to a `docker inspect --format`
// Go template. ok is false for an unrecognized key.
func inspectFormat(key string) (format string, ok bool) {
	switch key {
	case "ports":
		return `{{range $p, $c := .NetworkSettings.Ports}}{{$p}} -> {{if $c}}{{(index $c 0).HostIp}}:{{(index $c 0).HostPort}}{{else}}(none){{end}}{{"\n"}}{{end}}`, true
	case "volumes", "mounts":
		return `{{range .Mounts}}{{.Source}} -> {{.Destination}}{{"\n"}}{{end}}`, true
	case "env":
		return `{{range .Config.Env}}{{.}}{{"\n"}}{{end}}`, true
	case "ip":
		return `{{.NetworkSettings.IPAddress}}`, true
	case "image":
		return `{{.Config.Image}}`, true
	case "status", "state":
		return `{{.State.Status}}`, true
	default:
		return "", false
	}
}

func inspect(container, key string) {
	if container == "" {
		fmt.Fprintf(os.Stderr, "no container name\n")
		return
	}
	format, ok := inspectFormat(key)
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown inspect key: %s\n", key)
		fmt.Fprintf(os.Stderr, "available inspection keys: ports|volumes|mounts|env|ip|image|status|state\n")
		return
	}
	run("docker", "inspect", "--format", format, container)
}

func log(container string, extra ...string) {
	if container == "" {
		fmt.Fprintf(os.Stderr, "no container name\n")
		return
	}
	// be script friendly, send both stdout and stderr to stdout in case someone wants to pipe it or something
	os.Stderr = os.Stdout
	args := append([]string{"logs", "-f"}, extra...)
	args = append(args, container)
	run("docker", args...)
}

func network() {
	run("docker", "network", "ls")
}

// pruneArgs maps a prune type to its `docker ... prune` args. ok is false
// for an unrecognized pruneType.
func pruneArgs(pruneType string) (args []string, ok bool) {
	switch pruneType {
	case "containers":
		return []string{"container", "prune", "-f"}, true
	case "images":
		return []string{"image", "prune", "-f"}, true
	case "volumes":
		return []string{"volume", "prune", "-f"}, true
	case "all":
		// -f left out deliberately to allow user confirmation
		return []string{"system", "prune", "-a"}, true
	default:
		return nil, false
	}
}

func prune(pruneType string) {
	args, ok := pruneArgs(pruneType)
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown prune type: %s\n", pruneType)
		return
	}
	run("docker", args...)
}

func pull(file string, extra ...string) {
	requireComposePlugin()
	args := append(composeArgs(file), "pull")
	args = append(args, extra...)
	run("docker", args...)
}

func rebuild(file string) {
	requireComposePlugin()
	args := composeArgs(file)
	run("docker", append(args, "build")...)
	run("docker", append(args, "down")...)
	run("docker", append(args, "up", "-d")...)
}

func reload(file string) {
	requireComposePlugin()
	args := composeArgs(file)
	run("docker", append(args, "down")...)
	run("docker", append(args, "up", "-d")...)
}

func runCompose(file, subcmd string, extra ...string) {
	requireComposePlugin()
	args := composeArgs(file)
	if subcmd == "upd" {
		args = append(args, "up", "-d")
	} else {
		args = append(args, subcmd)
	}
	args = append(args, extra...)
	run("docker", args...)
}

// psArgs builds the args for `docker ps -a`, optionally filtered by name.
func psArgs(filter string) []string {
	args := []string{"ps", "-a"}
	if filter != "" {
		args = append(args, "-f", "name="+filter)
	}
	return args
}

func runPS(filter string) {
	run("docker", psArgs(filter)...)
}

// commandArgs builds the args for a detached `docker exec` in container.
func commandArgs(container string, cmd []string) []string {
	return append([]string{"exec", "-d", container}, cmd...)
}

func command(container string, cmd ...string) {
	if container == "" {
		fmt.Fprintf(os.Stderr, "no container name\n")
		return
	}
	run("docker", commandArgs(container, cmd)...)
}

func shell(container string) {
	if container == "" {
		fmt.Fprintf(os.Stderr, "no container name\n")
		return
	}

	if exec.Command("docker", "exec", container, "/bin/bash", "-c", "exit").Run() == nil {
		fmt.Fprintf(os.Stdout, "starting bash shell in %s...\n", container)
		run("docker", "exec", "-it", container, "/bin/bash")
		return
	}

	if exec.Command("docker", "exec", container, "/bin/sh", "-c", "exit").Run() == nil {
		fmt.Fprintf(os.Stdout, "%s: /bin/bash not found, falling back to /bin/sh\n", container)
		run("docker", "exec", "-it", container, "/bin/sh")
		return
	}

	fmt.Fprintf(os.Stderr, "unable to spawn shell in %s\n", container)
}

func upgrade(file string) {
	requireComposePlugin()
	args := composeArgs(file)
	run("docker", append(args, "pull")...)
	run("docker", append(args, "down")...)
	run("docker", append(args, "up", "-d")...)
}

func usage() {
	fmt.Print(`usage: dutil <command> [file|container]

commands:
  build [optional:file] [flags]	docker compose build. Supports flags such as --no-cache
  cmd|command <name> [args]		run a command in a container (detached)
  down [optional:file] [flags]	docker compose down
  inspect <name> <key>			shorthand docker inspect lookup; keys are: ports, volumes, env, ip, image, or status
  log|logs <name>   			follow logs for a container. Supports -t, --since, and parameters used in 'docker logs'
  net|network       			list docker networks
  ps [name]         			list containers, optionally filtered by name
  prune <type>      			docker prune; type is containers, images, volumes, or all
  pull [optional:file] [flags]	docker compose pull
  rebuild [optional:file]    	docker compose build, down, up -d
  reload [optional:file]     	docker compose down, up -d
  self-update	   				download and replace dutil with the latest release. Replaces dev builds!
  shell <name>      			open a shell in a container (/bin/bash with /bin/sh fallback)
  up [optional:file] [flags]  	docker compose up (attached)
  upd [optional:file] [flags] 	docker compose up -d (detached)
  upgrade [optional:file]    	pull, down, up -d
  version           			print the dutil version
`)
}
