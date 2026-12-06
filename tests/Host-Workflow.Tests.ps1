# SPDX-License-Identifier: AGPL-3.0-only
# All CIM responses below are synthetic. No real USB enumeration or writes.
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$sandbox=Join-Path $repo ('.local/host-tests-'+[guid]::NewGuid().ToString('N'))
$deviceRoot=Join-Path $sandbox 'device';$state=Join-Path $sandbox 'state'
New-Item -ItemType Directory -Force -Path (Join-Path $deviceRoot 'documents'),(Join-Path $deviceRoot 'system') | Out-Null
[IO.File]::WriteAllText((Join-Path $deviceRoot 'system/version.txt'),'Kindle 5.16.2.1.1 (synthetic test)')
[IO.File]::WriteAllText((Join-Path $deviceRoot 'documents/book.txt'),'SYNTHETIC ORIGINAL BOOK - preserve')
$global:KT3MockDisk=[pscustomobject]@{Model='Kindle Internal Storage USB Device';InterfaceType='USB';Size=3GB;PNPDeviceID='TEST_DEVICE_ID'}
$global:KT3MockVolume=[pscustomobject]@{DeviceID=$deviceRoot;VolumeSerialNumber='TEST_VOLUME';Size=3GB;DriveType=2;VolumeName='Kindle';FileSystem='FAT32';FreeSpace=2GB}
function global:Get-CimInstance {param($ClassName) if($ClassName -ne 'Win32_DiskDrive'){throw 'Unexpected CIM class'};return $global:KT3MockDisk}
function global:Get-CimAssociatedInstance {
    param($InputObject,$Association)
    if($Association -eq 'Win32_DiskDriveToDiskPartition'){return [pscustomobject]@{TestPartition=1}}
    if($Association -eq 'Win32_LogicalDiskToPartition'){
        return $global:KT3MockVolume
    }
    throw 'Unexpected CIM association'
}
$manage=Join-Path $repo 'scripts/Manage-Kindle.ps1'
$passed=0
function Check($Condition,$Message){if(!$Condition){throw $Message};$script:passed++}
function MustFail([scriptblock]$Body){$failed=$false;try{& $Body | Out-Null}catch{$failed=$true};Check $failed 'Expected refusal did not occur'}
try{
    & $manage -Action Enroll -Model KT3 -Firmware 5.16.2.1.1 -StateDir $state -Execute
    Check (Test-Path -LiteralPath (Join-Path $state 'identity.json')) 'Enrollment missing'
    & $manage -Action Backup -StateDir $state -Execute
    Check (Test-Path -LiteralPath (Join-Path $state 'backup-complete.json')) 'Backup missing'
    $book=(Get-FileHash -LiteralPath (Join-Path $deviceRoot 'documents/book.txt')).Hash
    & $manage -Action Install -StateDir $state
    Check (!(Test-Path -LiteralPath (Join-Path $deviceRoot 'documents/KT3_Standalone.sh'))) 'Preview mutated device'
    MustFail {& $manage -Action Install -StateDir $state -Execute}
    $firstInstall=& $manage -Action Install -StateDir $state -Mode Core -VerifiedJailbreak -Execute
    Check (Test-Path -LiteralPath (Join-Path $deviceRoot 'kt3-standalone/kt3-standalone')) 'Native missing'
    Check ((Get-FileHash -LiteralPath (Join-Path $deviceRoot 'documents/book.txt')).Hash -eq $book) 'Book changed'
    Check (!(Test-Path -LiteralPath (Join-Path $deviceRoot 'kt3-standalone/spirits'))) 'Core installed character assets'
    Check ((Get-Content -LiteralPath (Join-Path $deviceRoot 'kt3-standalone/mode.txt') -Raw).Trim() -eq 'core') 'Core mode missing'
    Check ((Test-Path -LiteralPath (Join-Path $deviceRoot 'documents/KT3_PrintPet.sh')) -and (Test-Path -LiteralPath (Join-Path $deviceRoot 'documents/KT3_Bluetooth.sh'))) 'Public entries missing'
    $privateMarker=Join-Path $deviceRoot 'kt3-printpet/app-id.txt'
    New-Item -ItemType Directory -Path (Split-Path -Parent $privateMarker) | Out-Null
    [IO.File]::WriteAllText($privateMarker,'KT3_PrintPet 0.6.0-local.1')
    $publicEntry=Join-Path $deviceRoot 'documents/KT3_PrintPet.sh'
    $entryBytes=[IO.File]::ReadAllBytes($publicEntry)
    [IO.File]::WriteAllText($publicEntry,'BASE=/mnt/us/kt3-printpet')
    MustFail {& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute}
    Check ((Get-Content -LiteralPath $publicEntry -Raw) -eq 'BASE=/mnt/us/kt3-printpet') 'Private launcher was replaced'
    [IO.File]::WriteAllBytes($publicEntry,$entryBytes)
    $again=& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute
    Check ($again.ChangedFiles -eq 0 -and !$again.Record) 'Identical files were needlessly rewritten'
    $oldMarker=Join-Path $deviceRoot 'kt3-standalone/app-id.txt'
    $oldNative=Join-Path $deviceRoot 'kt3-standalone/kt3-standalone'
    [IO.File]::WriteAllText($oldMarker,"KT3_PrintPet 0.5.0-rc1"+[char]10)
    [IO.File]::WriteAllText($oldNative,'SYNTHETIC PREVIOUS RELEASE')
    $existingConfig=Join-Path $deviceRoot 'kt3-standalone/config.json'
    $existingConfigHash=(Get-FileHash -LiteralPath $existingConfig).Hash
    $legacyUpgrade=& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute
    Check ($legacyUpgrade.ChangedFiles -eq 2) 'Previous public release did not upgrade the binary and app marker'
    Check ((Get-Content -LiteralPath $oldMarker -Raw).Trim() -eq 'KT3_PrintPet 0.6.0-rc1') 'Previous marker survived upgrade'
    Check ((Get-FileHash -LiteralPath $existingConfig).Hash -eq $existingConfigHash) 'Previous configuration changed during upgrade'
    & $manage -Action Rollback -StateDir $state -ChangePath $legacyUpgrade.Record -Execute | Out-Null
    Check ((Get-Content -LiteralPath $oldMarker -Raw).Trim() -eq 'KT3_PrintPet 0.5.0-rc1' -and
        (Get-Content -LiteralPath $oldNative -Raw) -eq 'SYNTHETIC PREVIOUS RELEASE') 'Previous binary and marker were not restored'
    & $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute | Out-Null
    $guard=Join-Path $deviceRoot 'kt3-standalone/guard.sh'
    [IO.File]::WriteAllText($guard,'SYNTHETIC PREVIOUS GUARD')
    $updated=& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute
    Check ($updated.ChangedFiles -eq 1) 'Changed-file upgrade did not limit its writes'
    $beforeGuard=Join-Path $updated.Record 'before/kt3-standalone/guard.sh'
    Check ((Test-Path -LiteralPath $beforeGuard) -and (Get-Content -LiteralPath $beforeGuard -Raw) -eq 'SYNTHETIC PREVIOUS GUARD') 'Overwrite backup missing'
    $prefs=Join-Path $deviceRoot 'kt3-standalone/preferences.json';[IO.File]::WriteAllText($prefs,'{"version":1,"role":"fish","art":"portrait","motion":false,"sound":false,"volume":35}')
    $prefsHash=(Get-FileHash -LiteralPath $prefs).Hash
    $unrecorded=Join-Path $deviceRoot 'kt3-standalone/keep-user-file.txt';[IO.File]::WriteAllText($unrecorded,'SYNTHETIC USER FILE')
    & $manage -Action Rollback -StateDir $state -ChangePath $updated.Record | Out-Null
    Check ((Get-Content -LiteralPath $guard -Raw) -ne 'SYNTHETIC PREVIOUS GUARD') 'Rollback preview changed a file'
    & $manage -Action Rollback -StateDir $state -ChangePath $updated.Record -Execute | Out-Null
    Check ((Get-Content -LiteralPath $guard -Raw) -eq 'SYNTHETIC PREVIOUS GUARD') 'Rollback failed to restore its exact backup'
    Check ((Test-Path -LiteralPath $unrecorded) -and (Get-FileHash -LiteralPath $prefs).Hash -eq $prefsHash) 'Rollback deleted unrecorded user data or changed preferences'
    & $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute | Out-Null
    $configTarget=Join-Path $deviceRoot 'kt3-standalone/config.json';$configHash=(Get-FileHash -LiteralPath $configTarget).Hash
    $spirit=& $manage -Action Install -StateDir $state -Mode Spirit -AssetPackPath (Join-Path $repo '.local/demo-pack') -VerifiedJailbreak -Execute
    Check ((Get-Content -LiteralPath (Join-Path $deviceRoot 'kt3-standalone/mode.txt') -Raw).Trim() -eq 'spirit') 'Spirit mode missing'
    Check (Test-Path -LiteralPath (Join-Path $deviceRoot 'kt3-standalone/spirits/manifest.json')) 'Converted asset manifest missing'
    Check ((Get-FileHash -LiteralPath $configTarget).Hash -eq $configHash -and (Get-FileHash -LiteralPath $prefs).Hash -eq $prefsHash) 'Upgrade overwrote config or preferences'
    $spiritAgain=& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute
    Check ($spiritAgain.Mode -eq 'spirit' -and $spiritAgain.ChangedFiles -eq 0) 'Implicit upgrade reset mode or rewrote unchanged media'
    $managedImage=Join-Path $deviceRoot 'kt3-standalone/spirits/images/fish/portrait.png'
    [IO.File]::AppendAllText($managedImage,'SYNTHETIC POST-INSTALL EDIT')
    MustFail {& $manage -Action Rollback -StateDir $state -ChangePath $spirit.Record -Execute}
    Check ((Test-Path -LiteralPath $managedImage) -and (Get-FileHash -LiteralPath (Join-Path $deviceRoot 'documents/book.txt')).Hash -eq $book) 'Rollback refusal damaged user files'
    # Restore only the synthetic test target, then exercise removal of new assets.
    Copy-Item -LiteralPath (Join-Path $repo '.local/demo-pack/images/fish/portrait.png') -Destination $managedImage -Force
    & $manage -Action Rollback -StateDir $state -ChangePath $spirit.Record -Execute | Out-Null
    Check (!(Test-Path -LiteralPath $managedImage) -and (Test-Path -LiteralPath $unrecorded)) 'Rollback removed an unrecorded file or retained its own new image'
    Check ((Get-FileHash -LiteralPath $configTarget).Hash -eq $configHash -and (Get-FileHash -LiteralPath $prefs).Hash -eq $prefsHash) 'Rollback changed config or preferences'
    $badPack=Join-Path $sandbox 'bad-pack';New-Item -ItemType Directory -Path $badPack | Out-Null
    [IO.File]::WriteAllText((Join-Path $badPack 'manifest.json'),'{"version":1,"roles":[{"id":"fish","name":"TEST_ROLE","portrait":"../outside.png","scenes":{},"voices":{}}]}')
    MustFail {& $manage -Action Install -StateDir $state -Mode Spirit -AssetPackPath $badPack -VerifiedJailbreak -Execute}
    Check (((Get-Content -LiteralPath (Join-Path $deviceRoot 'kt3-standalone/mode.txt') -Raw).Trim() -eq 'core') -and (Get-FileHash -LiteralPath $prefs).Hash -eq $prefsHash) 'Rejected asset pack changed mode or preferences'
    . (Join-Path $repo 'scripts/Kindle.Common.ps1')
    $forged=Join-Path $state 'changes/forged-test'
    Save-PrivateJson (Join-Path $forged 'files.json') @{action='Install';version='0.6.0-rc1';key=(Get-DeviceKey ([pscustomobject]@{Disk=$global:KT3MockDisk;Volume=$global:KT3MockVolume}));files=@(@{path='documents/book.txt';previously_existed=$false;sha256=$book;verified=$true})}
    MustFail {& $manage -Action Rollback -StateDir $state -ChangePath $forged -Execute}
    Check ((Get-FileHash -LiteralPath (Join-Path $deviceRoot 'documents/book.txt')).Hash -eq $book) 'Forged rollback path touched a book'
    MustFail {& $manage -Action ImportPrinter -StateDir $state -CredentialPath (Join-Path $repo 'examples/bambu-credentials.example.json') -Execute}
    $global:KT3MockVolume.VolumeSerialNumber='TEST_OTHER_VOLUME'
    MustFail {& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute}
    $global:KT3MockVolume.VolumeSerialNumber='TEST_VOLUME'
    [IO.File]::WriteAllText((Join-Path $deviceRoot 'system/version.txt'),'Kindle 5.18.0')
    MustFail {& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute}
    [IO.File]::WriteAllText((Join-Path $deviceRoot 'system/version.txt'),'Kindle 5.16.2.1.1 (synthetic test)')
    . (Join-Path $repo 'scripts/Kindle.Common.ps1')
    MustFail {Resolve-DevicePath $deviceRoot '../outside'}
    $bad=Join-Path $state 'malformed.private.json'
    [IO.File]::WriteAllText($bad,'{"token":"SECRET_TEST_MALFORMED",')
    $safe=$false
    try{Assert-Credentials $bad}catch{$safe=($_.ToString() -notmatch 'SECRET_TEST_MALFORMED')}
    Check $safe 'Malformed credential error leaked input or was not rejected'
    $record=Get-Content -LiteralPath (Join-Path $state 'backup-complete.json') -Raw | ConvertFrom-Json
    [IO.File]::WriteAllText((Join-Path $record.folder 'documents/book.txt'),'tampered')
    MustFail {& $manage -Action Install -StateDir $state -VerifiedJailbreak -Execute}
    Write-Output "PASS: $passed host workflow assertions; synthetic filesystem/CIM only"
}finally{
    Remove-Item Function:\Get-CimInstance,Function:\Get-CimAssociatedInstance -ErrorAction SilentlyContinue
    Remove-Variable KT3MockDisk,KT3MockVolume -Scope Global -ErrorAction SilentlyContinue
    # Keep the small synthetic artifacts in ignored .local for inspection; no recursive delete.
}
