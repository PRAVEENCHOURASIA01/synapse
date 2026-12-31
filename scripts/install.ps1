$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

function Install-Synapse {
    $repo = if ($env:SYNAPSE_REPO) { $env:SYNAPSE_REPO } else { 'PRAVEENCHOURASIA01/synapse' }
    $base = if ($env:SYNAPSE_DOWNLOAD_URL) { $env:SYNAPSE_DOWNLOAD_URL } else { "https://github.com/$repo/releases/latest/download" }
    $installDir = if ($env:SYNAPSE_INSTALL_DIR) { $env:SYNAPSE_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\Synapse' }

    $machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($machine) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "this computer's processor type ($machine) is not supported yet." }
    }

    try {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    } catch {
    }

    $zipName = "synapse_windows_$arch.zip"
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('synapse-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        $zipPath = Join-Path $tmp $zipName
        $sumsPath = Join-Path $tmp 'checksums.txt'
        Write-Host "Downloading Synapse for Windows ($arch) ..."
        try {
            Invoke-WebRequest -UseBasicParsing -Uri "$base/$zipName" -OutFile $zipPath
            Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile $sumsPath
        } catch {
            throw "the download from $base failed ($($_.Exception.Message)). Check your internet connection and try again."
        }

        $expected = $null
        foreach ($line in Get-Content $sumsPath) {
            $parts = $line -split '\s+'
            if ($parts.Count -ge 2 -and $parts[1].TrimStart('*') -eq $zipName) {
                $expected = $parts[0].ToLowerInvariant()
            }
        }
        $actual = (Get-FileHash -Algorithm SHA256 -Path $zipPath).Hash.ToLowerInvariant()
        if (-not $expected -or $expected -ne $actual) {
            throw 'the downloaded file is damaged or incomplete. Try again.'
        }

        $unpacked = Join-Path $tmp 'unpacked'
        Expand-Archive -Path $zipPath -DestinationPath $unpacked -Force
        New-Item -ItemType Directory -Force -Path $installDir | Out-Null
        $target = Join-Path $installDir 'synapse.exe'
        try {
            Copy-Item -Force (Join-Path $unpacked 'synapse.exe') $target
        } catch {
            throw "could not write $target. If Synapse is running, close it with /exit and try again."
        }
        Copy-Item -Force (Join-Path $unpacked 'README.md') (Join-Path $installDir 'README.md')
        Copy-Item -Force (Join-Path $unpacked 'LICENSE') (Join-Path $installDir 'LICENSE.txt')
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }

    $version = & $target --version
    if ($LASTEXITCODE -ne 0) {
        throw "the installed program does not start on this computer: $version"
    }
    Write-Host "Installed $version to $target"

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $entries = @()
    if ($userPath) { $entries = $userPath -split ';' | Where-Object { $_ } }
    if ($entries -notcontains $installDir) {
        $newPath = (@($entries) + $installDir) -join ';'
        [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
        Write-Host "Added $installDir to your PATH."
    }
    if (($env:Path -split ';') -notcontains $installDir) {
        $env:Path = "$env:Path;$installDir"
    }

    Write-Host ''
    Write-Host 'Done. Open a new PowerShell or Terminal window, then type:  synapse'
}

try {
    Install-Synapse
} catch {
    Write-Host ''
    Write-Host "Synapse was not installed: $($_.Exception.Message)" -ForegroundColor Red
    if ($env:SYNAPSE_INSTALL_STRICT) {
        throw
    }
}
