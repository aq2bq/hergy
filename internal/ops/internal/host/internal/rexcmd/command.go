// Package rexcmd runs the Rex CLI without exposing subprocesses to the terminal model.
package rexcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

func run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	bin, err := rexExecutable()
	if err != nil {
		return nil, err
	}
	//nolint:gosec // G204: call the resolved Rex executable directly with protocol arguments.
	cmd := exec.CommandContext(ctx, bin, append([]string{"--autostart=false", "--color=never"}, args...)...)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return out, fmt.Errorf("rex %s: %s: %w", args[0], bytes.TrimSpace(stderr.Bytes()), err)
	}
	return out, nil
}

func rexExecutable() (string, error) {
	if dir := os.Getenv("REX_BIN_DIR"); filepath.IsAbs(dir) {
		if bin, err := exec.LookPath(filepath.Join(dir, "rex")); err == nil {
			return bin, nil
		}
	}
	if bin, err := exec.LookPath("rex"); err == nil {
		return bin, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return exec.LookPath(filepath.Join(home, "Library", "Application Support", "com.superlogical.rex", "RexServer",
		"Versions", "Current", "Rex Server.app", "Contents", "MacOS", "rex"))
}

// Endpoint resolves the local control socket used by Rex.
func Endpoint(ctx context.Context) (string, error) {
	if endpoint := os.Getenv("REX_SERVER"); endpoint != "" {
		return endpoint, nil
	}
	data, err := run(ctx, nil, "server", "status", "--json")
	if err != nil {
		return "", err
	}
	var server struct{ Endpoint string }
	err = json.Unmarshal(data, &server)
	return server.Endpoint, err
}

// NewSession opens an empty session.
func NewSession(ctx context.Context, label, dir string) ([]byte, error) {
	return run(ctx, nil, "new", label, "--cwd", dir, "--json")
}

// RunPane starts a command in a window or split.
func RunPane(ctx context.Context, session, cwd, label, anchor, direction string, share float64, program []string) ([]byte, error) {
	args := []string{"run", "-s", session, "-c", cwd, "--label", label, "--keep-open", "--focus=false", "--shell=none", "--json"}
	if anchor != "" {
		args = append(args, "-b", anchor, "--split", direction, "--ratio", strconv.FormatFloat(share, 'f', 0, 64))
	}
	return run(ctx, nil, append(append(args, "--"), program...)...)
}

// Submit sends the prompt transaction to a pane.
func Submit(ctx context.Context, input []byte, session, block string, timeout int, program string) ([]byte, error) {
	return run(ctx, input, "do", "-s", session, "-b", block, "--args", "-", "--for", strconv.Itoa(timeout)+"ms", "--fail-fast", "-e", program)
}

// Escape sends the Escape key to a pane.
func Escape(ctx context.Context, session, block string) error {
	_, err := run(ctx, nil, "send-key", "-s", session, "-b", block, "escape")
	return err
}

// Focus moves Rex focus to a block.
func Focus(ctx context.Context, session, block string) error {
	return writeAPI(ctx, session, "session.focus_block", map[string]any{"block_id": block})
}

// NameWindow changes a window’s label.
func NameWindow(ctx context.Context, session, window, label string) error {
	return writeAPI(ctx, session, "session.set_window_label", map[string]any{"window_id": window, "label": label})
}

// Resize changes the ratio of the split between two blocks.
func Resize(ctx context.Context, session, direction, before, after string, ratio float64) error {
	return writeAPI(ctx, session, "session.resize_pane", map[string]any{"direction": direction, "before_block_id": before, "after_block_id": after, "ratio": ratio})
}

// CloseBlock closes one block in a session.
func CloseBlock(ctx context.Context, session, block string) error {
	return writeAPI(ctx, session, "block.close", map[string]any{"block_id": block})
}

// Destroy closes a session.
func Destroy(ctx context.Context, session string) error {
	_, err := run(ctx, nil, "kill", session)
	return err
}

func writeAPI(ctx context.Context, session, method string, input map[string]any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	_, err = run(ctx, body, "api", "call", "-s", session, method, "-")
	return err
}
