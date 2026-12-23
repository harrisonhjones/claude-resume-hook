# claude-resume-hook

A Claude Code hook that speaks OSC 7577, so a terminal that supports it can bring Claude sessions back after the
terminal is lost to a reboot or a crash.

With OSC 7577, a program tells its terminal, ahead of time and with a signed escape sequence, how to resume itself; the
terminal relaunches that command if the terminal is lost. Claude Code doesn't send one, so this hook does it on
Claude's behalf:

| Event | What the hook does |
|---|---|
| SessionStart (startup, resume, `/clear`, compact) | Reports `<claude> <options> --resume <session id>` and the session's folder |
| SessionEnd, reason `prompt_input_exit` or `logout` | Sends a clear: the person ended it, so the terminal comes back as a plain shell |
| Any other SessionEnd (`/clear`, signal, shutdown, crash) | Does nothing, so the report survives and the session comes back. After `/clear`, the new session's report replaces it |

It only acts in terminals that support OSC 7577 (the `OSC7577_TOKEN` environment variable is set, or recoverable as
[below](#hiding-the-token-from-every-tool-optional)), always exits 0,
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
3. **Build the command**: `<claude> <carried options> --resume <session id>` (`argv.go`).
   - Carried options come from a short allowlist of options that shape the session: model, effort, permission mode and
     `--dangerously-skip-permissions`, settings, agents, plugins, MCP configs, tool lists, added folders, and name.
     Both `--opt value` and `--opt=value` are kept.
   - Any other option is dropped and the words after it are skipped like prompt words, so a stale allowlist only drops
     an option. The log names each dropped option (name only, since a value may be a secret). Options that pick a
     session (`--resume`, `--continue`, `--session-id`, `--fork-session`) or a worktree are never carried.
   - The allowlist can be changed without a new release; see [Carried options](#carried-options).
   - If the report with carried options is over the OSC 7577 limits (2048 bytes, 64 arguments) or has a control
     character, the hook sends `<claude> --resume <session id>` alone: a report the terminal rejects would remove the
     record.
   - Sessions started with `-p`/`--print` or `--no-session-persistence` report nothing.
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

**Token hiding.** OSC 7577 asks a reporter to keep the token from the programs it starts, so they can't report in its
place. On every start event the hook appends `unset OSC7577_TOKEN` to `$CLAUDE_ENV_FILE`, which Claude sources before
each Bash tool command. The hook itself still gets the token (hooks run with Claude's own environment). PowerShell tool
commands, MCP servers, and other hooks still inherit it.

### Hiding the token from every tool (optional)

To keep the token from PowerShell tool commands, MCP servers, and other hooks too, blank it in
`~/.claude/settings.json`:

```json
"env": { "OSC7577_TOKEN": "" }
```

Claude Code applies this to its own environment, so every program it starts sees an empty token, this hook included.
When the hook's own `OSC7577_TOKEN` is set but empty (as this setting leaves it; an unset variable means the terminal
doesn't support OSC 7577), it reads the token from the owner process instead: the terminal's first process, which started before Claude
could blank anything for it. A non-empty token in the hook's own environment is always used as before, so the setting
is optional. The log notes `token read from owner process environment` and never the token.

- Linux: `/proc/<owner>/environ`, the environment the owner started with.
- Windows: the owner's process environment block (`NtQueryInformationProcess`, `ReadProcessMemory`), as the owner holds it
  now. This needs the owner to run as the same user.
- **Limit: when Claude itself is the owner** (the terminal runs `claude` directly, with no shell), Claude blanks its own
  environment. On Linux the owner's startup environment still has the token, so this works. On Windows the block is
  rewritten, so the token is gone and the hook can't sign: it logs that and sends nothing. Use the setting only where a
  shell (or other wrapper) starts Claude on Windows, or leave it out and rely on the Bash-tool part above.
- A 32-bit (WOW64) owner is read through its 64-bit environment block; this isn't verified.

## Carried options

The built-in allowlist is in `argv.go`. To change it without a new release, for example when a Claude update adds an
option you want carried or removes one on the list, create `options.json`:

- Windows: `%LOCALAPPDATA%\claude-resume-hook\options.json`
- Linux: `$XDG_CONFIG_HOME/claude-resume-hook/options.json` (default `~/.config/…`)
- Override with `CLAUDE_RESUME_HOOK_OPTIONS`.

```json
{
  "add":    { "flag": ["--new-flag"], "one": ["--new-value-opt"], "many": ["--new-list-opt"], "noReport": [] },
  "remove": { "one": ["--name", "-n"] }
}
```

| List | Options that | Example |
|---|---|---|
| `flag` | never take a value | `--verbose` |
| `one` | take one value, `--opt v` or `--opt=v` | `--model` |
| `many` | take every following word up to the next option | `--add-dir a b` |
| `noReport` | make the session not worth reporting | `--print` |

- Removals apply first, then additions. Adding a name to one list takes it out of the others.
- Built-in `noReport` entries can't be removed, and options that pick a session or a worktree can't be added to a
  carry list. Those entries are skipped with a warning.
- The file is read on every start event, so a change applies from the next session start (or `/clear`). A missing file
  changes nothing; an unreadable or invalid one leaves the built-in lists. Problems go to the log.
- `claude-resume-hook options` prints the file's path, any warnings, and the lists in effect.

When a restored session comes back without an option, look for `dropped options not in the allowlist` in the log.
When it fails with "unknown option", remove that option.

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
- If a Claude update removes or renames an allowlisted option, a session started with it fails to resume ("unknown
  option") until that option is removed in `options.json` or `argv.go`.
