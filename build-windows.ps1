param([string]$VcVars, [string]$InnoCompiler, [switch]$SignUpdate, [switch]$InitUpdateKey, [string]$UpdateURL)
$ErrorActionPreference='Stop'
Set-Location $PSScriptRoot
if(Test-Path .work/go/bin/go.exe){
    $env:Path="$PWD\.work\go\bin;$env:Path"
    $env:GOCACHE="$PWD\.work\gocache"
}
if(Test-Path .work/flutter/bin/flutter.bat){
    $env:Path="$PWD\.work\flutter\bin;$env:Path"
    $env:PUB_CACHE="$PWD\.work\pub"
}
$version = (Select-String -LiteralPath desktop/pubspec.yaml -Pattern '^version: (\d+\.\d+\.\d+\+\d+)\s*$').Matches.Groups[1].Value
if (!$version) {throw 'Missing version'}
$flags = "-X main.buildVersion=$version"
if (($UpdateURL -or $InitUpdateKey) -and !$SignUpdate) {throw 'Missing -SignUpdate'}
if ($SignUpdate) {
    if (!$InnoCompiler) {throw 'Signed updates require both packages'}
    if ($UpdateURL) {
        if ($UpdateURL -cnotmatch '^https://[a-zA-Z0-9.-]+(/[a-zA-Z0-9._-]+)*/$') {throw 'Expected HTTPS directory ending in /'}
        $flags += " -X main.updateURL=$UpdateURL"
    }
    . "$PSScriptRoot/installer/update.ps1"
    $publicKey = Get-UpdateKey -Initialize:$InitUpdateKey
    $flags += " -X main.updateKey=$publicKey"
}
go -C core build -trimpath -ldflags $flags -o ../desktop/windows/wing-core.exe .
if($LASTEXITCODE){throw 'Go build failed'}
Push-Location desktop
try {
    flutter pub get
    if($LASTEXITCODE){throw 'pub get failed'}
    if(!$VcVars){
        flutter build windows --release --no-pub
    }else{
        # Flutter generates plugin links and config before Visual Studio detection.
        $output=flutter build windows --release --config-only --no-pub 2>&1
        if($LASTEXITCODE -and "$output" -notmatch 'Unable to find suitable Visual Studio'){throw "$output"}
        if(!(Test-Path windows/flutter/ephemeral/generated_config.cmake)){throw 'Missing Flutter config'}
        $env:WING_VCVARS=(Resolve-Path -LiteralPath $VcVars).Path
        cmd.exe /d /c 'call "%WING_VCVARS%" && cmake -S windows -B build/ninja -G Ninja -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX=build/windows/x64/runner/Release && cmake --build build/ninja --target wing_media_prepare && cmake -S windows -B build/ninja && cmake --build build/ninja --target install'
    }
    if($LASTEXITCODE){throw 'Windows build failed'}
    $dest='build/windows/x64/runner/Release'
    Copy-Item ../LICENSE "$dest/LICENSE.txt"
    Copy-Item ../core/cloud189/LICENSE "$dest/cloud189-LICENSE.txt"
    Copy-Item ../core/cloud189/UPSTREAM.md "$dest/cloud189-UPSTREAM.txt"
    New-Item -Force -ItemType Directory ../dist | Out-Null
    Compress-Archive "$dest/*" ../dist/WingDrive-windows-x64.zip -Force
}finally{Pop-Location}
if ($InnoCompiler) {
    & "$PSScriptRoot/installer/build.ps1" -Compiler $InnoCompiler
    if ($SignUpdate) { Write-UpdateManifest $version $publicKey }
}
