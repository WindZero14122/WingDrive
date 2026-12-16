using namespace System.Security.Cryptography

$updateKeyPath = Join-Path $PSScriptRoot '../.work/signing/wingdrive-update.dpapi'
function Get-UpdateKey([switch]$Initialize, [byte[]]$Payload, [string]$ExpectedKey) {
    $rsa = [RSA]::Create(3072)
    try {
        if ($Initialize) {
            New-Item -ItemType Directory -Force (Split-Path $updateKeyPath) | Out-Null
            $sealed = [ProtectedData]::Protect($rsa.ExportPkcs8PrivateKey(), $null, [DataProtectionScope]::CurrentUser)
            $stream = [IO.File]::Open($updateKeyPath, [IO.FileMode]::CreateNew)
            try { $stream.Write($sealed, 0, $sealed.Length) } finally { $stream.Dispose() }
        } else {
            $key = [ProtectedData]::Unprotect([IO.File]::ReadAllBytes($updateKeyPath), $null, [DataProtectionScope]::CurrentUser)
            $read = 0
            $rsa.ImportPkcs8PrivateKey($key, [ref]$read)
        }
        $public = [Convert]::ToBase64String($rsa.ExportSubjectPublicKeyInfo())
        if (!$Payload) {return $public}
        if ($public -cne $ExpectedKey) {throw 'Update key changed during build'}
        return [Convert]::ToBase64String($rsa.SignData($Payload,[HashAlgorithmName]::SHA256,[RSASignaturePadding]::Pkcs1))
    } finally { $rsa.Dispose() }
}

function Write-UpdateManifest([string]$Version, [string]$PublicKey) {
    $release = $Version.Split('+')[0]
    $files = foreach ($name in "WingDrive-$release-windows-x64-setup.exe",'WingDrive-windows-x64.zip') {
        $file = Get-Item -LiteralPath "dist/$name"
        if ($file.Length -gt 256MB -or !$file.Length) {throw 'Invalid update size'}
        if ($name.EndsWith('.exe') -and $file.VersionInfo.ProductVersionRaw -ne [version]$Version.Replace('+','.')) {throw 'Unexpected package version'}
        @{Name=$name;Size=$file.Length;SHA256=(Get-FileHash -LiteralPath $file.FullName).Hash}
    }
    $json = @{Product='WingDrive-windows-x64';Version=$Version;Files=$files} | ConvertTo-Json -Depth 4 -Compress
    $bytes = [Text.Encoding]::UTF8.GetBytes($json)
    $signature = Get-UpdateKey -Payload $bytes -ExpectedKey $PublicKey
    @{Payload=[Convert]::ToBase64String($bytes);Signature=$signature} | ConvertTo-Json -Compress |
        Set-Content -LiteralPath dist/wingdrive-update.json -Encoding utf8NoBOM
}
