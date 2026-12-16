# Run in a new PowerShell process. Uses the installed Android SDK, Gradle and JDK.
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$env:FLUTTER_ROOT = "$PWD\.work\flutter"
$env:FLUTTER_SUPPRESS_ANALYTICS = 'true'
$env:PUB_CACHE = "$PWD\.work\pub"
$env:GRADLE_USER_HOME = "$PWD\.work\gradle"
$env:GOCACHE = "$PWD\.work\gocache"
$env:GOOS = 'android'
$env:GOARCH = 'arm64'
$env:CGO_ENABLED = '1'
$llvm = "$env:ANDROID_HOME\ndk\27.0.12077973\toolchains\llvm\prebuilt\windows-x86_64\bin"
$env:CC = "`"$llvm\clang.exe`" --target=aarch64-linux-android26"
$core = "$PWD\.work\mobile\jniLibs\arm64-v8a\libwingcore.so"
New-Item -ItemType Directory -Force (Split-Path $core) | Out-Null
& .work/go/bin/go.exe -C core build -trimpath -ldflags '-extldflags=-Wl,-z,max-page-size=16384' -o $core .
if ($LASTEXITCODE) { throw 'Go build failed' }
$elf = & "$llvm\llvm-readelf.exe" -hl $core
if ($LASTEXITCODE -or !($elf -match 'Machine:.*AArch64') -or !($elf -match 'interpreter: /system/bin/linker64') -or !($elf -match '^\s*LOAD') -or ($elf -match '^\s*LOAD' -notmatch '0x4000\s*$')) { throw 'Invalid ARM64 executable or segment alignment' }
$hash = (Get-FileHash $core).Hash
Write-Host "Android ARM64 core SHA256: $hash"
Start-Sleep -Seconds 2
if (!(Test-Path -LiteralPath $core -PathType Leaf)) {
    throw 'Android core disappeared after linking. Check local security alerts before proceeding.'
}
& gradle -p desktop/android --no-daemon --max-workers=4 '-Ptarget=lib/mobile.dart' '-Ptarget-platform=android-arm64' :app:assembleRelease
if ($LASTEXITCODE) { throw 'Android build failed' }
$apk = "$PWD\desktop\build\app\outputs\apk\release\app-release.apk"
& "$env:ANDROID_HOME\build-tools\36.0.0\apksigner.bat" verify $apk
if ($LASTEXITCODE) { throw 'Invalid APK signature' }
$archive = [IO.Compression.ZipFile]::OpenRead($apk)
try {
    foreach ($lib in 'libflutter.so','libapp.so','libwingcore.so') {
        $entry = $archive.GetEntry("lib/arm64-v8a/$lib")
        if (!$entry.Length) { throw "Missing $lib" }
    }
    $stream = $entry.Open()
    try { if ((Get-FileHash -InputStream $stream).Hash -ne $hash) { throw 'Core hash mismatch' } }
    finally { $stream.Dispose() }
} finally { $archive.Dispose() }
New-Item -ItemType Directory -Force dist | Out-Null
Copy-Item -LiteralPath $apk -Destination 'dist/WingDrive-0.1.0-android-arm64-preview.apk' -PassThru
