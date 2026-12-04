param([ValidateSet('All','Android','PlayStore','Emulator','Server','Tests')][string]$Target='All', [ValidateSet('Core','Full','HTTPSSetup','MailUpdates')][string]$Validation='Core')
$ErrorActionPreference='Stop'
$root=$PSScriptRoot
if($root -ne 'D:\OnMakeSrc\OnTechChat') { throw 'Use D:\OnMakeSrc\OnTechChat\build.ps1 only.' }
$config=Get-Content "$root\build.config.json" -Raw | ConvertFrom-Json
[xml]$appProject=Get-Content "$root\android\OnTechChat\OnTechChat.csproj" -Raw
$androidVersion=(@($appProject.Project.PropertyGroup | ForEach-Object { $_.ApplicationDisplayVersion } | Where-Object { $_ })[0]).Trim()
$androidCode=(@($appProject.Project.PropertyGroup | ForEach-Object { $_.ApplicationVersion } | Where-Object { $_ })[0]).Trim()
$serverVersion=[regex]::Match((Get-Content "$root\installer\payload.go" -Raw),'const installerVersion = "([0-9.]+)"').Groups[1].Value
if($androidVersion -notmatch '^\d+\.\d+\.\d+$' -or $serverVersion -notmatch '^\d+\.\d+\.\d+$') { throw 'Invalid release version.' }
New-Item -ItemType Directory -Force "$root\.build\logs","$root\output" | Out-Null
try { $lock=[IO.File]::Open("$root\.build\project.lock",'OpenOrCreate','ReadWrite','None') }
catch { throw 'Another project task owns the lock. Do not delete it or start a second build.' }
$started=(Get-Date).ToString('o')
$success=$false
$originalLocation=Get-Location
$savedEnv=@{}
foreach($name in @('DOTNET_ROOT','PATH','JAVA_HOME','ANDROID_HOME','GOTOOLCHAIN','GOCACHE','CGO_ENABLED','GOOS','GOARCH')) {
    $savedEnv[$name]=[Environment]::GetEnvironmentVariable($name,'Process')
}
function Native([string]$exe,[string[]]$arguments,[string]$log) {
    $previous=$ErrorActionPreference
    $ErrorActionPreference='Continue'
    & $exe @arguments 2>&1 | Tee-Object -FilePath "$root\.build\logs\$log"
    $code=$LASTEXITCODE
    $ErrorActionPreference=$previous
    if($code -ne 0) { throw "$exe failed (exit $code). See .build\logs\$log" }
}
function Publish-Atomic([string]$source,[string]$destination) {
    $temp=$destination+'.new'
    Copy-Item -LiteralPath $source -Destination $temp -Force
    if(Test-Path $destination) { [IO.File]::Replace($temp,$destination,(Join-Path "$root\.build" ('previous-'+[IO.Path]::GetFileName($destination))),$true) }
    else { [IO.File]::Move($temp,$destination) }
}
function Publish-Release([string]$source,[string]$filename,[string]$pattern) {
    $destination=Join-Path "$root\output" $filename
    Publish-Atomic $source $destination
    Get-ChildItem "$root\output" -File -Filter $pattern | Where-Object Name -ne $filename | ForEach-Object {
        Move-Item -LiteralPath $_.FullName -Destination (Join-Path "$root\.build" ('previous-'+$_.Name)) -Force
    }
}
function Build-Android([string]$rid,[string]$flavor) {
    $project="$root\android\OnTechChat\OnTechChat.csproj"
    # APK의 Java 리소스와 JNI 등록 파일을 같은 빌드에서 다시 생성합니다.
    foreach($generated in @("$root\.build\obj\$flavor\OnTechChat","$root\.build\bin\$flavor\OnTechChat")) {
        if(Test-Path $generated) { Remove-Item -LiteralPath $generated -Recurse -Force }
    }
    Write-Output "CLEAN ANDROID PACKAGE BUILD: $rid"
    $arguments=@($project,'/restore','/t:SignAndroidPackage','/m:2','/v:minimal','/nologo',
        '/p:Configuration=Release',"/p:RuntimeIdentifier=$rid","/p:BuildFlavor=$flavor",
        '/p:OnTechCanonicalBuild=true',"/p:AndroidSdkDirectory=$($config.androidSdk)",
        "/p:JavaSdkDirectory=$($config.javaSdk)",'/p:EmbedAssembliesIntoApk=true',
        '/p:AndroidEnableFastDeployment=false')
    Native $config.msbuild $arguments "android-$flavor-build.log"
    $apks=@(Get-ChildItem "$root\.build\bin\$flavor\OnTechChat" -Recurse -Filter '*-Signed.apk')
    if($apks.Count -ne 1) { throw "Expected one signed $rid APK; found $($apks.Count)" }
    $apk=$apks[0].FullName
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $bundle=[IO.Compression.ZipFile]::OpenRead($apk)
    try {
        $abi=if($rid -eq 'android-arm64'){'arm64-v8a'}else{'x86_64'}
        foreach($required in @("AndroidManifest.xml","classes.dex","lib/$abi/libmonodroid.so","kotlin/kotlin.kotlin_builtins","client_analytics.proto","firebase-encoders.properties","META-INF/androidx.startup_startup-runtime.version")) {
            if(!$bundle.GetEntry($required)) { throw "Incomplete Android APK payload: $required" }
        }
        Write-Output "APK PAYLOAD VERIFIED: $($bundle.Entries.Count) entries"
    } finally { $bundle.Dispose() }
    $bt=Join-Path $config.androidSdk "build-tools\$($config.androidBuildTools)"
    Native "$($config.javaSdk)\bin\java.exe" @('-jar',"$bt\lib\apksigner.jar",'verify','--verbose','--print-certs',$apk) "android-$flavor-signature.log"
    Native "$bt\zipalign.exe" @('-c','-P','16','4',$apk) "android-$flavor-alignment.log"
    Native "$bt\aapt2.exe" @('dump','badging',$apk) "android-$flavor-package.log" | Out-Null
    $destination=if($rid -eq 'android-arm64') { "$root\output\OnTechChat-v$androidVersion-arm64.apk" } else { "$root\.build\OnTechChat-emulator-x64.apk" }
    if($rid -eq 'android-arm64') { Publish-Release $apk "OnTechChat-v$androidVersion-arm64.apk" 'OnTechChat*.apk' }
    else { Publish-Atomic $apk $destination }
    Write-Output "VERIFIED APK: $destination"
}
function Build-PlayStoreBundle {
    $project="$root\android\OnTechChat\OnTechChat.csproj"
    $signingFile="$root\.build\play-keys\signing.json"
    $ks=$env:ONTECH_PLAY_KEYSTORE
    $ksPass=$env:ONTECH_PLAY_KEYSTORE_PASS
    $ksAlias=$env:ONTECH_PLAY_KEY_ALIAS
    $keyPass=$env:ONTECH_PLAY_KEY_PASS
    if([string]::IsNullOrWhiteSpace($ks) -and (Test-Path $signingFile)) {
        $cfg=Get-Content $signingFile -Raw | ConvertFrom-Json
        $ks=$cfg.keystore; $ksPass=$cfg.storePass; $ksAlias=$cfg.alias; $keyPass=$cfg.keyPass
    }
    if([string]::IsNullOrWhiteSpace($ks) -or !(Test-Path $ks) -or [string]::IsNullOrWhiteSpace($ksPass) -or [string]::IsNullOrWhiteSpace($ksAlias) -or [string]::IsNullOrWhiteSpace($keyPass)) {
        throw "Google Play release upload keystore is required. Run .\scripts\new-play-upload-key.ps1 or set ONTECH_PLAY_KEYSTORE/ONTECH_PLAY_KEYSTORE_PASS/ONTECH_PLAY_KEY_ALIAS/ONTECH_PLAY_KEY_PASS."
    }
    foreach($generated in @("$root\.build\obj\playstore\OnTechChat","$root\.build\bin\playstore\OnTechChat")) {
        if(Test-Path $generated) { Remove-Item -LiteralPath $generated -Recurse -Force }
    }
    Write-Output "CLEAN GOOGLE PLAY AAB BUILD: android-arm64"
    $arguments=@($project,'/restore','/t:SignAndroidPackage','/m:2','/v:minimal','/nologo',
        '/p:Configuration=Release','/p:BuildFlavor=playstore',
        '/p:OnTechCanonicalBuild=true','/p:OnTechPlayStore=true',
        "/p:AndroidSdkDirectory=$($config.androidSdk)","/p:JavaSdkDirectory=$($config.javaSdk)",
        '/p:AndroidKeyStore=true',"/p:AndroidSigningKeyStore=$ks",
        "/p:AndroidSigningStorePass=$ksPass","/p:AndroidSigningKeyAlias=$ksAlias",
        "/p:AndroidSigningKeyPass=$keyPass")
    Native $config.msbuild $arguments 'android-playstore-build.log'
    $aabs=@(Get-ChildItem "$root\.build\bin\playstore\OnTechChat" -Recurse -Filter '*-Signed.aab')
    if($aabs.Count -ne 1) { throw "Expected one signed Play Store AAB; found $($aabs.Count)" }
    $aab=$aabs[0].FullName
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $bundle=[IO.Compression.ZipFile]::OpenRead($aab)
    try {
        foreach($required in @('BundleConfig.pb','base/manifest/AndroidManifest.xml','base/dex/classes.dex','base/lib/arm64-v8a/libmonodroid.so')) {
            if(!$bundle.GetEntry($required)) { throw "Incomplete Play Store AAB payload: $required" }
        }
        $manifestEntry=$bundle.GetEntry('base/manifest/AndroidManifest.xml')
        $ms=[IO.MemoryStream]::new()
        $s=$manifestEntry.Open(); $s.CopyTo($ms); $s.Dispose()
        $rawText=[Text.Encoding]::UTF8.GetString($ms.ToArray())
        $ms.Dispose()
        if($rawText.Contains('REQUEST_INSTALL_PACKAGES')) { throw 'Play Store AAB must not contain REQUEST_INSTALL_PACKAGES permission.' }
        Write-Output "PLAY STORE AAB PAYLOAD VERIFIED: $($bundle.Entries.Count) entries (no REQUEST_INSTALL_PACKAGES)"
    } finally { $bundle.Dispose() }
    $jarsigner="$($config.javaSdk)\bin\jarsigner.exe"
    Native $jarsigner @('-verify','-verbose','-certs',$aab) 'android-playstore-signature.log'
    $sigLog=Get-Content "$root\.build\logs\android-playstore-signature.log" -Raw
    if($sigLog -notmatch 'jar verified') { throw 'Play Store AAB signature verification failed.' }
    if($sigLog -match 'CN=Android Debug') { throw 'Play Store AAB must not be signed with Android Debug keystore.' }
    $filename="OnTechChat-v$androidVersion-play.aab"
    Publish-Release $aab $filename 'OnTechChat*-play.aab'
    Write-Output "VERIFIED PLAY STORE AAB: $root\output\$filename"
}
function Prepare-SetupAPKBundle {
    $apk="$root\output\OnTechChat-v$androidVersion-arm64.apk"
    if(!(Test-Path $apk)) { throw "Server Setup requires $apk. Run build.ps1 -Target Android or -Target All first." }
    $bt=Join-Path $config.androidSdk "build-tools\$($config.androidBuildTools)"
    $sigOutput=@(& "$($config.javaSdk)\bin\java.exe" -jar "$bt\lib\apksigner.jar" verify --verbose --print-certs $apk 2>&1)
    if($LASTEXITCODE -ne 0) { throw 'Official Android APK signature verification failed.' }
    $sigText=$sigOutput -join "`n"
    $signer=[regex]::Match($sigText,'Signer #1 certificate SHA-256 digest:\s*([0-9a-fA-F]{64})')
    $signerCount=[regex]::Match($sigText,'Number of signers:\s*(\d+)')
    if(!$signer.Success -or !$signerCount.Success -or $signerCount.Groups[1].Value -ne '1') { throw 'Expected exactly one verified Android APK signer.' }
    $badging=@(& "$bt\aapt2.exe" dump badging $apk 2>&1)
    if($LASTEXITCODE -ne 0) { throw 'Official Android APK package inspection failed.' }
    $badgeText=$badging -join "`n"
    $package=[regex]::Match($badgeText,"package: name='([^']+)' versionCode='(\d+)' versionName='([^']+)'")
    $minSdk=[regex]::Match($badgeText,"minSdkVersion:'(\d+)'")
    if(!$package.Success -or !$minSdk.Success) { throw 'Android APK metadata is incomplete.' }
    if($package.Groups[1].Value -ne 'com.ontechdev.chat' -or $package.Groups[2].Value -ne $androidCode -or $package.Groups[3].Value -ne $androidVersion) {
        throw "Android APK does not match project version/package. APK=$($package.Groups[1].Value) $($package.Groups[3].Value) ($($package.Groups[2].Value)); project=com.ontechdev.chat $androidVersion ($androidCode)."
    }
    & "$bt\zipalign.exe" -c -P 16 4 $apk | Out-Null
    if($LASTEXITCODE -ne 0) { throw 'Official Android APK zip alignment verification failed.' }
    $sha=(Get-FileHash $apk -Algorithm SHA256).Hash.ToLowerInvariant()
    $size=(Get-Item $apk).Length
    $bundle="$root\.build\setup-apk"
    if(Test-Path $bundle) { Remove-Item $bundle -Recurse -Force }
    New-Item -ItemType Directory -Force $bundle | Out-Null
    $filename="$sha.apk"
    Copy-Item -LiteralPath $apk -Destination (Join-Path $bundle $filename) -Force
    $release=[ordered]@{
        schema=1; package_name='com.ontechdev.chat'; version_code=[int64]$androidCode; version_name=$androidVersion
        filename=$filename; sha256=$sha; size=[int64]$size; min_sdk=[int]$minSdk.Groups[1].Value
        signing_cert_sha256=$signer.Groups[1].Value.ToLowerInvariant()
        notes="OnTech Chat Android $androidVersion ($androidCode) · 서버 Setup 자동 포함 APK"
    }
    $json=$release | ConvertTo-Json -Depth 4
    $manifest=Join-Path $bundle 'latest.json'
    [IO.File]::WriteAllText($manifest,$json,[Text.UTF8Encoding]::new($false))
    return [pscustomobject]@{Manifest=$manifest;APK=(Join-Path $bundle $filename);Filename=$filename;SHA256=$sha;Size=$size;Signer=$release.signing_cert_sha256}
}
function Test-Android {
    foreach($name in @('Tests','NotificationPolicy.Tests')) {
        Native $config.msbuild @("$root\android\$name\$name.csproj",'/restore','/t:Build','/v:minimal','/nologo','/p:Configuration=Release','/p:BuildFlavor=tests','/p:OnTechCanonicalBuild=true') "$name-build.log"
        Native $config.dotnet @("$root\.build\bin\tests\$name\Release\net10.0\$name.dll") "$name-test.log"
    }
}
function Test-Server {
    if($Validation -eq 'MailUpdates') {
        Set-Location "$root\server"
        Native (Join-Path $root $config.go) @('test','./...','-v','-run','Test(Mail|IMAP|Discovery|SelectedAuthentication|InvalidRecipient|GitHub|Location)') 'mail-updates-server-test.log'
        Set-Location "$root\installer"
        Native (Join-Path $root $config.go) @('test','./...','-v','-run','Test(Inno|EmbeddedPayload|UnifiedRuntimeDispatch|ProgramReplacementRollback|ServiceRegistrationPreservesExistingAccount)') 'mail-updates-installer-test.log'
    } elseif($Validation -eq 'HTTPSSetup') {
        Set-Location "$root\server"
        Native (Join-Path $root $config.go) @('test','./...','-v','-run','TestAutoHTTPS') 'https-server-test.log'
        Set-Location "$root\installer"
        Native (Join-Path $root $config.go) @('test','./...','-v','-run','Test(AutoHTTPS|Inno|EmbeddedPayload|UnifiedRuntimeDispatch|ProgramReplacementRollback|ServiceRegistrationPreservesExistingAccount)') 'https-setup-test.log'
    } elseif($Validation -eq 'Core') {
        Set-Location "$root\server"
        Native (Join-Path $root $config.go) @('test','./...','-v','-timeout','5m','-run','Test(GitHub|AutoHTTPS|PersistentSession|HTTPUserAdministrationAndSessionRevocation|Location|AllFriends|AI|Agent|Mail|IMAP|Discovery|SelectedAuthentication|InvalidRecipient|RoomDelete|RoomLeave|ChatClear|AuthInboxClear)') 'server-core-test.log'
        Set-Location "$root\installer"
        Native (Join-Path $root $config.go) @('test','./...','-v','-run','TestAutoHTTPS') 'https-installer-core-test.log'
    } else {
        foreach($module in @('server','tray','installer')) {
            Set-Location "$root\$module"
            Native (Join-Path $root $config.go) @('test','./...') "$module-test.log"
        }
    }
    Set-Location $root
}
function Build-Server {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $apkBundle=Prepare-SetupAPKBundle
    Write-Output "EMBEDDED APK: Android $androidVersion ($androidCode), SHA256 $($apkBundle.SHA256)"
    $zipPath="$root\.build\payload.zip"
    if(Test-Path $zipPath) { Remove-Item $zipPath }
    $zip=[IO.Compression.ZipFile]::Open($zipPath,'Create')
    try {
        $entries=@{
            'README.md'="$root\docs\SERVER-README.md"
            'INSTALL-WINDOWS.txt'="$root\docs\INSTALL-WINDOWS.txt"
            'config.example.json'="$root\config.example.json"
            'app.ico'="$root\tray\icons\running.ico"
            'apk-release/latest.json'=$apkBundle.Manifest
            ("apk-release/"+$apkBundle.Filename)=$apkBundle.APK
        }
        Get-ChildItem "$root\docs\server" -File | ForEach-Object { $entries["docs/$($_.Name)"]=$_.FullName }
        foreach($entry in $entries.GetEnumerator()) {
            [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,$entry.Value,$entry.Key) | Out-Null
        }
    } finally { $zip.Dispose() }
    Copy-Item $zipPath "$root\installer\payload.zip" -Force
    Test-Server
    Set-Location "$root\installer"
    Native (Join-Path $root $config.go) @('build','-trimpath','-ldflags=-s -w -H=windowsgui','-o',"$root\.build\OnTechChat.Runtime.exe",'.') 'server-build.log'
    Set-Location $root
    $exe="$root\.build\OnTechChat.Runtime.exe"
    $pe=[IO.File]::ReadAllBytes($exe)
    $header=[BitConverter]::ToInt32($pe,0x3c)
    if([BitConverter]::ToUInt16($pe,$header+4) -ne 0x8664 -or [BitConverter]::ToUInt16($pe,$header+24+68) -ne 2) {
        throw 'The unified Windows executable must be x64 GUI subsystem (no command window).'
    }
    Native $exe @('--verify-payload') 'server-payload-check.log'
    Native $exe @('--version') 'server-version-check.log'
    # Inno Setup is the sole distribution installer; the Go binary is internal.
    $iscc=Join-Path $root $config.innoSetup
    if(!(Test-Path $iscc)) { throw "Inno Setup compiler missing: $iscc" }
    $releaseDir="$root\.build\inno"
    New-Item -ItemType Directory -Force $releaseDir | Out-Null
    Native $iscc @("/DAppVersion=$serverVersion","/DRuntimeSource=$exe","/DReleaseDir=$releaseDir","$root\installer\OnTechChat.iss") 'inno-setup-build.log'
    $setup=Join-Path $releaseDir "OnTechChat-Server-Setup-v$serverVersion-x64.exe"
    if(!(Test-Path $setup) -or (Get-Item $setup).Length -lt 1000000) { throw 'Inno Setup output is missing or incomplete.' }
    $version=(Get-Item $setup).VersionInfo
    if($version.ProductVersion.Trim() -ne $serverVersion -or $version.FileDescription.Trim() -ne 'OnTech Chat Server Inno Setup') { throw 'Inno Setup version metadata mismatch.' }
    Publish-Release $setup "OnTechChat-Server-Setup-v$serverVersion-x64.exe" 'OnTechChat-Server-Setup*.exe'
    $retired="$root\.build\OnTechChat-Server-Setup-x64.exe"
    if(Test-Path $retired) { Remove-Item -LiteralPath $retired -Force }
    Write-Output "INNO SETUP VERIFIED: $setup"
}
try {
    Set-Location $root
    foreach($path in @('releases','artifacts')) {
        if(Test-Path "$root\$path") { throw "Duplicate path detected: $path. Read AGENTS.md before proceeding." }
    }
    foreach($path in @($config.msbuild,$config.dotnet,(Join-Path $root $config.go))) {
        if(!(Test-Path $path)) { throw "Configured tool missing: $path" }
    }
    $env:DOTNET_ROOT=Split-Path $config.dotnet
    $env:JAVA_HOME=$config.javaSdk
    $env:ANDROID_HOME=$config.androidSdk
    $env:PATH=$env:DOTNET_ROOT+';'+$env:JAVA_HOME+'\bin;'+$env:PATH
    $env:GOTOOLCHAIN='local'
    $env:GOCACHE="$root\.build\go-cache"
    $env:CGO_ENABLED='0'; $env:GOOS='windows'; $env:GOARCH='amd64'
    [pscustomobject]@{Status='running';Target=$Target;PID=$PID;Started=$started} | ConvertTo-Json | Set-Content "$root\.build\task.json" -Encoding UTF8
    switch($Target) {
        'All' { Test-Android; Build-Android 'android-arm64' 'arm64'; Build-Server }
        'Android' { Test-Android; Build-Android 'android-arm64' 'arm64' }
        'PlayStore' { Test-Android; Build-PlayStoreBundle }
        'Emulator' { Build-Android 'android-x64' 'x64' }
        'Server' { Build-Server }
        'Tests' { Test-Android; Test-Server }
    }
    if($Target -eq 'Android') { $null=Prepare-SetupAPKBundle }
    if($Target -in @('All','Server','Android')) {
        Publish-Atomic "$root\.build\setup-apk\latest.json" "$root\output\android-update.json"
    }
    $files=Get-ChildItem "$root\output" -File | Where-Object { $_.Extension -in '.apk','.aab','.exe' -or $_.Name -eq 'android-update.json' }
    $manifest=@($files | ForEach-Object {
        [pscustomobject]@{File=$_.Name;Bytes=$_.Length;SHA256=(Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant();Modified=$_.LastWriteTime.ToString('o')}
    })
    $manifest | ConvertTo-Json -Depth 4 | Set-Content "$root\output\manifest.json" -Encoding UTF8
    $manifest | ForEach-Object { "$($_.SHA256)  $($_.File)" } | Set-Content "$root\output\SHA256SUMS.txt" -Encoding UTF8
    $success=$true
    Write-Output "BUILD SUCCESS: $Target"
} finally {
    Set-Location $originalLocation
    foreach($name in $savedEnv.Keys) { [Environment]::SetEnvironmentVariable($name,$savedEnv[$name],'Process') }
    [pscustomobject]@{Status=$(if($success){'completed'}else{'failed'});Target=$Target;Started=$started;Finished=(Get-Date).ToString('o');PID=$PID} | ConvertTo-Json | Set-Content "$root\.build\task.json" -Encoding UTF8
    $lock.Dispose()
}
