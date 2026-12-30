# hergy

English | [日本語](README.ja.md)

> [!NOTE]
>
> hergy is an experimental project. How you use it may change significantly for a while, and compatibility is not promised yet.

hergy is a small CLI, built on [gy](https://github.com/aq2bq/gy) and [Rex](https://www.superlogical.com/rex), for getting through highly uncertain work with a team of AI agents.

hergy is for people who want to build things with a team of AI agents, with as little effort as possible. Write in YAML who runs in which role on which model, and hergy starts a team instance with all its members at once.

## What hergy does, and what it doesn't

hergy reads the roster and agreement from a team template and uses them to start a team instance. The AI agent harnesses that vendors provide, such as Claude Code, Codex and OpenCode, are used as they are. Coordination between agents, status checks and startup use the terminal that hosts the team instance.
Needs, questions, requirements, acceptance criteria, decisions and the like that come up during a session are all recorded in gy and used from there.

For now, hergy aims to make putting a team together easy, by managing and running the roles and rules you set for your team as files.

## Specification

The [generated specification](docs/specification.md) lists every command, the
English and Japanese vocabulary, the four bounded contexts, and the main states
and constraints.

## Install

```sh
go install github.com/aq2bq/hergy@latest

# optional: install the hergy skill, so an AI agent can read it
npx skills add aq2bq/hergy
```

You also need [Rex](https://www.superlogical.com/rex) and the agent CLIs you use (`claude`, `codex`, `opencode` and so on).

### Telling the AI about hergy

Put a sentence like the following in a prompt or in AGENTS.md / CLAUDE.md so it gets across, and the AI agent reads the hergy skill before it starts or joins a team instance.

```
When you start or close a hergy team instance, write a hergy team template, or work inside an instance hergy started, read the hergy skill.
```

## Getting started

Start by writing a team template.

```sh
hergy new myteam
```

Run it in a Rex terminal block.

```sh
hergy up myteam --dry
hergy up myteam
```

Template members receive their role, team rules, and handoff instructions as
system instructions when the CLI supports it. Hergy starts the turn with a
short message that asks the member to read them and wait. It sends the full
instructions in chat when system delivery is unavailable or when Claude Code
or Codex resumes a conversation. Use `hergy show myteam` or
`hergy up myteam --dry` to see the full instructions, the startup message,
when updates take effect, and any fallback reason. Both commands accept
`--json` for these details.

Run `hergy apply --dry` to see how saved edits would reach running members.
Hergy updates the instruction file for agy and OpenCode. For Claude Code and
Codex it resumes the same conversation with the new instructions. In chat it
explains what changed and asks the member to continue its work, then sends the
full instructions. If hergy cannot verify the current conversation, the plan
explains why it cannot apply the edit and shows `hergy refresh` as a way to
start a fresh conversation.

Stop a team instance with `hergy down myteam`. Run the printed `next:` command or use
`hergy up myteam --resume` to resume the members' last recorded conversations in
this project. For an instance started with `--as <team>`, use the same name again.
Workers stay closed. Add `--dry` to see which members can resume and why the
others would start fresh. If no member can resume, the instance stays closed.

When unsure, read `hergy cheat` or `hergy <command> --help`. CLI output,
including the cheatsheet and help, is always in English. Use `--lang` or
`lang` in `config.yaml` to set the language for text sent to agents and
starter files from `hergy new`.

## Working across team instances

From a member's pane in `studio`, start the `review` template in another project as a child on the same Rex server.

```sh
hergy up review -C ../other --as audit --parent studio
hergy status audit
hergy transcript audit
hergy down audit
```

The child gets a separate Rex session. Use `--session` to choose its label. The
parent-child relation is set up before the first member prompt, so a child member
can hand work back with `hergy tell @studio "<message>"`. The parent is the
child's default outside destination. `hergy tell human` is accepted in a child
with a parent only while replying to a conversation started by direct input
in a member's pane.

Use `hergy link audit --parent studio` to link running instances, or
`hergy link audit --pair design` to connect peers. `hergy tell @audit` reaches
the first member named by a `human -> member` edge in `audit`'s `turns:`.
Use `hergy tell @audit/writer "<message>"` to address a specific member.
Use `hergy unlink audit studio` to remove the link.
`hergy status` and Activity show the linked team holding the turn and how
long the sender has been waiting when its agents are idle. The turn returns
to the human if the recipient team stops or the two teams are unlinked.
Stopping a parent leaves its children running. `hergy down` lists those children.

When messages are still waiting, `hergy status` shows the count for each
recipient, how long the oldest message has been waiting, and its reason.
The reason uses the watcher's saved checkpoint and can differ from the live
member status. A message in both the box and inbox counts once.
`hergy status --json` includes these rows under `undelivered`.

## A team template (team.yaml)

```yaml
version: 1
description: "which case this team template is meant for"
members:
  - name: lead
    role: lead
    profile: opus
workers:
  - from: lead
    purpose: research
    profile: opus
turns:
  - human -> lead
  - lead -> human
```

## profiles.yaml

Use the Profiles screen in `hergy serve` to choose a model, reasoning effort,
and fast mode for a supported agent. Model and effort fields accept custom
values as well as suggestions. Omit a key to use the CLI's own settings.

```yaml
version: 1
profiles:
  opus:
    kind: claude
    model: claude-opus-5-5
    effort: high
    fast: false
  dev:
    kind: opencode
    model: provider/model
    effort: medium
    args: ["--standalone"]
```

OpenCode requires a model when you set effort. Fast mode is available for
supported Claude and Codex models. Keep additional CLI options in `args` and
`env`. A key and a CLI option for the same setting produce a validation error.
For Claude, use inline JSON if you combine `--settings` with a `fast` key.

Existing profiles still launch with their written options. The editor moves
compatible options into the dedicated keys when you save. Hergy 0.17.1 and
earlier require the previous YAML form.

## What's next

- Show which member holds the turn (`hergy turn`)
- A fixed shape and a record for messages between members (`hergy pass`, `hergy log`)
- List the rules, and take one out to compare (`hergy rules`)
- Receive questions for the human (`hergy ask`)
- Promote settings (`hergy promote`)
- Nested teams, a TUI

## Contributing

Before you send a change, run `go run ./tools/check diff` once. It runs the
quick checks for the changes since the upstream, in about a minute, and names
the browser walks the change selects (`go run ./tools/check e2e tests/<name>.spec.ts`
runs those alone). CI runs every quality gate on every push, the browser walks
and the race detector among them. After fixing a failed gate, rerun that gate
only, unless the fix affects other gates. `go run ./tools/check -h` lists the checks.

## License

[MIT](LICENSE)
