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

function New-DistZip([string]$ZipName, [string[]]$Names) {
    $zipPath = Join-Path $dist $ZipName
    if (Test-Path $zipPath) {
        Remove-Item -Force $zipPath
    }
    Push-Location $dist
    try {
        Compress-Archive -Path $Names -DestinationPath $ZipName -Force
    }
    finally {
        Pop-Location
    }
}

$amd64Items = @("ProxyBox-windows-amd64.exe", "ProxyBox.exe")
if (Test-Path -Path (Join-Path $dist "mihomo.exe")) {
    $amd64Items += "mihomo.exe"
}
New-DistZip "ProxyBox-windows-amd64.zip" $amd64Items
New-DistZip "ProxyBox-windows-arm64.zip" @("ProxyBox-windows-arm64.exe")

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
