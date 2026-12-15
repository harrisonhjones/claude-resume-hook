# Builds claude-resume-hook and installs it for the current Windows user.
# Hook registration in ~/.claude/settings.json is described in README.md.
$ErrorActionPreference = 'Stop'
$dest = Join-Path $env:LOCALAPPDATA 'Programs\claude-resume-hook'
Push-Location $PSScriptRoot
try {
    go test ./...
    if ($LASTEXITCODE) { throw 'tests failed' }
    go build -trimpath -ldflags '-s -w' -o bin\claude-resume-hook.exe .
    if ($LASTEXITCODE) { throw 'build failed' }
    New-Item -ItemType Directory -Force $dest | Out-Null
    # Write a temp file and rename it over the old one, so a hook running
    # during the install never sees a half-written binary.
    $tmp = Join-Path $dest 'claude-resume-hook.exe.new'
    Copy-Item bin\claude-resume-hook.exe $tmp -Force
    Move-Item $tmp (Join-Path $dest 'claude-resume-hook.exe') -Force
    "Installed to $dest"
} finally { Pop-Location }
