// hergy's opencode plugin (r-378e). hergy writes this directory into its own
// state directory and names it in OPENCODE_CONFIG_CONTENT's "plugins" when it
// starts an opencode member with --standalone; the person's ~/.config/opencode
// is not touched and is read as before.
// When a root session's execution ends, it calls `hergy turn-done <team>
// <member>` with the turn's text, so hergy's watcher hands the turn on without
// reading the pane.
import { spawn } from "node:child_process"
import { constants } from "node:fs"
import { open } from "node:fs/promises"

export default {
  id: "hergy.turns",
  async setup(ctx) {
    const bin = process.env.HERGY_BIN
    const team = process.env.HERGY_TEAM
    const member = process.env.HERGY_MEMBER
    if (!bin || !team || !member) return
    const reports = process.env.HERGY_OPENCODE_REPORTS
    const report = async (id) => {
      try {
        const pipe = await open(reports, constants.O_WRONLY | constants.O_NONBLOCK)
        try {
          await pipe.writeFile(id + "\n")
        } finally {
          await pipe.close()
        }
      } catch {}
    }
    const texts = new Map()
    const controller = new AbortController()
    const isRoot = async (sessionID) => {
      try {
        const s = await ctx.session.get({ sessionID })
        const info = s && (s.data || s)
        if (info && info.id) return !info.parentID
        return !process.env.HERGY_REX_ATTEMPT
      } catch {
        return !process.env.HERGY_REX_ATTEMPT
      }
    }
    const send = (text, sessionID) => {
      try {
        const child = spawn(bin, ["turn-done", team, member], { stdio: ["pipe", "ignore", "ignore"] })
        child.on("error", () => {})
        child.stdin.end(JSON.stringify({ source: "opencode", last_assistant_message: text, session_id: sessionID }))
      } catch {}
    }
    ;(async () => {
      try {
        for await (const ev of ctx.event.subscribe({ signal: controller.signal })) {
          const d = ev.data || ev.properties || {}
          if (reports && ev.type === "session.created" && d.info?.id && !d.info.parentID) {
            await report(d.info.id)
          }
          const id = d.sessionID
          if (!id) continue
          if (ev.type === "session.execution.started") {
            texts.set(id, [])
            if (reports && await isRoot(id)) await report(id)
          } else if (ev.type === "session.text.ended") {
            texts.set(id, (texts.get(id) || []).concat(d.text || ""))
          } else if (ev.type.startsWith("session.execution.")) {
            const text = (texts.get(id) || []).join("\n")
            texts.delete(id)
            if (await isRoot(id)) send(text, id)
          }
        }
      } catch {}
    })()
    return () => controller.abort()
  },
}
