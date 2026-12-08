# Checks the built Windows release files. The release workflow runs it with PowerShell 7 on a Windows runner, from a checkout of the tagged commit.
# Usage: pwsh scripts/verify/windows.ps1 -Dist DIST -Arch amd64|arm64 -Out OUT
#   Dist  folder with the release files and SHA256SUMS
#   Out   folder for the screenshot and the logs (the workflow uploads it)
# One line per check: "pass: ...", "skip: ... (reason)" or "FAIL: ...". The exit status is 1 if any line is FAIL.
param(
    [Parameter(Mandatory)][string]$Dist,
    [Parameter(Mandatory)][ValidateSet('amd64', 'arm64')][string]$Arch,
    [Parameter(Mandatory)][string]$Out
)
$ErrorActionPreference = 'Continue'
$script:failed = $false
function Pass($m) { Write-Host "pass: $m" }
function Skip($m) { Write-Host "skip: $m" }
function Fail($m) { Write-Host "FAIL: $m"; $script:failed = $true }
# Check: a step that throws is a FAIL, and the next step still runs
function Check($name, [scriptblock]$body) { try { & $body } catch { Fail "${name}: $($_.Exception.Message)" } }

$Dist = (Resolve-Path $Dist).Path
New-Item -ItemType Directory -Force $Out | Out-Null
$Out = (Resolve-Path $Out).Path
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$work = Join-Path ([IO.Path]::GetTempPath()) ("sbcheck-" + [guid]::NewGuid())
New-Item -ItemType Directory $work | Out-Null

$zipFile = Get-ChildItem $Dist -Filter "stillboard-*-windows-$Arch.zip" | Select-Object -First 1
if (-not $zipFile) { Write-Host "FAIL: no zip for $Arch in $Dist"; exit 1 }
$V = $zipFile.Name -replace '^stillboard-', '' -replace "-windows-$Arch\.zip$", ''
$setupName = "stillboard-setup-$V-$Arch.exe"
Write-Host "version $V, arch $Arch"

$golden = Join-Path $repo 'cmd\stillboard\testdata\render-800x480.png'
$agentsJson = Join-Path $repo 'board\testdata\agents.json'
$installDir = Join-Path $env:LOCALAPPDATA 'Programs\stillboard'
$uninstallKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.cr2007.stillboard'
$startLnk = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\stillboard.lnk'

# RenderCheck label exe: paint the test board, compare with the golden file
function RenderCheck($label, $exe) {
    $png = Join-Path $work 'render.png'
    Remove-Item $png -ErrorAction SilentlyContinue
    $p = Start-Process $exe -ArgumentList 'render', '-agents', "`"$agentsJson`"", '-at', '2026-12-07T14:32:00Z', '-o', "`"$png`"" `
        -Wait -PassThru -RedirectStandardError (Join-Path $work 'render.err')
    if ($p.ExitCode -ne 0) { Fail "${label}: render exited with $($p.ExitCode): $((Get-Content (Join-Path $work 'render.err') -Raw -ErrorAction SilentlyContinue))"; return }
    if ((Get-FileHash $png).Hash -eq (Get-FileHash $golden).Hash) { Pass "${label}: the render is the same as the golden file" }
    else { Copy-Item $png (Join-Path $Out "render-$($label -replace '\W', '_').png"); Fail "${label}: the render differs from the golden file" }
}

# 1. hashes
$sums = @{}
Get-Content (Join-Path $Dist 'SHA256SUMS') | ForEach-Object { $f = $_ -split '\s+', 2; if ($f.Count -eq 2) { $sums[$f[1].TrimStart('*')] = $f[0] } }
foreach ($f in @($setupName, $zipFile.Name, 'install.ps1')) {
    Check "SHA256SUMS $f" {
        $path = Join-Path $Dist $f
        if (-not (Test-Path $path)) { Fail "SHA256SUMS: $f is missing from Dist"; return }
        if (-not $sums.ContainsKey($f)) { Fail "SHA256SUMS: $f is not listed"; return }
        if ((Get-FileHash $path -Algorithm SHA256).Hash -eq $sums[$f]) { Pass "SHA256SUMS: $f" } else { Fail "SHA256SUMS: the hash of $f does not match" }
    }
}

