package main

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestComposeArgs(t *testing.T) {
	tests := []struct {
		name string
		file string
		want []string
	}{
		{"no file", "", []string{"compose"}},
		{"with file", "docker-compose.dev.yml", []string{"compose", "-f", "docker-compose.dev.yml"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := composeArgs(tt.file)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("composeArgs(%q) = %v, want %v", tt.file, got, tt.want)
			}
		})
	}
}

func TestPsArgs(t *testing.T) {
	tests := []struct {
		name   string
		filter string
		want   []string
	}{
		{"no filter", "", []string{"ps", "-a"}},
		{"with filter", "web", []string{"ps", "-a", "-f", "name=web"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := psArgs(tt.filter)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("psArgs(%q) = %v, want %v", tt.filter, got, tt.want)
			}
		})
	}
}

func TestCommandArgs(t *testing.T) {
	tests := []struct {
		name      string
		container string
		cmd       []string
		want      []string
	}{
		{"no extra args", "web", nil, []string{"exec", "-d", "web"}},
		{"with extra args", "web", []string{"npm", "run", "migrate"}, []string{"exec", "-d", "web", "npm", "run", "migrate"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := commandArgs(tt.container, tt.cmd)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("commandArgs(%q, %v) = %v, want %v", tt.container, tt.cmd, got, tt.want)
			}
		})
	}
}

func TestPruneArgs(t *testing.T) {
	tests := []struct {
		pruneType string
		wantArgs  []string
		wantOK    bool
	}{
		{"containers", []string{"container", "prune", "-f"}, true},
		{"images", []string{"image", "prune", "-f"}, true},
		{"volumes", []string{"volume", "prune", "-f"}, true},
		{"all", []string{"system", "prune", "-a"}, true},
		{"bogus", nil, false},
		{"", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.pruneType, func(t *testing.T) {
			gotArgs, gotOK := pruneArgs(tt.pruneType)
			if gotOK != tt.wantOK {
				t.Fatalf("pruneArgs(%q) ok = %v, want %v", tt.pruneType, gotOK, tt.wantOK)
			}
			if !reflect.DeepEqual(gotArgs, tt.wantArgs) {
				t.Errorf("pruneArgs(%q) args = %v, want %v", tt.pruneType, gotArgs, tt.wantArgs)
			}
		})
	}
}

func TestInspectFormat(t *testing.T) {
	tests := []struct {
		key    string
		wantOK bool
	}{
		{"ports", true},
		{"volumes", true},
		{"mounts", true},
		{"env", true},
		{"ip", true},
		{"image", true},
		{"status", true},
		{"state", true},
		{"bogus", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			gotFormat, gotOK := inspectFormat(tt.key)
			if gotOK != tt.wantOK {
				t.Fatalf("inspectFormat(%q) ok = %v, want %v", tt.key, gotOK, tt.wantOK)
			}
			if tt.wantOK && gotFormat == "" {
				t.Errorf("inspectFormat(%q) returned an empty format", tt.key)
			}
		})
	}
}

// captureStderr runs f and returns whatever it wrote to os.Stderr.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()

	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w

	f()

	w.Close()
	os.Stderr = old

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("io.Copy: %v", err)
	}
	return buf.String()
}

// captureStdout runs f and returns whatever it wrote to os.Stdout.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()

	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w

	f()

	w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("io.Copy: %v", err)
	}
	return buf.String()
}

func TestLogNoContainer(t *testing.T) {
	out := captureStderr(t, func() { log("") })
	if !strings.Contains(out, "no container name") {
		t.Errorf("log(\"\") stderr = %q, want it to mention a missing container name", out)
	}
}

func TestCommandNoContainer(t *testing.T) {
	out := captureStderr(t, func() { command("") })
	if !strings.Contains(out, "no container name") {
		t.Errorf("command(\"\") stderr = %q, want it to mention a missing container name", out)
	}
}

func TestShellNoContainer(t *testing.T) {
	out := captureStderr(t, func() { shell("") })
	if !strings.Contains(out, "no container name") {
		t.Errorf("shell(\"\") stderr = %q, want it to mention a missing container name", out)
	}
}

func TestPruneUnknownType(t *testing.T) {
	out := captureStderr(t, func() { prune("bogus") })
	if !strings.Contains(out, "unknown prune type: bogus") {
		t.Errorf("prune(\"bogus\") stderr = %q, want it to mention the unknown type", out)
	}
}

func TestInspectNoContainer(t *testing.T) {
	out := captureStderr(t, func() { inspect("", "env") })
	if !strings.Contains(out, "no container name") {
		t.Errorf("inspect(\"\", \"env\") stderr = %q, want it to mention a missing container name", out)
	}
}

func TestInspectUnknownKey(t *testing.T) {
	out := captureStderr(t, func() { inspect("web", "bogus") })
	if !strings.Contains(out, "unknown inspect key: bogus") {
		t.Errorf("inspect(\"web\", \"bogus\") stderr = %q, want it to mention the unknown key", out)
	}
}

// TestUsageListsEveryCommand guards against usage() drifting out of sync
// with the command switch in main(): every case there (besides -v/--version,
// which "version" already covers, and the sh/bash shell aliases) must have
// its primary name documented in usage()'s output.
func TestUsageListsEveryCommand(t *testing.T) {
	out := captureStdout(t, usage)

	commands := []string{
		"build", "cmd", "down", "inspect", "log", "net", "ps", "prune",
		"pull", "rebuild", "reload", "shell", "up", "upd", "upgrade", "version",
	}
	for _, cmd := range commands {
		if !strings.Contains(out, cmd) {
			t.Errorf("usage() output is missing command %q", cmd)
		}
	}
}
