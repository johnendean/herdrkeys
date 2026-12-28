# Install herdrkeys on Windows (ADR 0024):
#
#   powershell -c "irm https://raw.githubusercontent.com/johnendean/herdrkeys/main/install.ps1 | iex"
#
# Downloads the latest release's binary, installs it only if its SHA-256
# matches checksums.txt in the tagged commit -- which the release workflow
# refuses to publish without reproducing (ADR 0021) -- then runs its
# `install`, which puts it in %LOCALAPPDATA%\Programs\herdrkeys, adds that to
# your user PATH, starts it at login and starts it now. Run it again to
# reinstall; `herdrkeys update` updates. Uses only what ships with Windows
# PowerShell 5.1.
#
# Errors are thrown, never exited: run through iex, an exit would close the
# window it was typed in.
#
# HERDRKEYS_VERSION picks a release (0.2.3). For a mirror or for testing,
# HERDRKEYS_RELEASE_URL replaces the download base and HERDRKEYS_CHECKSUMS_URL
# the checksums file.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'  # the progress bar makes downloads crawl
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

function Install-Herdrkeys {
    $repo = 'johnendean/herdrkeys'
    switch ($env:PROCESSOR_ARCHITECTURE) {
        'AMD64' { $arch = 'amd64' }
        'ARM64' { $arch = 'arm64' }
        default { throw "herdrkeys: unsupported architecture: $($env:PROCESSOR_ARCHITECTURE)" }
    }
    $asset = "herdrkeys-windows-$arch.exe"

    if ($env:HERDRKEYS_VERSION) {
        $tag = 'v' + ($env:HERDRKEYS_VERSION -replace '^v', '')
    } elseif (-not $env:HERDRKEYS_RELEASE_URL) {
        $tag = (Invoke-RestMethod -UseBasicParsing "https://api.github.com/repos/$repo/releases/latest").tag_name
        if (-not $tag) { throw 'herdrkeys: cannot find the latest release' }
    } else {
        $tag = 'test'
    }
    $base = $env:HERDRKEYS_RELEASE_URL
    if (-not $base) { $base = "https://github.com/$repo/releases/download/$tag" }
    $sums = $env:HERDRKEYS_CHECKSUMS_URL
    if (-not $sums) { $sums = "https://raw.githubusercontent.com/$repo/$tag/checksums.txt" }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("herdrkeys-" + [guid]::NewGuid())
    New-Item -ItemType Directory $tmp | Out-Null
    try {
        $sumsFile = Join-Path $tmp 'checksums.txt'
        try { Invoke-WebRequest -UseBasicParsing -Uri $sums -OutFile $sumsFile }
        catch { throw "herdrkeys: cannot read the checksums: $sums ($($_.Exception.Message))" }
        $want = $null
        foreach ($line in Get-Content $sumsFile) {
            $fields = $line -split '\s+'
            if ($fields.Count -ge 2 -and $fields[1] -eq $asset) { $want = $fields[0].ToLowerInvariant(); break }
        }
        if (-not $want) { throw "herdrkeys: no checksum for $asset in $sums" }

        $exe = Join-Path $tmp 'herdrkeys.exe'
        Write-Output "herdrkeys: downloading $asset $tag"
        try { Invoke-WebRequest -UseBasicParsing -Uri "$base/$asset" -OutFile $exe }
        catch { throw "herdrkeys: download failed: $base/$asset ($($_.Exception.Message))" }
        $got = (Get-FileHash -Algorithm SHA256 -Path $exe).Hash.ToLowerInvariant()
        if ($got -ne $want) {
            throw "herdrkeys: checksum mismatch for ${asset}: expected $want, got $got; not installing"
        }
        & $exe install
        if ($LASTEXITCODE -ne 0) { throw 'herdrkeys: install failed' }
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }
}

Install-Herdrkeys
