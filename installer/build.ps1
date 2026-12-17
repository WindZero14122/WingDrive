param([string]$Compiler = 'ISCC.exe')
$ErrorActionPreference = 'Stop'
$iscc = (Get-Command $Compiler -CommandType Application).Source
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root 'dist'
$archive = Get-Item -LiteralPath (Join-Path $dist 'WingDrive-windows-x64.zip')
$stage = Join-Path $root ('.work/package-' + [guid]::NewGuid().ToString('N'))
Expand-Archive -LiteralPath $archive.FullName -DestinationPath $stage
foreach ($file in @('WingDrive.exe','wing-core.exe','wing-pdf.exe','flutter_windows.dll',
    'libmpv-2.dll','data/app.so','data/icudtl.dat','LICENSE.txt','cloud189-LICENSE.txt','cloud189-UPSTREAM.txt')) {
    $entry = Get-Item -LiteralPath (Join-Path $stage $file)
    if ($entry.PSIsContainer -or !$entry.Length) { throw "Missing required file: $file" }
}
$files = Get-ChildItem -LiteralPath $stage -Recurse -File -Force
if ($files | Where-Object { $_.Name -match '\.(dpapi|lock|part|log|db|pfx|key|pem)$|^\.env' }) {
    throw 'Unexpected private or temporary files in package'
}
$releaseDir = Join-Path $root 'desktop/build/windows/x64/runner/Release'
$originals = Get-ChildItem -LiteralPath $releaseDir -Recurse -File -Force
if ($originals.Count -ne $files.Count) { throw 'Portable ZIP and release file counts differ' }
foreach ($file in $files) {
    $relative = $file.FullName.Substring($stage.Length + 1)
    $original = Join-Path $releaseDir $relative
    if ((Get-FileHash -LiteralPath $file.FullName).Hash -ne (Get-FileHash -LiteralPath $original).Hash) {
        throw "Portable ZIP and release differ: $relative"
    }
}
$version = (Get-Item -LiteralPath (Join-Path $stage 'WingDrive.exe')).VersionInfo.ProductVersion
if ($version -notmatch '^(\d+\.\d+\.\d+)\+(\d+)$') { throw 'Invalid Windows version metadata' }
$release = $Matches[1]
$numeric = $release + '.' + $Matches[2]
$name = "WingDrive-$release-windows-x64-setup"
& $iscc /Q "/DStage=$stage" "/DRelease=$release" "/DNumeric=$numeric" "/O$dist" "/F$name" (Join-Path $PSScriptRoot 'WingDrive.iss')
if ($LASTEXITCODE) { throw 'Inno Setup compilation failed' }
$setup = Get-Item -LiteralPath (Join-Path $dist "$name.exe")
if ($setup.VersionInfo.FileVersionRaw -ne [version]$numeric -or
    $setup.VersionInfo.ProductVersionRaw -ne [version]$numeric) { throw 'Installer version mismatch' }
Write-Output "Packaged $($files.Count) files for $version"
Get-FileHash -LiteralPath $archive.FullName,$setup.FullName -Algorithm SHA256
