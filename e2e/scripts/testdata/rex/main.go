// Command rex emulates the calls hergy's browser fixtures make to Rex.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type object = map[string]any

type agent struct {
	Label string `json:"name"`
	Kind  string `json:"agent"`
	State string `json:"agent_status"`
	Block string `json:"pane_id"`
	Tab   string `json:"tab_id"`
	Title string `json:"terminal_title_stripped"`
	At    string `json:"status_at"`
}

type tab struct {
	ID      string `json:"tab_id"`
	Label   string `json:"label"`
	Session string `json:"workspace_id"`
}

type session struct {
	ID    string `json:"session_id"`
	Label string `json:"label"`
}

type changes struct {
	Sessions []session
	Tabs     []tab
	Agents   []agent
	Closed   []string
}

func id(kind, label string) string {
	if strings.HasPrefix(label, kind+":") {
		return label
	}
	h := fmt.Sprintf("%x", sha256.Sum256([]byte(label)))
	return kind + ":" + h[:8] + "-" + h[8:12] + "-7" + h[13:16] + "-8" + h[17:20] + "-" + h[20:32]
}

func read[T any](path string) (result T) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return result
	}
	check(err)
	check(json.Unmarshal(data, &result))
	return result
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func send(result any) {
	check(json.NewEncoder(os.Stdout).Encode(result))
}

func args() (flags, program []string) {
	args := os.Args[1:]
	first := 0
	for first < len(args) && (strings.HasPrefix(args[first], "--autostart=") || strings.HasPrefix(args[first], "--color=")) {
		first++
	}
	flags = args[first:]
	if end := slices.Index(flags, "--"); end >= 0 {
		flags, program = flags[:end], flags[end+1:]
	}
	return flags, program
}

func flag(flags []string, key string) string {
	if i := slices.Index(flags, key); i >= 0 && i+1 < len(flags) {
		return flags[i+1]
	}
	return ""
}