# 2. the zip: PE type, version info, render
$zipDir = Join-Path $work 'zip'
Check 'zip' {
    Expand-Archive (Join-Path $Dist $zipFile.Name) $zipDir
    $exe = Join-Path $zipDir 'stillboard.exe'
    if (-not (Test-Path $exe)) { Fail 'zip: stillboard.exe is not in the zip'; return }
    Pass 'zip: Expand-Archive'
    $bytes = [IO.File]::ReadAllBytes($exe)
    $pe = [BitConverter]::ToInt32($bytes, 0x3C)
    $machine = [BitConverter]::ToUInt16($bytes, $pe + 4)
    $want = if ($Arch -eq 'amd64') { 0x8664 } else { 0xAA64 }
    if ($machine -eq $want) { Pass ("PE: machine type 0x{0:X4} matches $Arch" -f $machine) } else { Fail ("PE: machine type 0x{0:X4}, want 0x{1:X4}" -f $machine, $want) }
    $pv = (Get-Item $exe).VersionInfo.ProductVersion
    if ($pv -eq $V) { Pass "exe: ProductVersion is $pv" } else { Fail "exe: ProductVersion is '$pv', want $V" }
    RenderCheck 'zip' $exe
}

# 3. silent install
$setup = Join-Path $Dist $setupName
Check 'install' {
    $p = Start-Process $setup -ArgumentList '/S' -Wait -PassThru
    if ($p.ExitCode -ne 0) { Fail "install: setup exited with $($p.ExitCode)"; return }
    Pass 'install: setup /S'
    $exe = Join-Path $installDir 'stillboard.exe'
    if (Test-Path $exe) { Pass 'install: stillboard.exe is in the per-user folder' } else { Fail 'install: stillboard.exe is not in the per-user folder'; return }
    if (Test-Path $uninstallKey) { Pass 'install: the uninstall key is in HKCU' } else { Fail 'install: the uninstall key is missing' }
    if (Test-Path $startLnk) { Pass 'install: the Start menu shortcut exists' } else { Fail 'install: the Start menu shortcut is missing' }
    RenderCheck 'installed' $exe

    # 4. app smoke test: WebView2 with a debug port, 20 s alive
    $env:WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS = '--remote-debugging-port=9222'
    $app = Start-Process $exe -ArgumentList 'app' -PassThru -RedirectStandardError (Join-Path $work 'app.err') -RedirectStandardOutput (Join-Path $work 'app.out')
    Remove-Item Env:WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS
    $clock = [Diagnostics.Stopwatch]::StartNew()
    $open = $false
    while ($clock.Elapsed.TotalSeconds -lt 30 -and -not $app.HasExited) {
        try { $c = [Net.Sockets.TcpClient]::new('127.0.0.1', 9222); $c.Close(); $open = $true; break } catch { Start-Sleep -Milliseconds 500 }
    }
    if ($open) { Pass 'app: the WebView2 debug port is open' } else { Fail 'app: the WebView2 debug port did not open in 30 s' }
    $attach = Join-Path $repo 'frontend\e2e\attach-webview2.ts'
    if (-not $open) { }
    elseif (-not (Test-Path $attach)) { Skip 'app: webview screenshot (frontend/e2e/attach-webview2.ts does not exist)' }
    elseif (-not (Get-Command bun -ErrorAction SilentlyContinue)) { Skip 'app: webview screenshot (bun is not installed)' }
    else {
        & bun $attach 'http://127.0.0.1:9222' (Join-Path $Out 'webview2.png') *>&1 | Out-File (Join-Path $Out 'attach-webview2.txt')
        if ($LASTEXITCODE -eq 0 -and (Test-Path (Join-Path $Out 'webview2.png'))) { Pass 'app: webview screenshot saved' } else { Fail "app: attach-webview2.ts exited with $LASTEXITCODE (see attach-webview2.txt)" }
    }
    while ($clock.Elapsed.TotalSeconds -lt 20) { Start-Sleep -Milliseconds 500 }
    if ($app.HasExited) { Fail "app: it stopped early with status $($app.ExitCode)" } else { Pass 'app: still running after 20 s' }
    if (-not $app.HasExited) { $null = $app.CloseMainWindow(); Start-Sleep 2; if (-not $app.HasExited) { Stop-Process -Id $app.Id -Force } }
    Start-Sleep 2
    $err = (Get-Content (Join-Path $work 'app.err') -Raw -ErrorAction SilentlyContinue) -replace '([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}', 'XX:XX:XX:XX:XX:XX' -replace [regex]::Escape($env:USERPROFILE), '~'
    Set-Content (Join-Path $Out 'app-stderr.txt') $err
    if ($err -cmatch 'panic|fatal|Exception 0x|SIGSEGV') { Fail 'app: a crash line in stderr (see app-stderr.txt)' } else { Pass 'app: no crash line in stderr' }

    # 5. uninstall; _?= keeps the uninstaller in place, so -Wait waits for the real end
    $p = Start-Process (Join-Path $installDir 'Uninstall.exe') -ArgumentList '/S', "_?=$installDir" -Wait -PassThru
    if ($p.ExitCode -ne 0) { Fail "uninstall: exit code $($p.ExitCode)" }
    if (-not (Test-Path $exe)) { Pass 'uninstall: stillboard.exe is gone' } else { Fail 'uninstall: stillboard.exe is still there' }
    if (-not (Test-Path $uninstallKey)) { Pass 'uninstall: the registry key is gone' } else { Fail 'uninstall: the registry key is still there' }
    if (-not (Test-Path $startLnk)) { Pass 'uninstall: the Start menu shortcut is gone' } else { Fail 'uninstall: the Start menu shortcut is still there' }
    Remove-Item -Recurse -Force $installDir -ErrorAction SilentlyContinue
}

