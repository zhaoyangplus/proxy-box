param([switch]$Stealth, [switch]$Obfuscate)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$privacy = $Stealth -or $env:STEALTH -eq "1"
if ($Obfuscate -or $env:STEALTH_GARBLE -eq "1" -or ($privacy -and $env:GARBLE_BIN)) {
    throw "-Obfuscate, STEALTH_GARBLE and GARBLE_BIN are no longer supported. Use the standard Go builder."
}
if ($privacy -and $env:STEALTH_VERSION) {
    throw "STEALTH_VERSION is no longer supported. The Privacy build version comes from PRIVACY_VERSION."
}

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$versionFile = if ($privacy) { 'PRIVACY_VERSION' } else { 'VERSION' }
$versionPattern = if ($privacy) { '^v[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$' } else { '^v[0-9]+\.[0-9]+\.[0-9]+$' }
$version = (Get-Content -Raw -LiteralPath (Join-Path $root $versionFile)).Trim()
if ($version -cnotmatch $versionPattern) {
    throw "Invalid build version in $versionFile"
}

if ([string]::IsNullOrWhiteSpace($env:PROXYBOX_DIST)) {
    $dist = Join-Path $root "dist"
} else {
    $dist = $env:PROXYBOX_DIST
}
$dist = (New-Item -ItemType Directory -Force -Path $dist).FullName

$hostName = "ProxyBox.exe"
$coreName = "mihomo.exe"
if ($privacy) {
    $brandLines = & go run -tags stealth ./scripts/brandinfo windows
    if ($LASTEXITCODE -ne 0) { throw "brandinfo failed" }
    $brand = @{}
    foreach ($line in $brandLines) {
        $parts = $line -split "=", 2
        if ($parts.Length -eq 2) { $brand[$parts[0]] = $parts[1] }
    }
    $hostName = $brand["host"]
    $coreName = $brand["core"]
    if ($hostName -cne "ProxyBox-Privacy.exe" -or $coreName -cne "mihomo.exe") {
        throw "Unexpected Privacy identifiers in brandinfo for Windows"
    }
}

$baseName = [System.IO.Path]::GetFileNameWithoutExtension($hostName)
# Both editions use the checked-in Proxy Box icon and manifest resources.
$ldflags = "-s -w -H=windowsgui -X main.appVersion=$version"

function Build-ProxyBox([string]$Arch, [string]$OutPath, [string]$MihomoPath) {
    if ($privacy) {
        & go run ./scripts/embed-mihomo.go build windows $Arch $MihomoPath $OutPath $ldflags
        if ($LASTEXITCODE -ne 0) { throw "embedded Privacy build failed for windows/$Arch" }
        return
    }
    $oldGoos = $env:GOOS
    $oldGoarch = $env:GOARCH
    $oldCgo = $env:CGO_ENABLED
    try {
        $env:CGO_ENABLED = "0"
        $env:GOOS = "windows"
        $env:GOARCH = $Arch
        & go build -trimpath -ldflags $ldflags -o $OutPath .
        if ($LASTEXITCODE -ne 0) { throw "go build failed for windows/$Arch" }
    } finally {
        $env:GOOS = $oldGoos
        $env:GOARCH = $oldGoarch
        $env:CGO_ENABLED = $oldCgo
    }
}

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
        if (Test-Path -LiteralPath $cand -PathType Leaf) {
            return $cand
        }
    }
    return $null
}

function New-DistZip([string]$Arch, [string]$ZipPath, [string[]]$ExePaths, [string]$MihomoPath) {
    $stage = Join-Path $dist (".proxybox-zip-" + [System.Guid]::NewGuid().ToString("N"))
    $payload = Join-Path $stage "payload"
    New-Item -ItemType Directory -Force -Path $payload | Out-Null
    try {
        foreach ($exe in $ExePaths) {
            $name = if ($privacy) { $hostName } else { [System.IO.Path]::GetFileName($exe) }
            Copy-Item -LiteralPath $exe -Destination (Join-Path $payload $name)
        }
        if ($privacy) {
            Copy-Item -LiteralPath (Join-Path $root "assets\MIHOMO_NOTICE.txt") -Destination $payload
            Copy-Item -LiteralPath (Join-Path $root "assets\MIHOMO_LICENSE.txt") -Destination $payload
        } elseif (-not [string]::IsNullOrWhiteSpace($MihomoPath)) {
            $coreCopy = Join-Path $payload $coreName
            Copy-Item -LiteralPath $MihomoPath -Destination $coreCopy
            & go run ./scripts/verify-core.go windows $Arch $coreCopy
            if ($LASTEXITCODE -ne 0) { throw "mihomo verification failed for windows/$Arch" }
            $notice = Join-Path $root "assets\MIHOMO_NOTICE.txt"
            Copy-Item -LiteralPath $notice -Destination (Join-Path $payload "MIHOMO_NOTICE.txt")
        }
        $items = Get-ChildItem -LiteralPath $payload -File | Select-Object -ExpandProperty FullName
        $tmpZip = Join-Path $stage "package.zip"
        Compress-Archive -LiteralPath $items -DestinationPath $tmpZip
        Move-Item -Force -LiteralPath $tmpZip -Destination $ZipPath
    } finally {
        Remove-Item -Recurse -Force -LiteralPath $stage -ErrorAction SilentlyContinue
    }
}

function Show-FileHashLine([string]$Path) {
    $item = Get-Item -LiteralPath $Path
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
    Write-Output ("{0}  {1} bytes  SHA256 {2}" -f $item.Name, $item.Length, $hash)
}

$arches = @("amd64", "arm64")
$mihomoByArch = @{}
foreach ($arch in $arches) {
    $mihomoByArch[$arch] = Resolve-BundledMihomo $arch
    if ($privacy -and -not $mihomoByArch[$arch]) {
        $expected = Join-Path $dist "mihomo-windows-$arch.exe"
        throw "Privacy package requires the official mihomo for windows/$arch. Run: go run ./scripts/fetch-mihomo.go windows $arch `"$expected`""
    }
}

$outputs = @()
foreach ($arch in $arches) {
    $name = "{0}-windows-{1}" -f $baseName, $arch
    $out = Join-Path $dist "$name.exe"
    $zip = Join-Path $dist "$name.zip"
    Build-ProxyBox $arch $out $mihomoByArch[$arch]
    $exePaths = @($out)
    if (-not $privacy -and $arch -eq "amd64") {
        $aliasPath = Join-Path $dist $hostName
        Copy-Item -Force -LiteralPath $out -Destination $aliasPath
        $exePaths += $aliasPath
    }
    New-DistZip $arch $zip $exePaths $mihomoByArch[$arch]
    $outputs += $exePaths + @($zip)
}
foreach ($path in $outputs) {
    Show-FileHashLine $path
}