func or(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

type fixture struct {
	dir      string
	data     changes
	agents   []agent
	tabs     []tab
	sessions []session
}

func openFixture(root string) fixture {
	dir := filepath.Join(root, "rex")
	agents := read[struct{ Result struct{ Agents []agent } }](filepath.Join(dir, "agents.json"))
	tabs := read[struct{ Result struct{ Tabs []tab } }](filepath.Join(dir, "tabs.json"))
	spaces := read[struct {
		Result struct {
			Workspaces []struct {
				ID    string `json:"workspace_id"`
				Label string `json:"label"`
			}
		}
	}](filepath.Join(dir, "workspaces.json"))
	data := read[changes](filepath.Join(dir, "created.json"))
	sessions := []session{{ID: id("session", "w1"), Label: "main"}}
	if spaces.Result.Workspaces != nil {
		sessions = nil
		for _, workspace := range spaces.Result.Workspaces {
			sessions = append(sessions, session{ID: id("session", workspace.ID), Label: workspace.Label})
		}
	}
	return fixture{dir, data, append(agents.Result.Agents, data.Agents...), append(tabs.Result.Tabs, data.Tabs...), append(sessions, data.Sessions...)}
}

func (f fixture) save() {
	data, err := json.Marshal(f.data)
	check(err)
	writeFixture(filepath.Join(f.dir, "created.json"),data)
}

func writeFixture(path string,data []byte){
	temp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	check(os.WriteFile(temp, data, 0o600))
	check(os.Rename(temp, path))
}

func (f fixture) findAgent(block string) agent {
	for _, row := range f.agents {
		if id("block", row.Block) == block && !slices.Contains(f.data.Closed, block) {
			return row
		}
	}
	return agent{}
}

func (f fixture) view(current string) object {
	windows := []object{}
	label := ""
	for _, row := range f.sessions {
		if row.ID == current {
			label = row.Label
		}
	}
	for _, row := range f.tabs {
		window := id("window", row.ID)
		if id("session", or(row.Session, "w1")) != current || slices.Contains(f.data.Closed, window) {
			continue
		}
		blocks := []object{}
		for _, member := range f.agents {
			block := id("block", member.Block)
			if member.Tab == row.ID && !slices.Contains(f.data.Closed, block) {
				blocks = append(blocks, object{"block_id": block, "label": member.Label})
			}
		}
		windows = append(windows, object{"window_id": window, "label": row.Label, "layers": []object{{"blocks": blocks}}})
	}
	return object{"session_id": current, "label": label, "windows": windows}
}

func (f *fixture) run(flags, program []string, current, block string) {
	label := flag(flags, "--label")
	window := f.findAgent(block).Tab
	if window == "" {
		window = id("window", current+"/"+label)
		f.data.Tabs = append(f.data.Tabs, tab{ID: window, Label: label, Session: current})
	}
	pane := id("block", fmt.Sprintf("%s/%s/%d", current, label, len(f.data.Agents)))
	kind := "codex"
	for _, candidate := range []string{"claude", "opencode"} {
		if slices.Contains(program, candidate) {
			kind = candidate
		}
	}
	if i := slices.Index(program, "hergy-rex"); i >= 0 && i+1 < len(program) {
		// A real Rex terminal removes the single-use environment before exec.
		_ = os.Remove(program[i+1])
	}
	f.data.Agents = append(f.data.Agents, agent{Label: label, Kind: kind, State: "idle", Block: pane, Tab: window})
	f.save()
	send(object{"window_id": window, "block_ids": []string{pane}})
}

func body() object {
	data, err := io.ReadAll(os.Stdin)
	check(err)
	var reply object
	if len(data) != 0 {
		check(json.Unmarshal(data, &reply))
	}
	return reply
}

func value(request object, key string) string {
	text, _ := request[key].(string)
	return text
}

func (f *fixture) api(flags []string, current string) {
	switch {
	case slices.Contains(flags, "session.view"):
		send(f.view(current))
		return
	case slices.Contains(flags, "session.set_window_label"):
		request := body()
		for i, row := range f.data.Tabs {
			if row.ID == value(request, "window_id") {
				f.data.Tabs[i].Label = value(request, "label")
			}
		}
		f.save()
	case slices.Contains(flags, "session.close_window"), slices.Contains(flags, "block.close"):
		request := body()
		f.data.Closed = append(f.data.Closed, or(value(request, "window_id"), value(request, "block_id")))
		f.save()
	}
	send(object{})
}

func blockResult(flags []string, member agent) object {
	app := or(member.Kind, "codex")
	owner := object{"pid": 31, "name": app}
	switch {
	case slices.Contains(flags, "process"):
		if member.Label == "" {
			return object{"last_exit": object{"exit_code": 0}}
		} else {
			return object{"foreground": owner}
		}
	case slices.Contains(flags, "program_status"):
		records := []object{}
		if member.Label != "" {
			if app == "claude" {
				app = "claude-code"
			}
			at := or(member.At, or(os.Getenv("HERGY_E2E_NOW"), "2026-10-21T00:30:00+09:00"))
			records = append(records, object{"app": app, "owner": owner, "state": or(member.State, "idle"), "title": member.Title, "updated_at": at})
		}
		return object{"records": records}
	default:
		return object{}
	}
}

func (f fixture) screen(member agent) []byte {
	for _, path := range []string{filepath.Join(f.dir, member.Label+".shown"), filepath.Join(f.dir, "screens", member.Label+".txt")} {
		data, err := os.ReadFile(path)
		if err == nil {
			return data
		}
	}
	return nil
}

func main() {
	flags, program := args()
	if len(flags) == 0 {
		os.Exit(2)
	}
	root := os.Getenv("REX_FIXTURE")
	if !filepath.IsAbs(root) {
		os.Exit(2)
	}
	current := or(flag(flags, "-s"), id("session", "w1"))
	block := flag(flags, "-b")
	f := openFixture(root)
	member := f.findAgent(block)
	switch flags[0] {
	case "fixture-control":
		serveControl(root, os.Getenv("REX_SERVER"))
	case "ls":
		send(object{"sessions": f.sessions})
	case "new":
		row := session{ID: id("session", flags[1]), Label: flags[1]}
		f.data.Sessions = append(f.data.Sessions, row)
		f.save()
		send(row)
	case "run":
		f.run(flags, program, current, block)
	case "api":
		f.api(flags, current)
	case "block":
		send(blockResult(flags, member))
	case "do":
		text := value(body(), "text")
		if member.Label != "" && text != "" {
			writeFixture(filepath.Join(f.dir,member.Label+".shown"),[]byte(text))
		}
		fmt.Println("hergy:submitted\nhergy:received")
	case "capture":
		if screen := f.screen(member); member.Label != "" && screen != nil {
			_, err := os.Stdout.Write(screen)
			check(err)
		} else {
			os.Exit(1)
		}
	default:
		send(object{})
	}
}
