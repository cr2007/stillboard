# Installs stillboard on Windows (per user, no admin). No telemetry. Each hash is checked.
#   irm https://github.com/cr2007/stillboard/releases/latest/download/install.ps1 | iex
# To remove it:  $env:STILLBOARD_UNINSTALL = 1; irm .../install.ps1 | iex   (or run the file with -Uninstall)
# Variables: STILLBOARD_VERSION=0.1.0  install this version, not the latest
#            STILLBOARD_FROM=DIR       read the files from DIR, not from GitHub (for tests)
#            STILLBOARD_UNINSTALL=1    remove stillboard
# No param block, so the script also works when piped to iex. The switch is read from $args.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

function Install-Stillboard {
    param([string[]]$Flags)
    $repo = 'cr2007/stillboard'
    $key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.cr2007.stillboard'
    $remove = ($Flags -contains '-Uninstall') -or ($env:STILLBOARD_UNINSTALL -in '1', 'true')

    if ($remove) {
        $dir = (Get-ItemProperty $key -ErrorAction SilentlyContinue).InstallLocation
        if (-not $dir) { throw 'stillboard is not installed' }
        $un = Join-Path $dir 'Uninstall.exe'
        # _?= makes the uninstaller run in place, so Wait sees the real end
        $p = Start-Process $un -ArgumentList '/S', "_?=$dir" -Wait -PassThru
        if ($p.ExitCode -ne 0) { throw "the uninstaller exited with $($p.ExitCode)" }
        Remove-Item -Recurse -Force $dir -ErrorAction SilentlyContinue
        Write-Host "Removed stillboard from $dir"
        return
    }

    $arch = switch ($env:PROCESSOR_ARCHITECTURE) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "unsupported CPU $env:PROCESSOR_ARCHITECTURE" }
    }
    if ($env:STILLBOARD_FROM) { $base = $null }
    elseif ($env:STILLBOARD_VERSION) { $base = "https://github.com/$repo/releases/download/v$($env:STILLBOARD_VERSION.TrimStart('v'))" }
    else { $base = "https://github.com/$repo/releases/latest/download" }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("stillboard-" + [guid]::NewGuid())
    New-Item -ItemType Directory $tmp | Out-Null
    try {
        function Fetch($name) {
            $dst = Join-Path $tmp $name
            if ($env:STILLBOARD_FROM) {
                $src = Join-Path $env:STILLBOARD_FROM $name
                if (-not (Test-Path $src)) { throw "$name is not in $($env:STILLBOARD_FROM)" }
                Copy-Item $src $dst
            } else {
                try { Invoke-WebRequest -UseBasicParsing -Uri "$base/$name" -OutFile $dst }
                catch { throw "download failed: $base/$name" }
            }
            $dst
        }
        $sums = Fetch 'SHA256SUMS'
        $lines = Get-Content $sums | ForEach-Object { $f = $_ -split '\s+', 2; [pscustomobject]@{ Hash = $f[0]; Name = $f[1].TrimStart('*') } }
        $setup = @($lines | Where-Object { $_.Name -like "stillboard-setup-*-$arch.exe" })
        if ($setup.Count -ne 1) { throw "expected one setup file for $arch in SHA256SUMS, found $($setup.Count)" }
        Write-Host "Downloading $($setup[0].Name)"
        $exe = Fetch $setup[0].Name
        if ((Get-FileHash $exe -Algorithm SHA256).Hash -ne $setup[0].Hash) { throw "the hash of $($setup[0].Name) does not match SHA256SUMS" }
        $p = Start-Process $exe -ArgumentList '/S' -Wait -PassThru
        if ($p.ExitCode -ne 0) { throw "the setup exited with $($p.ExitCode)" }
        $dir = (Get-ItemProperty $key -ErrorAction SilentlyContinue).InstallLocation
        if (-not $dir) { $dir = Join-Path $env:LOCALAPPDATA 'Programs\stillboard' }
        Write-Host "Installed stillboard in $dir"
        Write-Host 'Start it from the Start menu. The app is not signed: if SmartScreen warns, choose More info, then Run anyway.'
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }
}

Install-Stillboard -Flags $args