# 6. Defender
$mp = Join-Path $env:ProgramFiles 'Windows Defender\MpCmdRun.exe'
if (-not (Test-Path $mp)) { Skip 'defender: MpCmdRun.exe is not on this runner' }
else {
    foreach ($t in @($setup, $zipDir)) {
        Check 'defender' {
            $p = Start-Process $mp -ArgumentList '-Scan', '-ScanType', '3', '-File', "`"$t`"", '-DisableRemediation' -Wait -PassThru -NoNewWindow
            $n = Split-Path $t -Leaf
            if ($p.ExitCode -eq 0) { Pass "defender: no threat in $n" } elseif ($p.ExitCode -eq 2) { Fail "defender: threat found in $n" } else { Skip "defender: scan of $n gave exit code $($p.ExitCode)" }
        }
    }
}

# 7. install.ps1 in local mode: piped to iex like a user, then removed with -Uninstall
Check 'install.ps1' {
    $script = Join-Path $repo 'scripts\install.ps1'
    $env:STILLBOARD_FROM = $Dist
    pwsh -NoProfile -Command "Get-Content -Raw '$script' | Invoke-Expression" *>&1 | Out-File (Join-Path $Out 'install-ps1.txt')
    if ($LASTEXITCODE -eq 0 -and (Test-Path (Join-Path $installDir 'stillboard.exe'))) {
        Pass 'install.ps1: install from Dist, piped to iex'
        RenderCheck 'install.ps1' (Join-Path $installDir 'stillboard.exe')
        pwsh -NoProfile -File $script -Uninstall *>&1 | Out-File (Join-Path $Out 'install-ps1.txt') -Append
        if (-not (Test-Path (Join-Path $installDir 'stillboard.exe')) -and -not (Test-Path $uninstallKey)) { Pass 'install.ps1: -Uninstall removed the app and the key' } else { Fail 'install.ps1: -Uninstall left files or the key' }
    } else { Fail 'install.ps1: install failed (see install-ps1.txt)' }
    Remove-Item Env:STILLBOARD_FROM -ErrorAction SilentlyContinue
}

Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
if ($script:failed) { Write-Host 'some checks FAILED'; exit 1 } else { Write-Host 'all checks passed'; exit 0 }
