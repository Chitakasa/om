# ==============================================================================
#  om installer for Windows (PowerShell 5.1+)
#    irm https://github.com/Chitakasa/om/releases/latest/download/install.ps1 | iex
#    powershell -ExecutionPolicy Bypass -File install.ps1      from a checkout: builds with Go when Go is installed
#  om is one file: this puts it in %USERPROFILE%\.local\bin, after checking its SHA-256 when it was downloaded, adds
#  that folder to your PATH and runs `om setup`. Re-running is safe.
# ==============================================================================
$ErrorActionPreference = "Stop"
# Windows PowerShell 5.1 offers only old TLS by default, and GitHub closes that connection
try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch {}
$OmVersion = ""   # the release workflow writes the version into the copy it publishes

$src = ""         # a checkout, when this script is run from one
if ($PSScriptRoot -and (Test-Path "$PSScriptRoot\go.mod") -and (Test-Path "$PSScriptRoot\core\compose.yml")) { $src = $PSScriptRoot }
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$binDir = Join-Path $env:USERPROFILE ".local\bin"
New-Item -ItemType Directory -Force -Path $binDir | Out-Null
$work = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
New-Item -ItemType Directory -Force -Path $work | Out-Null
$build = $src -and (Get-Command go -ErrorAction SilentlyContinue)
if (-not $build) {
    $version = $OmVersion
    if (-not $version -and $src) { $version = (Select-String -Path "$src\internal\state\state.go" -Pattern '^const Version = "(.*)"$' | Select-Object -First 1).Matches.Groups[1].Value }
    if (-not $version -and -not $env:OM_RELEASE_URL) {
        $version = (Invoke-RestMethod -UseBasicParsing "https://api.github.com/repos/Chitakasa/om/releases/latest" -Headers @{ "User-Agent" = "om-installer" }).tag_name -replace "^v", ""
    }
    $base = if ($env:OM_RELEASE_URL) { $env:OM_RELEASE_URL } else { "https://github.com/Chitakasa/om/releases/download/v$version" }
}

function Get-Om([string]$os, [string]$out) {
    $ext = if ($os -eq "windows") { ".exe" } else { "" }
    if ($build) {
        Push-Location $src
        try {
            $env:CGO_ENABLED = "0"; $env:GOOS = $os; $env:GOARCH = $arch
            & go build -trimpath -ldflags="-s -w" -o $out ./cmd/om
            if ($LASTEXITCODE -ne 0) { throw "go build failed (om needs a Go toolchain matching go.mod)." }
        } finally { Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue; Pop-Location }
    } else {
        $name = "om-$os-$arch$ext"
        Invoke-WebRequest -UseBasicParsing "$base/$name" -OutFile "$out.part"
        Invoke-WebRequest -UseBasicParsing "$base/SHA256SUMS" -OutFile "$work\SHA256SUMS"
        $want = (Get-Content "$work\SHA256SUMS" | Where-Object { $_ -match "\s\*?$([regex]::Escape($name))$" } | Select-Object -First 1) -split "\s+" | Select-Object -First 1
        $have = (Get-FileHash -Algorithm SHA256 "$out.part").Hash.ToLower()
        if (-not $want -or $want.ToLower() -ne $have) { throw "Checksum mismatch for ${name}: not installing it." }
        Move-Item -Force "$out.part" $out
    }
}

try {
    # The engine runs in a Linux VM: the dashboard container needs a Linux build next to the binary
    Get-Om "linux" "$work\om-linux"
    Get-Om "windows" "$work\om.exe"
    $omBin = Join-Path $binDir "om.exe"
    if (Test-Path $omBin) { Remove-Item -Force "$omBin.old" -ErrorAction SilentlyContinue; Move-Item -Force $omBin "$omBin.old" }
    Move-Item -Force "$work\om.exe" $omBin
    Move-Item -Force "$work\om-linux" (Join-Path $binDir "om-linux-$arch")
} finally { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
$wrapper = Join-Path $binDir "om.cmd"   # an older install's wrapper would shadow the binary
if ((Test-Path $wrapper) -and (Select-String -Path $wrapper -Pattern "om-wrapper" -Quiet)) { Remove-Item -Force $wrapper }

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (($userPath -split ";") -notcontains $binDir) {
    [Environment]::SetEnvironmentVariable("Path", "$userPath;$binDir", "User")
    Write-Host "  Added $binDir to your user PATH."
}
if (($env:Path -split ";") -notcontains $binDir) { $env:Path += ";$binDir" }
Write-Host "  OK  Installed: $omBin ($(& $omBin version))"
Remove-Item Env:OM_HOME -ErrorAction SilentlyContinue   # an older install set it: the binary carries its own files
& $omBin setup
# an unfinished setup (no engine yet) has said what is missing; om itself is installed
if ($LASTEXITCODE -ne 0) { Write-Host "  om is installed; setup is NOT finished (see above)."; $global:LASTEXITCODE = 0 }
