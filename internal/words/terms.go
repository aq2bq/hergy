// Package words owns hergy's public operation rules and vocabulary. Renderers
// select records; they never restate an operation's facts.
package words

import "slices"

// TermID identifies a canonical concept in both languages.
type TermID string

// Term names one concept. Meaning is for maintainers, not display text.
type Term struct {
	ID                         TermID
	English, Japanese, Meaning string
}

// Wire names use their original spelling. team.yaml and teams/<name>/ store
// a team template. The YAML team key names that template. The state files
// describe team instances. CLI options such as --team and HTTP paths and
// fields such as /api/team and team keep their existing names. Their operation
// determines whether a name selects a template or an instance.
var terms = []Term{
	{ID: "team-instance-name", English: "team instance name", Japanese: "チームインスタンス名", Meaning: "the name a team instance goes by; --as changes it, and it is the first half of the agent name"},
	{ID: "team-template-name", English: "team template name", Japanese: "チームテンプレート名", Meaning: "the directory name under teams/ that holds team.yaml; the default team instance name"},
	{ID: "team-template", English: "team template", Japanese: "チームテンプレート", Meaning: "how one team instance is built: the folder under teams/ that holds team.yaml; of two templates with the same name, the project's own is the one used"},
	{ID: "team-instance", English: "team instance", Japanese: "チームインスタンス", Meaning: "one group started from a team template; it goes by the team instance name, and it is what runs on Rex"},
	{ID: "team-instance-relation", English: "team instance relation", Japanese: "チームインスタンスの関係", Meaning: "A parent-child or pair connection between two launches that ends when either launch ends. It provides the basis for tells between the launches."},
	{ID: "parent", English: "parent", Japanese: "親", Meaning: "The end of a parent-child relation that can have any number of children. It is the default outside destination for a member of the child with an edge to the human."},
	{ID: "child", English: "child", Japanese: "子", Meaning: "The end of a parent-child relation that can have at most one parent."},
	{ID: "pair", English: "pair", Japanese: "ペア", Meaning: "A connection between two equal launches. Each launch can have at most one pair."},
	{ID: "entry-member", English: "entry member", Japanese: "窓口のメンバー", Meaning: "The recipient of a tell addressed to the team instance without a member name. The first human-to-member edge under turns selects this member."},
	{ID: "description", English: "description", Japanese: "説明", Meaning: "what team.yaml's description: says: which case the team template is meant for. It is one line and required. The template list, a template's screen, the start sheet and hergy show read it; a team instance command's header, a team instance's tiles, a member's prompt and hergy apply's drift do not"},
	{ID: "member", English: "member", Japanese: "メンバー", Meaning: "In Staffing and Turn-taking, a participant in a running team instance, including a hired worker. In Settings, an entry in team.yaml's members, identified by its short name."},
	{ID: "member-name", English: "member name", Japanese: "メンバー名", Meaning: "The short name used to select a member. Settings takes it from members[].name. A worker gets its short name when hired. Reusing the name does not reuse the participation reference."},
	{ID: "agent-name", English: "agent name", Japanese: "エージェント名", Meaning: "The name seen by Rex and by agents, written as <team>-<member> or <team>-<worker>. The name selects a participant. An AgentRef identifies the placed invocation."},
	{ID: "worker", English: "worker", Japanese: "ワーカー", Meaning: "an agent a member hired with hergy hire, outside the roster"},
	{ID: "layer", English: "layer", Japanese: "層", Meaning: "one of the two settings roots: the project (<project>/.hergy) and outside it ($XDG_CONFIG_HOME/hergy). It stays inside hergy: it is not a word a person reads (I11)"},
	{ID: "project", English: "project", Japanese: "プロジェクト", Meaning: "the directory a team instance works in, known by its path; settings of its own, when it has any, stand in its .hergy; hergy serve lists projects by their paths and reads each together with the global settings"},
	{ID: "global", English: "global", Japanese: "グローバル", Meaning: "one of the two places a settings file stands in: プロジェクト (<project>/.hergy) or グローバル (~/.config/hergy). A screen writes it beside プロジェクト"},
	{ID: "place", English: "place", Japanese: "置き場所", Meaning: "the two settings roots a person names together: プロジェクト (<project>/.hergy) and グローバル (~/.config/hergy). It is the word a person reads for what layer says inside hergy; a screen's button names the place itself (the project's name, or グローバル), and a list draws a head for each place (d-e77c)"},
	{ID: "preferred", English: "preferred", Japanese: "優先", Meaning: "the mark on the project row when both the project and global places hold the same name; the project's profile, role document or team template is used"},
	{ID: "inactive", English: "inactive", Japanese: "無効", Meaning: "the mark on the global row when both the project and global places hold the same name; the global profile, role document or team template is not used because the project's is used"},
	{ID: "profile", English: "profile", Japanese: "プロファイル", Meaning: "a named engine (kind, args, env) in profiles.yaml"},
	{ID: "profile-name", English: "profile name", Japanese: "プロファイル名", Meaning: "the name under profiles: in profiles.yaml; what a member's or worker's profile: names"},
	{ID: "kind", English: "kind", Japanese: "kind", Meaning: "the kind of agent (エージェントの種類) a profile starts, for example claude, codex or opencode (hergy keeps no closed list); written in a profile, not on a member, and the Japanese text is kind too"},
	{ID: "role", English: "role", Japanese: "ロール", Meaning: "what a member acts as; the member reads that role's document"},
	{ID: "role-document", English: "role document", Japanese: "ロールの文書", Meaning: "one role's rule document, roles/<role>.md; every member of that role reads it"},
	{ID: "role-name", English: "role name", Japanese: "ロール名", Meaning: "the file name under roles/ without .md; what team.yaml's role: names"},
	{ID: "team-template-agreement", English: "team template agreement", Japanese: "チームテンプレートの規則", Meaning: "the rules a team template gives every member of a team instance, written in the template's own folder"},
	{ID: "shared-agreement", English: "shared agreement", Japanese: "全チームの規則", Meaning: "the rules hergy used to read for every team of one place, kept in agreement.yaml beside the teams; it is not read any more (d-31ad), and what is left stops the commands that build a prompt"},
	{ID: "human", English: "human", Japanese: "人間", Meaning: "The person at a team instance's boundary. A child with a parent can hand off to its local human during a dialogue started by direct input in a member pane. The human node in a template also identifies the entry member and the members that can offer a handoff to a parent or pair."},
	{ID: "turn", English: "turn", Japanese: "ターン", Meaning: "One period of work by one agent."},
	{ID: "holder", English: "holder", Japanese: "holder", Meaning: "The party that DisplayTurn shows as having the turn. The holder can be the human, a member, a worker, or a related team instance named by an @ address."},
	{ID: "hands-the-turn-to", English: "hands the turn to", Japanese: "ターンを渡す", Meaning: "The directed routing relation written as <a> -> <b> under team.yaml's turns and as <a> → <b> in a rule text. Turn-taking uses defined edges and the hire edges of actual workers when deciding handoffs."},
	{ID: "node", English: "node", Japanese: "ノード", Meaning: "A point in the Settings graph. It represents the human, a member named in the template, or a worker slot for a future hire."},
	{ID: "edge", English: "edge", Japanese: "エッジ", Meaning: "In Settings, a directed connection in the team template graph, either written under turns or derived from a worker slot. In Turn-taking, a DefinedEdge comes from the template and a HireEdge connects the hirer to one actual worker participation. Edges from or to the human also select the entry member or enable choices for a parent or pair."},
	{ID: "purpose", English: "purpose", Japanese: "目的", Meaning: "what a worker is hired for; workers: pairs each purpose with a member and a profile"},
	{ID: "system-instructions", English: "system instructions", Japanese: "システム指示", Meaning: "The full role, rules and coordination text hergy passes to a template member through its CLI's system instruction mechanism when available."},
	{ID: "bootstrap-prompt", English: "bootstrap prompt", Japanese: "起動時のメッセージ", Meaning: "The first chat message hergy sends at startup. It asks a member to read its system instructions and wait, carries the full instructions for fallback or a resume of a CLI that reads updated instructions on restart, or carries a worker's task."},
	{ID: "apply", English: "apply", Japanese: "反映", Meaning: "put a saved template's drift into the team instances running from it: hergy apply, the screens' 反映, POST /api/apply. Hergy chooses how to deliver the change: rewriting the system instruction file, restarting with the current conversation and sending the full instructions, sending the instructions in chat, starting a fresh process, or showing why the change cannot be applied"},
	{ID: "tell", English: "tell", Japanese: "伝える", Meaning: "Send one member a message with hergy tell. Members can also send to a related team instance by naming its entry member or an explicit member in an @ address."},
	{ID: "start", English: "start", Japanese: "起動", Meaning: "Begin a team instance with hergy up, or create a placement for a template member with hergy apply. When applying changes to an existing placement requires a replacement, the action is refresh."},
	{ID: "down", English: "down", Japanese: "終了する", Meaning: "End a team instance or one hired worker's participation with hergy down and close the panes owned by that target."},
	{ID: "stop", English: "stop", Japanese: "止める", Meaning: "end one member's current turn with hergy stop; use this for a member's turn, not a team instance"},
	{ID: "refresh", English: "refresh", Japanese: "起動し直し", Meaning: "Replace a member's agent with a fresh invocation in a new pane at the same position, then close the old pane. The new agent starts with an empty conversation."},
	{ID: "reprompt", English: "reprompt", Japanese: "送り直し", Meaning: "send a member the full role, rules and coordination text in chat, keeping its conversation, with a preamble saying what changed when the template changed"},
	{ID: "status", English: "status", Japanese: "状態", Meaning: "The hergy status view of the team instance. It presents live observations for template members and workers, then shows whether the team instance is waiting on the human or another team instance."},
	{ID: "waiting-for-permission", English: "waiting for permission", Japanese: "許可待ち", Meaning: "The display label for Rex blocked. Staffing handles questions during startup. Turn-taking accounts for the permission wait while the agent is working on a turn."},
	{ID: "handed", English: "waiting for a reply", Japanese: "人間の返事待ち", Meaning: "The display state when the human holds the turn and the team instance is waiting for a reply."},
	{ID: "waiting-for-team", English: "waiting for another team", Japanese: "別のチームの返事待ち", Meaning: "The display state when a watching team instance has handed the turn to a related team instance, and none of its agents is working or waiting for permission."},
	{ID: "working", English: "working", Japanese: "仕事中", Meaning: "A live Rex observation that a member's agent is working. Team instance activity also considers permission waits and the projected holder when it classifies a team instance."},
	{ID: "idle", English: "idle", Japanese: "待機中", Meaning: "A live Rex observation that a member's agent is at rest, shown for Rex idle or done. Turn-taking uses separate evidence to decide whether a turn ended."},
	{ID: "not-running", English: "not running", Japanese: "動いていない", Meaning: "The display state for a member in the template when no live agent is observed."},
	{ID: "stalled", English: "stalled", Japanese: "止まっている", Meaning: "The team instance activity shown when no agent is working or waiting for permission and no watcher confirms the human or another team instance holds the turn."},
	{ID: "workspace", English: "workspace", Japanese: "ワークスペース", Meaning: "a Rex session: the set of tabs a team instance's tab is opened in; one workspace holds one team instance"},
	{ID: "agent", English: "agent", Japanese: "エージェント", Meaning: "One invocation placed in a pane. It remains the same agent when Rex restores its process. A replacement by hergy is a different agent."},
	{ID: "prompt", English: "prompt", Japanese: "プロンプト", Meaning: "the text hergy composes from a team template and hands a member or a worker; the first one handed is the 初期プロンプト"},
	{ID: "topology", English: "topology", Japanese: "トポロジー", Meaning: "the part of a team template that says who is in the template and who hands the turn to whom (roster, contact, turns, workers), as against its rules; the team template screen's tab that draws it"},
	{ID: "cheatsheet", English: "cheatsheet", Japanese: "チートシート", Meaning: "hergy cheat's text; --ai prints the agent's one"},
	{ID: "flag", English: "flag", Japanese: "オプション", Meaning: "a --word on the command line"},
	{ID: "rule", English: "rule", Japanese: "規則", Meaning: "A rule in a current Markdown role or team template agreement is part of the document. The legacy YAML format represented each rule with its own ID and text."},
	{ID: "rule-note", English: "note", Japanese: "メモ", Meaning: "a legacy YAML note retained in the migration backup; current documents have no separate note field"},
	{ID: "origin", English: "origin", Japanese: "由来", Meaning: "where a rule came from: an incident, an instruction, or another rule it was derived from"},
	{ID: "reason", English: "reason", Japanese: "理由", Meaning: "why a rule is there; written as why, and sent unless send_why is false"},
	{ID: "in-prompt", English: "in the prompt", Japanese: "プロンプトに含める", Meaning: "The legacy YAML setting that controls whether a rule is included in a member's prompt. An omitted rule keeps its ID, origin, and checks in that format."},
	{ID: "check", English: "check", Japanese: "検証方法", Meaning: "how a rule is shown to have been kept: a report field or a test"},
	{ID: "report-shape", English: "report shape", Japanese: "報告の形", Meaning: "the fields of one report, written under reports"},
	{ID: "incident", English: "incident", Japanese: "インシデント", Meaning: "something that went wrong and put a rule there; one kind of origin"},
	{ID: "activity", English: "activity", Japanese: "アクティビティ", Meaning: "how a running team stands now: who is waiting on the human, what needs deciding, and why it is stopped"},
	{ID: "launch-record", English: "launch record", Japanese: "起動記録", Meaning: "A launch's projection for persistence. A failed write leaves the launch facts as they were. History uses the launch reference to identify the recorded run."},
	{ID: "undo", English: "undo", Japanese: "取り消す", Meaning: "take back the one operation just made (the notice's 取り消す and ⌘Z); a change already saved is not brought back by it"},
	{ID: "revert", English: "revert", Japanese: "元に戻す", Meaning: "throw away every change not saved in this panel and write the file's own text again (the save band's 元に戻す)"},
	{ID: "settings-check", English: "settings check", Japanese: "設定の検査", Meaning: "the result of checking the settings; the CLI remains hergy validate"},
	{ID: "revision-number", English: "revision", Japanese: "改訂番号", Meaning: "a document management number not sent to the agent, separate from the format version"},
	{ID: "size-guide", English: "provisional size guide", Japanese: "暫定の目安", Meaning: "the character meter line; exceeding it does not prohibit saving or starting"},
	{ID: "running-column", English: "Running", Japanese: "状態と操作", Meaning: "the column of the team templates list that says whether a team instance of that template is running, and starts or stops it"},
	{ID: "find", English: "Find", Japanese: "探す", Meaning: "the field in the band that finds running team instances, team templates, workspaces, members, roles, rules and profiles across the listed projects and the global settings"},
	{ID: "waiting-for-the-human", English: "waiting for the human", Japanese: "人間を待っている", Meaning: "the group at the top of the activity screen: members waiting for permission and members that handed the turn to the human"},
	{ID: "headquarters", English: "headquarters", Japanese: "本部", Meaning: "hergy serve reading every project listed under projects: in the global config.yaml (d-73fc). The screens use it in the sheet's title 本部に並べるプロジェクト / Projects in the headquarters and in the notice about an unlisted project, and nowhere else"},
	{ID: "launch", English: "launch", Japanese: "launch", Meaning: "One run of a team, from up through down."},
	{ID: "hire", English: "hire", Japanese: "hire", Meaning: "One worker hire recorded by Staffing, with the worker name, time, hirer, and purpose. The task is not part of the saved hire facts."},
	{ID: "receipt", English: "receipt", Japanese: "receipt", Meaning: "One prompt submission and its result."},
	{ID: "conversation", English: "conversation", Japanese: "会話", Meaning: "An agent CLI’s native session, referred to as a conversation in Staffing."},
	{ID: "session", English: "session", Japanese: "セッション", Meaning: "A Rex session. Hergy uses this term within the Rex boundary and calls it a workspace elsewhere."},
	{ID: "replacement", English: "replacement", Japanese: "replacement", Meaning: "The exchange of a member’s current agent for a new one. Refresh, the refresh action in apply, and recovery share this concept."},
	{ID: "recovery", English: "recovery", Japanese: "recovery", Meaning: "Tracking whether one member of a launch can work again after a Rex server restart."},
	{ID: "handoff", English: "handoff", Japanese: "handoff", Meaning: "One transfer of work to a member. It begins with a tell or a hire, belongs to the recipient’s participation, and always reaches an outcome."},
	{ID: "question", English: "question", Japanese: "質問", Meaning: "A request from hergy to a member that has finished a turn, asking who should receive the text. Hergy offers waiting senders first, then template destinations and the hirer. A member with an edge to the human can also choose its parent or pair. In a child with a parent, the question offers the local human only during direct human dialogue."},
	{ID: "message", English: "message", Japanese: "メッセージ", Meaning: "One body of text for a member, submitted by a member or an outside party through hergy tell or routed through a question. It can be boxed, delivered, or left undelivered."},
	{ID: "plan", English: "plan", Japanese: "plan", Meaning: "A proposed action for each member. The existing apply plan records Start, Refresh, Reprompt, or Cannot together with whether there is a change."},
	{ID: "outside", English: "outside", Japanese: "outside", Meaning: "A party involved in turn-taking that is outside the launch. It can be the human, a member of another team instance, or an unregistered pane. A member of another team instance can hold the turn or wait for a reply. The display uses the team address when available."},
	{ID: "roster", English: "roster", Japanese: "名簿", Meaning: "The ordered list of members written in the team template."},
	{ID: "participation", English: "participation", Japanese: "participation", Meaning: "A member’s or hired worker’s current participation in a launch."},
	{ID: "invocation", English: "invocation", Japanese: "invocation", Meaning: "An invocation is one start of an agent by hergy. Each start request gets one ID, and the invocation becomes an agent when it is placed in a pane. It remains the same invocation until hergy replaces it with another, even if the process in that pane changes, as when Rex restores the process after a server restart."},
	{ID: "box", English: "box", Japanese: "box", Meaning: "A box is an ordered list of messages that have yet to be delivered because the recipient cannot receive them now. It belongs to the recipient's participation and survives agent replacement. A message from another team instance always passes through the recipient's box."},
	{ID: "watcher", English: "watcher", Japanese: "watcher", Meaning: "A watcher is a hergy turns process attached to one launch. Several can run for the same team instance, and only the one holding its inbox lock reads cross-team messages from that inbox. A watcher reads Rex state and turn-done and tell notices and carries out the decisions of Staffing, Recovery, and Turn-taking."},
}

// Text returns a term in the requested language, falling back to English.
func (id TermID) Text(lang string) string {
	for _, term := range terms {
		if term.ID == id {
			if lang == "ja" {
				return term.Japanese
			}
			return term.English
		}
	}
	panic("unknown term: " + string(id))
}

// Terms returns a copy of the canonical glossary in declaration order.
func Terms() []Term { return slices.Clone(terms) }
