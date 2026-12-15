# claude-resume-hook

A Claude Code hook that lets herdr-core (0.1.23 and later) bring Claude sessions back
after a terminal is lost to a reboot, a crash, or its holder process dying.

herdr-core relaunches a kept terminal's program only if the program reported, ahead of time, how to resume itself, with
a signed OSC 7577 escape sequence. Claude Code doesn't send one, so this hook does it on Claude's behalf:

| Event | What the hook does |
|---|---|
| SessionStart (startup, resume, `/clear`, compact) | Reports `<claude> <user's flags> --resume <session id>` and the session's folder |
| SessionEnd, reason `prompt_input_exit`, `logout`, or `clear` | Sends a clear: the person ended it, so the terminal comes back as a plain shell |
| Any other SessionEnd (signal, shutdown, crash) | Does nothing, so the report survives and the session comes back |

It only acts inside herdr-core terminals (the `OSC7577_TOKEN` environment variable is set), always exits 0, and takes
tens of milliseconds.

## Install (Windows)

```powershell
.\install.ps1   # runs tests, builds, copies to %LOCALAPPDATA%\Programs\claude-resume-hook\
```

Then add to `~/.claude/settings.json` (forward slashes: Claude Code runs hooks through Git Bash):

```json
"hooks": {
  "SessionStart": [{ "hooks": [{ "type": "command", "timeout": 5,
    "command": "C:/Users/<you>/AppData/Local/Programs/claude-resume-hook/claude-resume-hook.exe start" }] }],
  "SessionEnd": [{ "hooks": [{ "type": "command", "timeout": 5,
    "command": "C:/Users/<you>/AppData/Local/Programs/claude-resume-hook/claude-resume-hook.exe end" }] }]
}
```

On Linux, `go build -o ~/.local/bin/claude-resume-hook .` and register the same two commands.

## How it works

1. **Find the Claude** (`tree.go`). Walk up from the hook process, skip non-Claude processes, and take the first unbroken
   run of `claude`/`claude.exe` processes. The top of the run must be the terminal's first process or directly under it,
   otherwise it's a nested Claude (for example `claude -p` from a tool) and the hook does nothing.
   - Windows: the terminal's first process is a child of `herdr-core hold`. `herdr-core __resume` launchers (present in
     restored terminals) are skipped.
   - Linux: the terminal's first process is the session leader.
2. **Pick the owner**: the terminal's first process. That's the shell when Claude runs under one (it outlives Claude),
   otherwise Claude.
3. **Rebuild the command** (`argv.go`) from the top Claude's command line. Keep the user's flags with their values,
   parsing values the way Claude's CLI does: one value, several values (`--add-dir a b`), or an optional value
   (`--debug hooks`). Drop the prompt, everything after `--`, and session-selection flags (`-c`, `-r`, `--resume`,
   `--session-id`, `--fork-session`, `-w`/`--worktree`, `--tmux`, `--from-pr`, `--teleport`, `--cloud`, `--bg`,
   `--desktop`). Add `--resume <id>`. Print mode and `--no-session-persistence` report nothing.
   - Program path: Windows uses the command line's first argument if it's absolute, named `claude.exe`, and exists, then
     the image path under the same checks, otherwise `claude.exe`. This avoids recording a `claude.exe.bak` left by an
     auto-update. Linux uses the first argument if absolute, otherwise `claude`.
4. **Sign** (`osc.go`): `pid=<owner>:time=<unix>:argv=<b64>,<b64>…[:cwd=<b64>]` or `…:clear=1`, then
   `:mac=<hex sha256(body + ":" + token)>`, framed as `ESC ]7577; … ESC \`. At most 2048 bytes and 64 arguments.
5. **Write** it to the terminal in one call.
   - Windows (`proc_windows.go`): free the hook's hidden console, `AttachConsole(owner)`, write to `CONOUT$`,
     `FreeConsole`.
   - Linux (`proc_linux.go`): open `/proc/<owner>/fd/0`, check it's a tty, write. If the owner fails, both fall back to
     the nearest Claude.

Subagent events (payload has `agent_id`) and payloads without a `session_id` are ignored. A UTF-8 BOM on the payload is
stripped.

## Logs

Every report, clear, kept record, and failure is logged with the session id, owner, and `HC_TERMINAL_ID`:

- Windows: `%LOCALAPPDATA%\claude-resume-hook\hook.log`
- Linux: `$XDG_STATE_HOME/claude-resume-hook/hook.log` (default `~/.local/state/…`)
- Override with `CLAUDE_RESUME_HOOK_LOG`. The log rolls to `hook.log.old` at 1 MiB.

## Verify

herdr-core's `terminals.json` (Windows: `%LOCALAPPDATA%\herdr-core\default\terminals.json`) shows each terminal's
`resume.words`: one record per owner pid with `argv` and `reported_cwd`. After a clear, the record's `argv` is empty.

## Limits

- Terminals created before herdr-core 0.1.23 have no token. Reopen them.
- Sessions already running when the hook is installed report at their next start event (`/clear`, compact, resume).
- A Claude that exits while its shell lives on isn't a lost terminal, so herdr-core won't restore it.
- The Linux code builds and passes the unit tests, but hasn't been run on a Linux machine yet.
