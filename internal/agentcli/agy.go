package agentcli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/statefile"
)

const (
	agyConversation = "--conversation"
	rexAgyLauncher  = "__rex-agy"
)

var agy = Driver{
	instructions: agyInstructions,
	profile:      agyProfile,
	rexResume:    nativeRexResume("agy", agyConversation, rexAgyLauncher, agyRexRule, agyRexCommand),
	app:          agentkind.DeclareRexName("antigravity"), doneReply: readAgyReply, ready: agyReady,
	plan: planAgy, forget: forgetAgy, entry: launchEntry{name: rexAgyLauncher, run: runRexAgy},
	resume: nativeResume{agyConversation, findAgySessions}, transcript: readAgyTranscript,
	hook: Hook{
		wire: wireAgy, match: matchAgyHook, decode: decodeAgyHook, after: afterAgyTurn,
		response: "{\"decision\":\"stop\"}\n",
	},
}

func agyRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "agy", Detect: true,
		Command: []rexrules.Word{rexrules.Literal("agy"), rexrules.Literal(agyConversation), rexrules.UUID()},
		Flags: rexrules.Keep("--add-dir --agent --effort --log-file --mode --model --project --settings",
			"--dangerously-skip-permissions --no-server --sandbox"),
	}
}

func agyReady(state rexclient.Status, capture func() (string, error)) (rexclient.Status, error) {
	if state != rexclient.StatusBlocked {
		return state, nil
	}
	screen, err := capture()
	if err == nil && strings.Contains(screen, "Signing in...") {
		return rexclient.StatusAbsent, nil
	}
	return state, nil
}

func wireAgy(_ LaunchInput, _ string, _ Here) Signal {
	// The invocation gets its Stop hook after Rex reserves the attempt.
	return Signal{Wired: true}
}

func agyAttemptDir(stateDir, attempt string) string {
	return filepath.Join(stateDir, "rex-agy", strings.TrimSuffix(credentialName(attempt), ".json"))
}

func prepareAgyWorkspace(dir, command string) (string, error) {
	if err := makeRexAttemptDir(dir); err != nil {
		return "", err
	}
	if err := writeAgyHook(dir, command); err != nil {
		return "", errors.Join(err, forgetRexAttemptDir(dir))
	}
	return filepath.Join(dir, "workspace"), nil
}

func writeAgyHook(dir, command string) error {
	root, err := openPrivateRexDir(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	agents := filepath.Join("workspace", ".agents")
	if err := root.MkdirAll(agents, 0o700); err != nil {
		return err
	}
	hooks := map[string]map[string][]agyCommand{"hergy": {"Stop": {{Type: "command", Command: command}}}}
	return root.WriteFile(filepath.Join(agents, "hooks.json"), []byte(jsonText(hooks)), 0o600)
}

type agyCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

func planAgy(in Invocation) (Program, error) {
	delete(in.Env, EnvRexResumeToken)
	stateDir, err := statefile.DefaultDir()
	if err != nil {
		return Program{}, err
	}
	bin := launcherExecutable()
	command := shellWords(append(rexTurnEnv(stateDir, in.Generation, in.Attempt),
		bin, "turn-done", in.Instance, in.Member.Short)...)
	dir := agyAttemptDir(stateDir, in.Attempt)
	if _, err := prepareAgyWorkspace(dir, command); err != nil {
		return Program{}, err
	}
	return Program{
		Command: agyRexCommand(Here{Bin: bin, StateDir: stateDir}, in),
		Discard: func() error { return forgetRexAttemptDir(dir) },
	}, nil
}

func agyRexCommand(here Here, in Invocation) []string {
	args := []string{here.Bin, rexAgyLauncher, here.StateDir, in.Attempt}
	args = append(args, in.Member.ResumeArgs...)
	return append(args, append([]string{"--add-dir", filepath.Join(agyAttemptDir(here.StateDir, in.Attempt), "workspace")}, in.Member.Args...)...)
}

func forgetAgy(stateDir, attempt string) error {
	if attempt == "" {
		return nil
	}
	return errors.Join(forgetRexAttemptDir(agyAttemptDir(stateDir, attempt)), ForgetRexCredential(stateDir, attempt))
}

func runRexAgy(_ string, stateDir, attempt string, args []string) (int, error) {
	resumeArgs := args
	if len(args) >= 2 && args[0] == agyConversation {
		resumeArgs = args[2:]
	}
	err := execRexMember("agy", stateDir, attempt, args, resumeArgs)
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func matchAgyHook(fields hookFields) hookMatch {
	if fields.text("hookEventName") != "" {
		return nativeEvent
	}
	return noHookMatch
}

func decodeAgyHook(ctx context.Context, fields hookFields) (string, string, error) {
	id := fields.text("conversationId")
	if fields.text("hookEventName") != "Stop" || !transcript.IsUUID(id) || id != fields.text("rootConversationId") ||
		!hookValue[bool](fields, "fullyIdle") || fields.text("terminationReason") == "USER_CANCELED" {
		return "", "", ErrNotATurn
	}
	if fields.text("error") != "" {
		return "", id, nil
	}
	reply, err := readAgyReply(ctx, id)
	if err != nil {
		return "", id, nil
	}
	return reply, id, nil
}

func afterAgyTurn(saved SavedTurn) {
	if saved.Recorded {
		reportAgyTurn(saved, os.Getppid(), writeRexResumeFrame)
	}
}

func reportAgyTurn(saved SavedTurn, pid int, send func([]byte) bool) {
	args := []string{"agy", agyConversation}
	reportExecResume(saved.StateDir, saved.Attempt, args, saved.SessionID, pid, saved.At, send)
}

func agyBrain(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity-cli", "brain")
}

func readAgyReply(ctx context.Context, id string) (string, error) {
	home, _ := os.UserHomeDir()
	return transcript.LastAgyReply(ctx, agyBrain(home), id)
}

func readAgyTranscript(ctx context.Context, id string) (transcript.Records, error) {
	home, _ := os.UserHomeDir()
	return transcript.ReadAgy(ctx, agyBrain(home), id)
}

func findAgySessions(ctx context.Context, start SessionEnvironment, ids []string) (map[string]bool, error) {
	dir, err := sessionStorage(start, "", filepath.Join(".gemini", "antigravity-cli"), "conversations")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	found := make(map[string]bool)
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return found, err
		}
		if !transcript.IsUUID(id) {
			continue
		}
		info, err := root.Stat(id + ".db")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return found, err
		}
		if info.Mode().IsRegular() {
			found[id] = true
		}
	}
	return found, nil
}

const agyInstructionLimit = 24_000

var agyInstructions = systemInstructions{
	via:     "AGENTS.md (--add-dir)",
	refresh: instructions.NextTurn,
	unavailable: func(_ LaunchInput, body string) string {
		if len(body) > agyInstructionLimit {
			return "agy_size"
		}
		return ""
	},
	target: func(dir, attempt string) instructionFile {
		return instructionFile{dir: agyAttemptDir(dir, attempt), path: filepath.Join("workspace", "AGENTS.md")}
	},
}
