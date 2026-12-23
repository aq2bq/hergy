package harness

// Codex's launch defaults and its Rex resume report live together so the
// integration can be removed once Rex can report the conversation itself.
// https://github.com/aq2bq/home/issues/1

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
)

const codexUpdateSetting = "check_for_update_on_startup"

func codexDefaults(cwd string, profile []string) []string {
	var directory, update bool
	for i, arg := range profile {
		if arg == "--" {
			break
		}
		directory = directory || arg == "-C" || arg == "--cd" ||
			strings.HasPrefix(arg, "-C") || strings.HasPrefix(arg, "--cd=")
		key, _, ok := strings.Cut(codexConfigArg(profile, i), "=")
		update = update || (ok && strings.Trim(strings.TrimSpace(key), `"'`) == codexUpdateSetting)
	}
	var args []string
	if !directory && cwd != "" {
		args = append(args, "-C", cwd)
	}
	if !update {
		args = append(args, "-c", codexUpdateSetting+"=false")
	}
	return args
}

func codexConfigArg(args []string, i int) string {
	arg := args[i]
	if arg == "-c" || arg == "--config" {
		if i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	if value, ok := strings.CutPrefix(arg, "--config="); ok {
		return value
	}
	if value, ok := strings.CutPrefix(arg, "-c"); ok {
		return strings.TrimPrefix(value, "=")
	}
	return ""
}

// RexCodexLauncher is the internal process entry point before Codex takes the PTY.
const RexCodexLauncher = "__rex-codex"

// RexCodexProgram wraps the member's Codex command. The notify retains its
// run identity even when Rex restores the program into a new environment.
func RexCodexProgram(bin, stateDir, generation, attempt string, start *definition.Start) []string {
	member := *start
	member.Signal.Args = slices.Clone(start.Signal.Args)
	for i, arg := range member.Signal.Args {
		if notify, ok := strings.CutPrefix(arg, "notify="); ok {
			var hook []string
			if json.Unmarshal([]byte(notify), &hook) == nil && len(hook) > 0 {
				env := rexTurnEnv(stateDir, generation, attempt)
				member.Signal.Args[i] = "notify=" + jsonText(append(env, hook...))
			}
		}
	}
	return slices.Concat([]string{bin, RexCodexLauncher, stateDir, attempt}, member.StartArgs())
}

func runRexCodex(_ string, stateDir, attempt string, args []string) (int, error) {
	err := execRexMember("codex", stateDir, attempt, args, codexResumeFlags(args))
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func codexResumeFlags(args []string) []string {
	if len(args) >= 2 && args[0] == "resume" {
		return args[2:]
	}
	return args
}

// ReportRexCodexResume is best effort. The existing turn notification and
// session record stand even if the terminal cannot accept a resume report.
func ReportRexCodexResume(stateDir, attempt, id string, pid int, at time.Time) {
	reportRexCodexResume(stateDir, attempt, id, pid, at, writeRexResumeFrame)
}

func reportRexCodexResume(stateDir, attempt, id string, pid int, at time.Time, send func([]byte)) {
	reportExecResume(stateDir, attempt, []string{"codex", "resume", id}, id, pid, at, send)
}
