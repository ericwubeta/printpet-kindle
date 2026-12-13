# SPDX-License-Identifier: AGPL-3.0-only
param(
    [ValidateSet('Discover','Enroll','Backup','Install','Rollback','ImportPrinter')][string]$Action='Discover',
    [string]$Model='', [string]$Firmware='', [string]$StateDir='',
    [string]$ConfigPath='', [string]$CredentialPath='',
    [ValidateSet('Core','Spirit')][string]$Mode='Core', [string]$AssetPackPath='', [string]$FontPath='', [string]$ChangePath='',
    [switch]$VerifiedJailbreak, [switch]$Execute
)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'Kindle.Common.ps1')
$repo=Split-Path $PSScriptRoot -Parent
if(!$StateDir){$StateDir=Join-Path $repo '.local/session'}
$StateDir=[IO.Path]::GetFullPath($StateDir)
if($Action -eq 'Discover'){
    Get-CimInstance Win32_DiskDrive | Where-Object {$_.InterfaceType -eq 'USB'} | Select-Object Model,Size,InterfaceType
    Get-KindleCandidates | ForEach-Object {[pscustomobject]@{Root=$_.Root;Label=$_.Volume.VolumeName;Bytes=$_.Volume.Size;Free=$_.Volume.FreeSpace;FileSystem=$_.Volume.FileSystem}}
    return
}
if($Action -eq 'Enroll'){
    if($Model -ne 'KT3' -or $Firmware -ne '5.16.2.1.1'){throw 'Confirm device model and firmware on Kindle first; only KT3/5.16.2.1.1 supported'}
    $devices=@(Get-KindleCandidates)
    if($devices.Count -ne 1){throw 'Expected exactly one Kindle volume'}
    $device=$devices[0]; Assert-DeviceShape $device; Assert-StateLocation $StateDir $device
    if(Test-Path -LiteralPath (Join-Path $StateDir 'identity.json')){throw 'Enrollment exists; use current identity or a new local StateDir, never overwrite blindly'}
    if(!$Execute){Write-Output 'Plan: enroll the uniquely detected Kindle into local private state';return}
    Save-PrivateJson (Join-Path $StateDir 'identity.json') @{key=(Get-DeviceKey $device);model=$Model;firmware=$Firmware;at=(Get-Date -Format o)}
    Write-Output 'Enrolled. No device files written.'; return
}
$device=Resolve-Kindle $StateDir
Assert-StateLocation $StateDir $device
if($Action -eq 'Backup'){
    if(Test-Path -LiteralPath (Join-Path $device.Root 'kt3-standalone/bambu-import.json')){throw 'Pending plaintext credential on USB; resolve it before generic backup'}
    $files=@(Get-ChildItem -LiteralPath $device.Root -Force -Recurse -File)
    if($files.Count -eq 0){throw 'No user files to back up'}
    foreach($f in $files){Assert-NoReparsePath $f.FullName}
    if(!$Execute){Write-Output "Plan: back up $($files.Count) visible files to local state; no firmware image";return}
    Save-PrivateJson (Join-Path $StateDir 'backup-in-progress.json') @{at=(Get-Date -Format o);key=(Get-DeviceKey $device)}
    $folder=Join-Path $StateDir ('backups/user-storage-'+(Get-Date -Format 'yyyyMMdd-HHmmss')+'-'+[guid]::NewGuid().ToString('N').Substring(0,8))
    New-Item -ItemType Directory -Path $folder | Out-Null
    $rows=@();$prefix=$device.Root.TrimEnd('\')+'\'
    foreach($f in $files){
        $again=Resolve-Kindle $StateDir
        if($again.Root -ne $device.Root){throw 'Drive mapping changed during backup; restart the backup'}
        $relative=$f.FullName.Substring($prefix.Length)
        $destination=Resolve-DevicePath $folder $relative
        Copy-VerifiedFile $f.FullName $destination
        $rows+=@{path=$relative;bytes=$f.Length;sha256=(Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash}
    }
    $rows | ForEach-Object {[pscustomobject]$_} | Export-Csv -LiteralPath (Join-Path $folder 'manifest.csv') -NoTypeInformation -Encoding UTF8
    Save-PrivateJson (Join-Path $StateDir 'backup-complete.json') @{key=(Get-DeviceKey $device);folder=$folder;count=$rows.Count;verified=$true;at=(Get-Date -Format o)}
    Remove-Item -LiteralPath (Join-Path $StateDir 'backup-in-progress.json')
    Write-Output "Verified user-storage backup: $($rows.Count) files; $folder";return
}
Assert-Backup $StateDir $device
$mutation=Join-Path $StateDir ('changes/'+(Get-Date -Format 'yyyyMMdd-HHmmss')+'-'+[guid]::NewGuid().ToString('N').Substring(0,8))
if($Action -eq 'ImportPrinter'){
    if(!$CredentialPath){throw 'Provide your own local private CredentialPath'}
    Assert-Credentials $CredentialPath
    $relative='kt3-standalone/bambu-import.json'
    if(Test-Path -LiteralPath (Resolve-DevicePath $device.Root $relative)){throw 'Pending USB credential exists; inspect, do not overwrite'}
    if(!$Execute){Write-Output 'Plan: temporary plaintext USB credential import; removed only after successful device launch';return}
    $again=Resolve-Kindle $StateDir
    Save-PrivateJson (Join-Path $mutation 'files.json') @{action=$Action;files=@(@{path=$relative;contains_private_credentials=$true;previously_existed=$false;verified=$false})}
    Copy-VerifiedFile $CredentialPath (Resolve-DevicePath $again.Root $relative)
    Save-PrivateJson (Join-Path $mutation 'files.json') @{action=$Action;files=@(@{path=$relative;contains_private_credentials=$true;previously_existed=$false;verified=$true})}
    Write-Output 'Staged privately. Launch on Kindle, then verify root mode and USB copy removal.';return
}
if($Action -eq 'Install'){
    if($Execute -and !$VerifiedJailbreak){throw 'Install requires an already-working compatible jailbreak; attest with -VerifiedJailbreak after verifying it. This installer does not jailbreak devices.'}
    $build=Join-Path $repo '.local/build'
    $manifest=Assert-PublicBuild $repo
    $binary=Join-Path $build 'kt3-standalone'
    $existingLauncher=Resolve-DevicePath $device.Root 'documents/KT3_PrintPet.sh'
    if((Test-Path -LiteralPath (Resolve-DevicePath $device.Root 'kt3-printpet/app-id.txt') -PathType Leaf) -and
       (Test-Path -LiteralPath $existingLauncher -PathType Leaf) -and
       ((Get-Content -LiteralPath $existingLauncher -Raw) -match '/mnt/us/kt3-printpet(?:\s|/|$)')){
        throw 'The private PrintPet entry is still active. Use its original update workflow.'
    }
    $modePath=Resolve-DevicePath $device.Root 'kt3-standalone/mode.txt'
    if(!$PSBoundParameters.ContainsKey('Mode') -and (Test-Path -LiteralPath $modePath -PathType Leaf)){
        $savedMode=(Get-Content -LiteralPath $modePath -Raw).Trim()
        if($savedMode -cnotin @('core','spirit')){throw 'Existing mode is not recognized; inspect it before choosing an explicit mode'}
        $Mode=$savedMode
    }
    $selectedMode=$Mode.ToLowerInvariant()
    if($selectedMode -eq 'core' -and $AssetPackPath){throw 'AssetPackPath is only used with Spirit mode'}
    $configTarget=Resolve-DevicePath $device.Root 'kt3-standalone/config.json'
    if(Test-Path -LiteralPath $configTarget -PathType Leaf){$configInput=$configTarget}else{
        $configInput=$ConfigPath;if(!$configInput){$configInput=Join-Path $repo 'examples/config.example.json'}
    }
    $configInput=[IO.Path]::GetFullPath($configInput)
    Assert-NoReparsePath $configInput
    & (Join-Path $build 'dashboard-windows.exe') screen --dry-run --config $configInput --base (Join-Path $repo '.local/preview') | Out-Null
    if($LASTEXITCODE -ne 0){throw 'Configuration validation failed'}
    $entries=New-Object 'System.Collections.Generic.List[object]'
    $sources=[ordered]@{'documents/KT3_Standalone.sh'='device/KT3_Standalone.sh';'documents/KT3_PrintPet.sh'='device/KT3_PrintPet.sh';'documents/KT3_Bluetooth.sh'='device/KT3_Bluetooth.sh';'documents/KT3_Environment_Check.sh'='device/Check-Environment.sh';'kt3-standalone/guard.sh'='device/guard.sh';'kt3-standalone/kt3-standalone'='.local/build/kt3-standalone'}
    if($FontPath){
        $fontFull=[IO.Path]::GetFullPath($FontPath)
        Assert-NoReparsePath $fontFull
        if(!(Test-Path -LiteralPath $fontFull -PathType Leaf) -or ([IO.Path]::GetExtension($fontFull) -notin @('.ttf','.otf','.ttc'))){throw 'FontPath must point to an existing .ttf, .otf, or .ttc font file'}
        $sources['kt3-standalone/font.ttf']=$fontFull
    }
    if(!(Test-Path -LiteralPath $configTarget -PathType Leaf)){$sources['kt3-standalone/config.json']=$configInput}
    foreach($relative in $sources.Keys){
        $source=$sources[$relative];if(![IO.Path]::IsPathRooted($source)){$source=Resolve-DevicePath $repo $source};Assert-NoReparsePath $source
        $entries.Add([pscustomobject]@{Path=$relative;Source=$source;Content=$null;SHA256=(Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash;Bytes=(Get-Item -LiteralPath $source).Length;Preserve=($relative -eq 'kt3-standalone/config.json')})
    }
    foreach($pair in @(@('kt3-standalone/app-id.txt',"KT3_PrintPet 0.7.0-rc1`n"),@('kt3-standalone/mode.txt',($selectedMode+"`n")))){
        $entries.Add([pscustomobject]@{Path=$pair[0];Source=$null;Content=$pair[1];SHA256=(Get-UTF8Hash $pair[1]);Bytes=[Text.Encoding]::UTF8.GetByteCount($pair[1]);Preserve=$false})
    }
    if($selectedMode -eq 'spirit'){
        if(!$AssetPackPath){
            $existingPack=Resolve-DevicePath $device.Root 'kt3-standalone/spirits/manifest.json'
            if(Test-Path -LiteralPath $existingPack -PathType Leaf){$AssetPackPath=Split-Path $existingPack -Parent}else{$AssetPackPath=Join-Path $repo '.local/demo-pack'}
        }
        foreach($asset in @(Get-SpiritAssetFiles $AssetPackPath)){
            $entries.Add([pscustomobject]@{Path=('kt3-standalone/spirits/'+$asset.Path);Source=$asset.Source;Content=$null;SHA256=$asset.SHA256;Bytes=$asset.Bytes;Preserve=$false})
        }
    }
    $changed=@();$unchanged=0
    foreach($entry in $entries){
        Assert-ManagedPrintPetPath $entry.Path
        $dest=Resolve-DevicePath $device.Root $entry.Path
        if((Test-Path -LiteralPath $dest -PathType Leaf) -and (Get-FileHash -LiteralPath $dest -Algorithm SHA256).Hash -eq $entry.SHA256){$unchanged++;continue}
        if(Test-Path -LiteralPath $dest -PathType Container){throw 'Managed file target is a directory'}
        $changed+=@($entry)
    }
    $required=[long]100MB
    foreach($entry in $changed){$required+=[long]$entry.Bytes}
    if($device.Volume.FreeSpace -lt $required){throw 'Need changed package bytes plus 100 MiB free reserve'}
    if(!$Execute){[pscustomobject]@{Action='Install';DryRun=$true;Mode=$selectedMode;ChangedFiles=$changed.Count;UnchangedFiles=$unchanged;ExistingConfigPreserved=(Test-Path -LiteralPath $configTarget -PathType Leaf)};return}
    if($changed.Count -eq 0){[pscustomobject]@{Action='Install';Mode=$selectedMode;ChangedFiles=0;UnchangedFiles=$unchanged;Record=$null};return}
    $protected=Get-ProtectedKindleFiles $device @($entries | ForEach-Object {$_.Path})
    $record=@{action='Install';version=$manifest.version;key=(Get-DeviceKey $device);mode=$selectedMode;files=@();complete=$false;physical_acceptance='not verified'}
    foreach($entry in $changed){
        $again=Resolve-Kindle $StateDir;if($again.Root -ne $device.Root){throw 'Drive mapping changed during install'}
        $dest=Resolve-DevicePath $again.Root $entry.Path;$exists=Test-Path -LiteralPath $dest -PathType Leaf;$beforeHash=$null
        if($exists){$beforeHash=(Get-FileHash -LiteralPath $dest -Algorithm SHA256).Hash;Copy-VerifiedFile $dest (Resolve-DevicePath (Join-Path $mutation 'before') $entry.Path)}
        $row=@{path=$entry.Path;previously_existed=[bool]$exists;previous_sha256=$beforeHash;sha256=$entry.SHA256;verified=$false;preserve_user_data=[bool]$entry.Preserve}
        $record.files+=@($row);Save-PrivateJson (Join-Path $mutation 'files.json') $record
        if($entry.Source){Copy-VerifiedFile $entry.Source $dest}else{
            New-Item -ItemType Directory -Path (Split-Path $dest -Parent) -Force | Out-Null
            [IO.File]::WriteAllBytes($dest,[Text.Encoding]::UTF8.GetBytes($entry.Content))
        }
        if((Get-FileHash -LiteralPath $dest -Algorithm SHA256).Hash -ne $entry.SHA256){throw 'Installed file hash mismatch'}
        $row.verified=$true;Save-PrivateJson (Join-Path $mutation 'files.json') $record
    }
    Assert-ProtectedKindleFiles $device $protected
    $record.complete=$true;Save-PrivateJson (Join-Path $mutation 'files.json') $record
    [pscustomobject]@{Action='Install';Mode=$selectedMode;ChangedFiles=$changed.Count;UnchangedFiles=$unchanged;Record=$mutation;ProtectedUnchanged=$true;PhysicalAcceptance='pending'}
    return
}
if($Action -eq 'Rollback'){
    if(!$ChangePath){throw 'Provide the local install change directory or files.json with -ChangePath'}
    $change=[IO.Path]::GetFullPath($ChangePath)
    if(Test-Path -LiteralPath $change -PathType Container){$change=Join-Path $change 'files.json'}
    $allowed=[IO.Path]::GetFullPath((Join-Path $StateDir 'changes')).TrimEnd('\')+'\'
    if(!$change.StartsWith($allowed,[StringComparison]::OrdinalIgnoreCase)){throw 'Rollback record must be inside this local StateDir/changes'}
    $record=Read-PublicJson $change
    if($record.action -cne 'Install' -or $record.version -cne '0.7.0-rc1' -or $record.key -ne (Get-DeviceKey $device)){throw 'Rollback record is not an install for this device and version'}
    $changeDir=Split-Path $change -Parent;$operations=@();$preserved=0;$seen=@{}
    foreach($row in @($record.files)){
        $relative=[string]$row.path;Assert-ManagedPrintPetPath $relative
        if($seen.ContainsKey($relative) -or $row.previously_existed -isnot [bool] -or [string]$row.sha256 -notmatch '^[A-Fa-f0-9]{64}$'){throw 'Invalid rollback manifest'}
        $seen[$relative]=$true
        if($relative -eq 'kt3-standalone/config.json' -or ($row.PSObject.Properties.Name -contains 'preserve_user_data' -and $row.preserve_user_data)){$preserved++;continue}
        $target=Resolve-DevicePath $device.Root $relative;$current=$null
        if(Test-Path -LiteralPath $target -PathType Leaf){$current=(Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash}
        if(Test-Path -LiteralPath $target -PathType Container){throw 'Rollback file target became a directory'}
        if($row.previously_existed){
            $before=Resolve-DevicePath (Join-Path $changeDir 'before') $relative
            if(!(Test-Path -LiteralPath $before -PathType Leaf) -or (Get-FileHash -LiteralPath $before -Algorithm SHA256).Hash -ne $row.previous_sha256){throw 'Rollback backup hash mismatch'}
            if($current -eq $row.previous_sha256){continue}
            if($current -and $current -ne $row.sha256){throw 'A managed file changed after installation; nothing rolled back'}
            $operations+=@{path=$relative;kind='restore';source=$before;expected=$row.previous_sha256;observed=$current}
        }else{
            if(!$current){continue}
            if($current -ne $row.sha256){throw 'A new managed file changed after installation; nothing rolled back'}
            $operations+=@{path=$relative;kind='remove';source=$null;expected=$null;observed=$current}
        }
    }
    if(!$Execute){[pscustomobject]@{Action='Rollback';DryRun=$true;Files=$operations.Count;UserDataPreserved=$preserved};return}
    $protected=Get-ProtectedKindleFiles $device @($operations | ForEach-Object {$_.path})
    foreach($op in $operations){
        $again=Resolve-Kindle $StateDir;if($again.Root -ne $device.Root){throw 'Drive mapping changed during rollback'}
        $target=Resolve-DevicePath $again.Root $op.path
        $current=$null;if(Test-Path -LiteralPath $target -PathType Leaf){$current=(Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash}
        if($current -ne $op.observed){throw 'A rollback target changed after preflight; stopped before touching that file'}
        if($op.kind -eq 'restore'){
            if((Get-FileHash -LiteralPath $op.source -Algorithm SHA256).Hash -ne $op.expected){throw 'Rollback backup changed after preflight'}
            Copy-VerifiedFile $op.source $target
            if((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $op.expected){throw 'Restored file differs from rollback manifest'}
        }else{Remove-Item -LiteralPath $target}
    }
    Assert-ProtectedKindleFiles $device $protected
    Save-PrivateJson (Join-Path $changeDir 'rollback-complete.json') @{key=(Get-DeviceKey $device);at=(Get-Date -Format o);files=$operations.Count;user_data_preserved=$preserved}
    [pscustomobject]@{Action='Rollback';Files=$operations.Count;UserDataPreserved=$preserved;ProtectedUnchanged=$true}
    return
}
