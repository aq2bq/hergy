---
name: hergy
description: "Use when you start or close a team instance with hergy, write a hergy team template, or work inside an instance hergy started. The exact shape of every command and flag is in hergy cheat --ai (one command's page: hergy <command> --help); read it there."
---

# Working with hergy

Use hergy to choose a team template and read its agreement. Read `hergy cheat --ai` before starting or joining a team instance, and use `hergy <command> --help` for a command's syntax.

## Before you run one

Show the person a dry plan before starting a team instance or applying changes. Keep a starting command in the background and read its output so you can tell the person which pane needs an answer. Do not answer startup questions yourself, send keys, change trust settings, or move the person's focus.

Start settings work in the project's `.hergy/`; ask the person before changing `~/.config/hergy/`. Before removing a worktree, check its uncommitted changes and commits not in main. When a document is too long, look for duplicate or unnecessary rules before cutting meaning.

When displaying environment variables, pass one name per `printenv` call.

## Run a child team from your pane

When your task calls for a child team on the same Rex server, use your command
tool in your own registered parent pane. For this `hergy up --parent` launch,
you can proceed without waiting to show the person a dry plan. The rules above
for startup questions, sending keys, and trust settings still apply.

For example, from `studio`:

```sh
hergy up review -C ../other --as audit --parent studio
hergy status audit
hergy transcript audit
hergy down audit
```

Use `hergy tell @studio "<message>"` to hand work back to the parent, the
child’s default outside destination. Use `hergy tell human` in a child with a
parent only to reply to a person who started the conversation directly in a
member’s pane.
A linked team address goes to its entry member. Add a member name, as in
`@studio/writer`, to send to that member. Run `hergy tell` from your own pane
so hergy can identify the sender.


When a team has handed off to another team and its members are idle,
`hergy status` and Activity show that it is waiting for the other team. If the
recipient team stops or the teams are unlinked, the turn returns to the human.
