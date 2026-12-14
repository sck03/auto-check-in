param(
    [string]$Go = '',
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.]+)?$')]
    [string]$Version = '',
    [switch]$SkipTests
)
$ErrorActionPreference = 'Stop'
$projectRoot = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$sourceVersion = [IO.File]::ReadAllText((Join-Path $projectRoot 'internal/buildinfo/VERSION')).Trim()
if (-not $Version) { $Version = $sourceVersion }
if ($Version -ne $sourceVersion) { throw 'Update internal/buildinfo/VERSION before building a new release version.' }
if (-not $Go) {
    $Go = (Get-Command go -CommandType Application -ErrorAction SilentlyContinue).Source
}
if (-not $Go) {
    # Reuse a user-installed SDK as the launcher; go.mod selects the project toolchain.
    $Go = Get-ChildItem -Path "$HOME/sdk/go1.*/bin/go.exe" -File -ErrorAction SilentlyContinue |
        Where-Object { $_.Directory.Parent.Name -match '^go1\.\d+\.\d+$' } |
        Sort-Object { [version]$_.Directory.Parent.Name.Substring(2) } -Descending |
        Select-Object -First 1 -ExpandProperty FullName
}
if (-not $Go -or -not (Test-Path -LiteralPath $Go -PathType Leaf)) { throw 'Install Go 1.27.5 or supply -Go with its full path.' }
function Invoke-Checked([string]$Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Command failed: $Program (exit $LASTEXITCODE)" }
}
$previousGOOS = $env:GOOS
$previousGOARCH = $env:GOARCH
$previousCGO = $env:CGO_ENABLED
$staging = $null
Push-Location $projectRoot
try {
    Push-Location (Join-Path $projectRoot 'web')
    try {
        Invoke-Checked 'npm.cmd' @('ci')
        Invoke-Checked 'npm.cmd' @('run', 'build')
    } finally { Pop-Location }
    if (-not $SkipTests) {
        Invoke-Checked $Go @('test', './...')
        Invoke-Checked $Go @('vet', './...')
    }
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    Invoke-Checked $Go @('run', 'github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.7.0',
        '-64', '-icon=build/windows/app.ico', '-manifest=build/windows/app.manifest',
        "-file-version=$Version", "-product-version=$Version",
        '-o=cmd/desktop/resources_windows_amd64.syso', 'build/windows/versioninfo.json')
    $windowsOutput = Join-Path $projectRoot 'dist'
    New-Item -ItemType Directory -Path $windowsOutput -Force | Out-Null
    $staging = New-Item -ItemType Directory -Path (Join-Path $windowsOutput ('.package-' + [guid]::NewGuid().ToString('N')))
    $linuxOutput = $staging.FullName
    Invoke-Checked $Go @('build', '-trimpath', '-ldflags', "-H=windowsgui -s -w -X auto-check-in/internal/buildinfo.Version=$Version", '-o', (Join-Path $windowsOutput 'AutoCheckIn.exe'), './cmd/desktop')
    Invoke-Checked $Go @('build', '-trimpath', '-ldflags', "-s -w -X auto-check-in/internal/buildinfo.Version=$Version", '-o', (Join-Path $windowsOutput 'checkin-server.exe'), './cmd/server')
    Invoke-Checked 'node' @('scripts/licenses.mjs', '--go', $Go, '--out', (Join-Path $linuxOutput 'THIRD_PARTY_NOTICES.md'))
    $env:GOOS = 'linux'
    Invoke-Checked $Go @('build', '-trimpath', '-ldflags', "-s -w -X auto-check-in/internal/buildinfo.Version=$Version", '-o', (Join-Path $linuxOutput 'checkin-server'), './cmd/server')
    $readme = [IO.File]::ReadAllText((Join-Path $projectRoot 'build/release/README.md')).Replace('@VERSION@', $Version)
    [IO.File]::WriteAllText((Join-Path $linuxOutput 'README.md'), $readme, [Text.UTF8Encoding]::new($false))
    $windowsArchive = Join-Path $projectRoot "dist/AutoCheckIn-$Version-windows-amd64.zip"
    $linuxArchive = Join-Path $projectRoot "dist/auto-check-in-$Version-linux-amd64.tar.gz"
    # Explicit members prevent stale documentation, license directories or local
    # data in dist from entering a subsequent release.
    $linuxFiles = @('checkin-server', 'README.md', 'THIRD_PARTY_NOTICES.md')
    $windowsPaths = @((Join-Path $windowsOutput 'AutoCheckIn.exe'), (Join-Path $windowsOutput 'checkin-server.exe'),
        (Join-Path $linuxOutput 'README.md'), (Join-Path $linuxOutput 'THIRD_PARTY_NOTICES.md'))
    Compress-Archive -LiteralPath $windowsPaths -DestinationPath $windowsArchive -Force
    $env:GOOS = (& $Go env GOHOSTOS).Trim()
    $env:GOARCH = (& $Go env GOHOSTARCH).Trim()
    Invoke-Checked $Go (@('run', './build/archive', '-source', $linuxOutput,
        '-output', $linuxArchive, '-executable', 'checkin-server') + $linuxFiles)
    Get-FileHash -Algorithm SHA256 -LiteralPath $windowsArchive, $linuxArchive |
        ForEach-Object { $_.Hash.ToLowerInvariant() + '  ' + [IO.Path]::GetFileName($_.Path) } |
        Set-Content -LiteralPath (Join-Path $projectRoot 'dist/SHA256SUMS.txt') -Encoding ascii
    Write-Output "Release files are in $projectRoot/dist"
} finally {
    $env:GOOS = $previousGOOS
    $env:GOARCH = $previousGOARCH
    $env:CGO_ENABLED = $previousCGO
    Pop-Location
    if ($staging -and $staging.Parent.FullName -eq $windowsOutput -and $staging.Name -match '^\.package-[0-9a-f]{32}$') {
        foreach ($file in 'checkin-server', 'README.md', 'THIRD_PARTY_NOTICES.md') {
            $path = Join-Path $staging.FullName $file
            if (Test-Path -LiteralPath $path -PathType Leaf) { Remove-Item -LiteralPath $path -Force }
        }
        [IO.Directory]::Delete($staging.FullName, $false)
    }
}
