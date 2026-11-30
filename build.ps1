$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$version = (Get-Content -Raw -Path (Join-Path $root "VERSION")).Trim()
if ($version -notmatch '^v\d+\.\d+\.\d+$') {
    throw "VERSION must look like vMAJOR.MINOR.PATCH"
}

if ([string]::IsNullOrWhiteSpace($env:PROXYBOX_DIST)) {
    $dist = Join-Path $root "dist"
} else {
    $dist = $env:PROXYBOX_DIST
}
New-Item -ItemType Directory -Force -Path $dist | Out-Null

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$ldflags = "-s -w -H=windowsgui -X main.appVersion=$version"

function Build-ProxyBox([string]$Arch, [string]$OutName) {
    $env:GOARCH = $Arch
    & go build -ldflags $ldflags -o (Join-Path $dist $OutName) .
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
}

Build-ProxyBox "amd64" "ProxyBox-windows-amd64.exe"
Copy-Item -Force (Join-Path $dist "ProxyBox-windows-amd64.exe") (Join-Path $dist "ProxyBox.exe")
Build-ProxyBox "arm64" "ProxyBox-windows-arm64.exe"

function Resolve-BundledMihomo([string]$Arch) {
    $candidates = @()
    if ($Arch -eq "amd64") {
        if (-not [string]::IsNullOrWhiteSpace($env:PROXYBOX_MIHOMO_AMD64)) {
            $candidates += $env:PROXYBOX_MIHOMO_AMD64
        }
        $candidates += (Join-Path $dist "mihomo-windows-amd64.exe")
        $candidates += (Join-Path $dist "mihomo.exe")
    } elseif ($Arch -eq "arm64") {
        if (-not [string]::IsNullOrWhiteSpace($env:PROXYBOX_MIHOMO_ARM64)) {
            $candidates += $env:PROXYBOX_MIHOMO_ARM64
        }
        $candidates += (Join-Path $dist "mihomo-windows-arm64.exe")
    }
    foreach ($cand in $candidates) {
        if (Test-Path -Path $cand -PathType Leaf) {
            return $cand
        }
    }
    return $null
}

function New-DistZip([string]$ZipName, [string[]]$DistFiles, [string]$MihomoPath) {
    $zipPath = Join-Path $dist $ZipName
    if (Test-Path $zipPath) {
        Remove-Item -Force $zipPath
    }
    $stage = Join-Path ([System.IO.Path]::GetTempPath()) ("proxybox-zip-" + [System.Guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Force -Path $stage | Out-Null
    try {
        foreach ($name in $DistFiles) {
            Copy-Item -Force (Join-Path $dist $name) (Join-Path $stage $name)
        }
        if (-not [string]::IsNullOrWhiteSpace($MihomoPath) -and (Test-Path -Path $MihomoPath -PathType Leaf)) {
            Copy-Item -Force $MihomoPath (Join-Path $stage "mihomo.exe")
            $notice = Join-Path $root "assets\MIHOMO_NOTICE.txt"
            if (Test-Path -Path $notice -PathType Leaf) {
                Copy-Item -Force $notice (Join-Path $stage "MIHOMO_NOTICE.txt")
            }
        }
        Push-Location $stage
        try {
            $items = Get-ChildItem -File | Select-Object -ExpandProperty Name
            Compress-Archive -Path $items -DestinationPath $zipPath -Force
        }
        finally {
            Pop-Location
        }
    }
    finally {
        Remove-Item -Recurse -Force $stage -ErrorAction SilentlyContinue
    }
}

$amd64Mihomo = Resolve-BundledMihomo "amd64"
$arm64Mihomo = Resolve-BundledMihomo "arm64"
New-DistZip "ProxyBox-windows-amd64.zip" @("ProxyBox-windows-amd64.exe", "ProxyBox.exe") $amd64Mihomo
New-DistZip "ProxyBox-windows-arm64.zip" @("ProxyBox-windows-arm64.exe") $arm64Mihomo

function Show-FileHashLine([string]$Path) {
    $item = Get-Item -Path $Path
    $hash = (Get-FileHash -Algorithm SHA256 -Path $Path).Hash.ToLower()
    Write-Output ("{0}  {1} bytes  SHA256 {2}" -f $item.Name, $item.Length, $hash)
}

Show-FileHashLine (Join-Path $dist "ProxyBox-windows-amd64.exe")
Show-FileHashLine (Join-Path $dist "ProxyBox.exe")
Show-FileHashLine (Join-Path $dist "ProxyBox-windows-arm64.exe")
Show-FileHashLine (Join-Path $dist "ProxyBox-windows-amd64.zip")
Show-FileHashLine (Join-Path $dist "ProxyBox-windows-arm64.zip")
