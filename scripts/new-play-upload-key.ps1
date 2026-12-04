param(
    [string]$OutDir = 'D:\OnMakeSrc\OnTechChat\.build\play-keys',
    [string]$Alias = 'ontechchat-upload',
    [string]$DName = 'CN=OnTechChat, OU=Mobile, O=OnTechnologyCo, L=Seoul, C=KR',
    [switch]$Force
)
$ErrorActionPreference = 'Stop'
$root = 'D:\OnMakeSrc\OnTechChat'
$config = Get-Content "$root\build.config.json" -Raw | ConvertFrom-Json
$keytool = Join-Path $config.javaSdk 'bin\keytool.exe'
if (!(Test-Path $keytool)) { throw "keytool not found: $keytool" }

New-Item -ItemType Directory -Force $OutDir | Out-Null
$keystorePath = Join-Path $OutDir 'ontechchat-upload.jks'
$signingJson = Join-Path $OutDir 'signing.json'
if ((Test-Path $keystorePath) -and !$Force) {
    Write-Output "Upload keystore already exists: $keystorePath"
    Write-Output "Use -Force only if you intend to replace an unused upload key."
    exit 0
}
if (Test-Path $keystorePath) { Remove-Item -LiteralPath $keystorePath -Force }

$rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
$bytes = New-Object byte[] 24
$rng.GetBytes($bytes)
$rng.Dispose()
$password = [Convert]::ToBase64String($bytes).Replace('+','A').Replace('/','B').Replace('=','')

$previous = $ErrorActionPreference
$ErrorActionPreference = 'Continue'
& $keytool -genkeypair -v -storetype PKCS12 `
    -keystore $keystorePath `
    -alias $Alias `
    -keyalg RSA -keysize 4096 -validity 10000 `
    -storepass $password -keypass $password `
    -dname $DName 2>&1 | Out-Null
$code = $LASTEXITCODE
$ErrorActionPreference = $previous
if ($code -ne 0 -or !(Test-Path $keystorePath)) { throw "keytool failed with exit code $code" }

$meta = [ordered]@{
    keystore = $keystorePath
    alias = $Alias
    storePass = $password
    keyPass = $password
    created = (Get-Date).ToString('o')
    note = 'Google Play Upload Keystore. Back up this folder offline; never commit it to Git.'
}
[IO.File]::WriteAllText($signingJson, ($meta | ConvertTo-Json -Depth 3), [Text.UTF8Encoding]::new($false))

# Restrict NTFS permissions to current user + Administrators
$user = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
& icacls $OutDir /inheritance:r /grant:r "${user}:(OI)(CI)(F)" "BUILTIN\Administrators:(OI)(CI)(F)" | Out-Null

# Print public certificate fingerprint (never prints password)
Write-Output "CREATED GOOGLE PLAY UPLOAD KEYSTORE: $keystorePath"
Write-Output "SIGNING CONFIG (GITIGNORED): $signingJson"
& $keytool -list -v -keystore $keystorePath -alias $Alias -storepass $password | Select-String -Pattern 'Owner:|Valid from:|SHA1:|SHA256:'
