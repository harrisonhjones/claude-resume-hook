# claude-resume-hook

A Claude Code hook that speaks OSC 7577, so a terminal that supports it can bring Claude sessions back after the
terminal is lost to a reboot or a crash.

With OSC 7577, a program tells its terminal, ahead of time and with a signed escape sequence, how to resume itself; the
terminal relaunches that command if the terminal is lost. Claude Code doesn't send one, so this hook does it on
Claude's behalf:

| Event | What the hook does |
|---|---|
| SessionStart (startup, resume, `/clear`, compact) | Reports `<claude> --resume <session id>` and the session's folder |
| SessionEnd, reason `prompt_input_exit`, `logout`, or `clear` | Sends a clear: the person ended it, so the terminal comes back as a plain shell |
| Any other SessionEnd (signal, shutdown, crash) | Does nothing, so the report survives and the session comes back |

It only acts in terminals that support OSC 7577 (the `OSC7577_TOKEN` environment variable is set), always exits 0,
and takes tens of milliseconds.

**Terminal support.** Nothing is specific to one terminal: the report is plain OSC 7577, and the report's owner is
found from the session leader (Linux) or from the processes on the terminal's console (Windows). It has been tested
with herdr-core 0.1.23 on Windows.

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

Prebuilt binaries for Linux and Windows (amd64 and arm64) are attached to each
[release](https://github.com/harrisonhjones/claude-resume-hook/releases), with `checksums.txt`.

## CI and releases

- **CI** (`.github/workflows/ci.yml`) runs on every pull request: `gofmt`, `go vet` and staticcheck for both Linux and
  Windows, `go test` on Ubuntu and Windows, and a build of every release binary (`scripts/build.sh`, uploaded as an
  artifact).
- **Releases** (`.github/workflows/on-push-to-main.yml`): each push to `main` runs CI, then tags the next version from
  the Conventional Commit messages (`feat` → minor, `!`/`BREAKING` → major, anything else → patch) and publishes a
  GitHub Release with the binaries, `checksums.txt`, and notes from `scripts/release-notes.sh`. Pushing a `vX.Y.Z` tag
  releases that exact version. Nothing is released until a first tag exists.
- Dependabot keeps the pinned actions and Go modules current, weekly.

## How it works

1. **Find the Claude** (`tree.go`). Walk up from the hook process, skip non-Claude processes, and take the first unbroken
   run of `claude`/`claude.exe` processes. The top of the run must be the terminal's first process or directly under it,
   otherwise it's a nested Claude (for example `claude -p` from a tool) and the hook does nothing.
   - Windows: there are no session leaders, so the hook attaches to the top Claude's console and lists the processes
     on it. Walking up from Claude while the parent is still on that console ends at the terminal's first process; any
     wrapper in between (such as a terminal's resume launcher) is passed over. A nested Claude runs on the hidden
     console of Claude's tool shell, which has no window and whose first process is a child of Claude; either one
     rejects it.
   - Linux: the terminal's first process is the session leader.
2. **Pick the owner**: the terminal's first process. That's the shell when Claude runs under one (it outlives Claude),
   otherwise Claude.
3. **Build the command**: `<claude> --resume <session id>`, nothing else. The flags Claude was started with (model,
   permission mode, settings, added folders) are not carried over: telling flag values apart from the opening prompt
   would need a copy of Claude's CLI definition that goes stale as the CLI changes. Sessions started with `-p`/`--print`
   or `--no-session-persistence` report nothing (`argv.go`).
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

Check the terminal's stored resume records. In herdr-core, `terminals.json` (Windows:
`%LOCALAPPDATA%\herdr-core\default\terminals.json`) shows each terminal's `resume.words`: one record per owner pid with
`argv` and `reported_cwd`. After a clear, the record's `argv` is empty.

## Limits

- Terminals without an `OSC7577_TOKEN` (in herdr-core, those created before 0.1.23) can't receive reports. Reopen them.
- Sessions already running when the hook is installed report at their next start event (`/clear`, compact, resume).
- A Claude that exits while its shell lives on isn't a lost terminal, so the terminal won't restore it.
- The Linux code builds and passes the unit tests, but hasn't been run on a Linux machine yet.
