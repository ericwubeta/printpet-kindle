# SPDX-License-Identifier: AGPL-3.0-only
Set-StrictMode -Version 2
function Get-KindleCandidates {
    $found=@()
    foreach($disk in @(Get-CimInstance Win32_DiskDrive | Where-Object {$_.InterfaceType -eq 'USB' -and $_.Model -match 'Kindle'})){
        foreach($part in @(Get-CimAssociatedInstance -InputObject $disk -Association Win32_DiskDriveToDiskPartition)){
            foreach($vol in @(Get-CimAssociatedInstance -InputObject $part -Association Win32_LogicalDiskToPartition)){
                $found += [pscustomobject]@{Disk=$disk;Volume=$vol;Root=$vol.DeviceID+'\'}
            }
        }
    }
    return $found
}
function Get-DeviceKey($Device){ return "$($Device.Disk.PNPDeviceID)|$($Device.Disk.Size)|$($Device.Volume.VolumeSerialNumber)|$($Device.Volume.Size)" }
function Assert-DeviceShape($Device){
    if($Device.Disk.InterfaceType -ne 'USB' -or $Device.Disk.Model -notmatch 'Kindle' -or $Device.Volume.DriveType -ne 2 -or $Device.Volume.VolumeName -ne 'Kindle' -or $Device.Volume.FileSystem -ne 'FAT32'){throw 'Not a supported Kindle USB FAT32 volume'}
    if($Device.Volume.DeviceID -eq $env:SystemDrive){throw 'Refusing system volume'}
    if($Device.Disk.Size -lt 1GB -or $Device.Disk.Size -gt 8GB){throw 'Unexpected KT3 storage capacity; inspect manually'}
    if(!(Test-Path -LiteralPath (Join-Path $Device.Root 'documents') -PathType Container)){throw 'Missing documents folder'}
    $version=(Get-Content -LiteralPath (Join-Path $Device.Root 'system/version.txt') -Raw).Trim()
    if($version -notmatch '^Kindle 5\.16\.2\.1\.1(?:\s|$)'){throw 'Unsupported or changed firmware'}
}
function Resolve-Kindle($StateDir){
    $id=Get-Content -LiteralPath (Join-Path $StateDir 'identity.json') -Raw | ConvertFrom-Json
    if($id.model -ne 'KT3' -or $id.firmware -ne '5.16.2.1.1'){throw 'Unsupported enrollment'}
    $devices=@(Get-KindleCandidates | Where-Object {(Get-DeviceKey $_) -eq $id.key})
    if($devices.Count -ne 1){throw 'Enrolled Kindle not uniquely mapped; reconnect and Discover'}
    Assert-DeviceShape $devices[0]
    return $devices[0]
}
function Assert-StateLocation($StateDir,$Device){
    $state=[IO.Path]::GetFullPath($StateDir).TrimEnd('\')+'\'
    $root=[IO.Path]::GetFullPath($Device.Root).TrimEnd('\')+'\'
    if($state.StartsWith($root,[StringComparison]::OrdinalIgnoreCase)){throw 'Local backup/state directory cannot be on Kindle'}
    Assert-NoReparsePath $StateDir
}
function Resolve-DevicePath($Root,[string]$Relative){
    if([string]::IsNullOrWhiteSpace($Relative) -or [IO.Path]::IsPathRooted($Relative) -or $Relative -match '(^|[\\/])\.\.([\\/]|$)' -or $Relative -match '[:\x00-\x1f]'){throw 'Unsafe device-relative path'}
    $prefix=[IO.Path]::GetFullPath($Root).TrimEnd('\')+'\'
    $path=[IO.Path]::GetFullPath((Join-Path $Root $Relative))
    if(!$path.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase)){throw 'Path escaped Kindle root'}
    Assert-NoReparsePath $path
    return $path
}
function Save-PrivateJson($Path,$Value){
    New-Item -ItemType Directory -Force -Path (Split-Path $Path -Parent) | Out-Null
    $Value | ConvertTo-Json -Depth 10 | Set-Content -LiteralPath ($Path+'.next') -Encoding UTF8
    Move-Item -LiteralPath ($Path+'.next') -Destination $Path -Force
}
function Assert-Backup($StateDir,$Device){
    if(Test-Path -LiteralPath (Join-Path $StateDir 'backup-in-progress.json')){throw 'Latest backup incomplete; finish a new verified backup before device changes'}
    $record=Get-Content -LiteralPath (Join-Path $StateDir 'backup-complete.json') -Raw | ConvertFrom-Json
    if($record.key -ne (Get-DeviceKey $Device) -or !$record.verified){throw 'Verified backup for this device required'}
    $rows=@(Import-Csv -LiteralPath (Join-Path $record.folder 'manifest.csv'))
    if($rows.Count -eq 0 -or $rows.Count -ne $record.count){throw 'Incomplete backup manifest'}
    foreach($r in $rows){
        $p=Resolve-DevicePath $record.folder $r.path
        if(!(Test-Path -LiteralPath $p -PathType Leaf) -or (Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash -ne $r.sha256){throw 'Local backup integrity check failed'}
    }
}
function Copy-VerifiedFile($Source,$Destination){
    New-Item -ItemType Directory -Force -Path (Split-Path $Destination -Parent) | Out-Null
    Copy-Item -LiteralPath $Source -Destination $Destination
    if((Get-FileHash -LiteralPath $Source -Algorithm SHA256).Hash -ne (Get-FileHash -LiteralPath $Destination -Algorithm SHA256).Hash){throw 'Copied file hash mismatch'}
}
function Assert-Credentials($Path){
    try{$c=Get-Content -LiteralPath $Path -Raw -Encoding UTF8 | ConvertFrom-Json}catch{throw 'Credential file cannot be read or parsed; details suppressed to protect secrets'}
    foreach($key in @('username','token','serial','region','name')){
        if(!($c.PSObject.Properties.Name -contains $key) -or $c.$key -isnot [string] -or [string]::IsNullOrWhiteSpace([string]$c.$key) -or [string]$c.$key -match 'REPLACE_|[\x00-\x1f]'){throw 'Credential fields incomplete or still placeholders'}
    }
    if($c.region -notin @('china','global')){throw 'Credential region must be china or global'}
}

# Check existing ancestors as well as the leaf. This also protects local backup
# and asset-pack paths on NTFS; FAT32 alone is not a reason to skip this guard.
function Assert-NoReparsePath([string]$Path){
    $cursor=[IO.Path]::GetFullPath($Path)
    while($cursor){
        if(Test-Path -LiteralPath $cursor){
            $item=Get-Item -LiteralPath $cursor -Force
            if($item.Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Reparse points are not supported in managed paths'}
        }
        $parent=[IO.Path]::GetDirectoryName($cursor.TrimEnd('\'))
        if(!$parent -or $parent -eq $cursor){break}
        $cursor=$parent
    }
}
function Read-PublicJson([string]$Path,[long]$Limit=2MB){
    Assert-NoReparsePath $Path
    $file=Get-Item -LiteralPath $Path -Force
    if($file.PSIsContainer -or $file.Length -gt $Limit){throw 'Invalid or oversized JSON file'}
    try{return (Get-Content -LiteralPath $Path -Raw -Encoding UTF8 | ConvertFrom-Json)}catch{throw 'JSON could not be parsed; input details suppressed'}
}
function Get-UTF8Hash([string]$Text){
    $sha=[Security.Cryptography.SHA256]::Create()
    try{return ([BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($Text)))).Replace('-','')}finally{$sha.Dispose()}
}
function Assert-PublicBuild([string]$Repo){
    $build=Join-Path $Repo '.local/build'
    $m=Read-PublicJson (Join-Path $build 'build.json')
    if($m.version -cne '0.7.0-rc1'){throw 'Build version must be 0.7.0-rc1; rebuild current public sources'}
    foreach($pair in @(@('kt3-standalone','sha256'),@('dashboard-windows.exe','host_sha256'))){
        $path=Resolve-DevicePath $build $pair[0]
        if(!(Test-Path -LiteralPath $path -PathType Leaf) -or [string]$m.($pair[1]) -notmatch '^[a-fA-F0-9]{64}$' -or (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $m.($pair[1])){throw 'Precompiled binary does not match build.json'}
    }
    $seen=@{}
    foreach($row in @($m.source)){
        $rel=[string]$row.path
        if($seen.ContainsKey($rel)){throw 'Duplicate build source path'}
        $seen[$rel]=$true
        $source=Resolve-DevicePath $Repo $rel
        if(!(Test-Path -LiteralPath $source -PathType Leaf) -or (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash -ne $row.sha256){throw 'Source changed after build; rebuild before installation or export'}
    }
    $inputs=@(Get-ChildItem -LiteralPath (Join-Path $Repo 'native') -File | Where-Object {$_.Extension -in @('.go','.json','.mod','.sum')})+@(Get-ChildItem -LiteralPath (Join-Path $Repo 'native/vendor') -File -Recurse)+@(Get-ChildItem -LiteralPath (Join-Path $Repo 'device') -File)
    foreach($file in $inputs){$rel=$file.FullName.Substring($Repo.Length+1).Replace('\','/');if(!$seen.ContainsKey($rel)){throw 'Build manifest omits a native or device input'}}
    return $m
}
function Assert-SpiritRelativePath([string]$Name){
    if(!$Name -or $Name.Contains('\') -or $Name -match '[:\x00-\x1f]' -or [IO.Path]::IsPathRooted($Name) -or $Name -match '(^|/)\.{1,2}(/|$)' -or $Name.Contains('//')){throw 'Unsafe character asset path'}
}
function Assert-SpiritPNG([string]$Path){
    $item=Get-Item -LiteralPath $Path -Force
    if($item.PSIsContainer -or $item.Length -lt 33 -or $item.Length -gt 16MB){throw 'Invalid character PNG size'}
    $f=[IO.File]::OpenRead($Path)
    try{$header=New-Object byte[] 33;$count=$f.Read($header,0,$header.Length)}finally{$f.Dispose()}
    if($count -ne 33 -or [BitConverter]::ToString($header,0,8) -ne '89-50-4E-47-0D-0A-1A-0A' -or [Text.Encoding]::ASCII.GetString($header,12,4) -cne 'IHDR'){throw 'Character artwork is not a PNG'}
    $w=[long]$header[16]*16777216+[long]$header[17]*65536+[long]$header[18]*256+$header[19]
    $h=[long]$header[20]*16777216+[long]$header[21]*65536+[long]$header[22]*256+$header[23]
    if($w -lt 1 -or $h -lt 1 -or $w -gt 8192 -or $h -gt 8192 -or $w*$h -gt 480000){throw 'Use an already-converted, bounded character asset pack'}
}
function Get-SpiritAssetFiles([string]$Root){
    $Root=[IO.Path]::GetFullPath($Root);Assert-NoReparsePath $Root
    $manifestPath=Resolve-DevicePath $Root 'manifest.json'
    $m=Read-PublicJson $manifestPath
    if($m.version -ne 1 -or @($m.roles).Count -lt 1 -or @($m.roles).Count -gt 6){throw 'Unsupported character asset manifest'}
    $roles=@{};$references=@{}
    foreach($role in @($m.roles)){
        if([string]$role.id -cnotmatch '^[a-z][a-z0-9_-]{0,31}$' -or $roles.ContainsKey([string]$role.id) -or [string]::IsNullOrWhiteSpace([string]$role.name) -or ([string]$role.name).Length -gt 24){throw 'Invalid character identity'}
        $roles[[string]$role.id]=$true
        $media=@(@{path=[string]$role.portrait;kind='png'})
        if($role.PSObject.Properties.Name -contains 'scenes'){
            foreach($family in $role.scenes.PSObject.Properties){
                if(@('universal','a_open','enclosed') -cnotcontains $family.Name){throw 'Unknown character machine family'}
                foreach($state in $family.Value.PSObject.Properties){
                    if(@('idle','printing','paused','runout','failed','completed') -cnotcontains $state.Name -or @($state.Value).Count -lt 1 -or @($state.Value).Count -gt 2){throw 'Invalid character state or frame count'}
                    foreach($frame in @($state.Value)){$media+=@{path=[string]$frame;kind='png'}}
                }
            }
        }
        if($role.PSObject.Properties.Name -contains 'voices'){
            foreach($voice in $role.voices.PSObject.Properties){
                if(@('idle','printing','paused','runout','failed','completed') -cnotcontains $voice.Name){throw 'Unknown voice event'}
                $media+=@{path=[string]$voice.Value;kind='wav'}
            }
        }
        foreach($entry in $media){
            $rel=[string]$entry.path;Assert-SpiritRelativePath $rel
            if([IO.Path]::GetExtension($rel) -ine ('.'+$entry.kind)){throw 'Unexpected character media type'}
            $file=Resolve-DevicePath $Root $rel
            if(!(Test-Path -LiteralPath $file -PathType Leaf)){throw 'Character asset is missing'}
            if($entry.kind -eq 'png'){Assert-SpiritPNG $file}else{
                $info=Get-Item -LiteralPath $file;if($info.Length -lt 44 -or $info.Length -gt 16MB){throw 'Invalid voice size'}
                $f=[IO.File]::OpenRead($file);try{$head=New-Object byte[] 12;$n=$f.Read($head,0,12)}finally{$f.Dispose()}
                if($n -ne 12 -or [Text.Encoding]::ASCII.GetString($head,0,4) -cne 'RIFF' -or [Text.Encoding]::ASCII.GetString($head,8,4) -cne 'WAVE'){throw 'Voice is not a WAV file'}
            }
            if(!$references.ContainsKey($rel)){$references[$rel]=[pscustomobject]@{Path=$rel;Source=$file;SHA256=(Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash;Bytes=(Get-Item -LiteralPath $file).Length}}
        }
    }
    # Images precede the manifest. Unreferenced files are never installed.
    @($references.Values | Sort-Object Path)
    [pscustomobject]@{Path='manifest.json';Source=$manifestPath;SHA256=(Get-FileHash -LiteralPath $manifestPath -Algorithm SHA256).Hash;Bytes=(Get-Item -LiteralPath $manifestPath).Length}
}
function Assert-ManagedPrintPetPath([string]$Path){
    if($Path -in @('documents/KT3_Standalone.sh','documents/KT3_PrintPet.sh','documents/KT3_Bluetooth.sh','documents/KT3_Environment_Check.sh','kt3-standalone/guard.sh','kt3-standalone/kt3-standalone','kt3-standalone/font.ttf','kt3-standalone/config.json','kt3-standalone/app-id.txt','kt3-standalone/mode.txt')){return}
    if($Path -cmatch '^kt3-standalone/spirits/(manifest\.json|(?:images|voices)/.+\.(?:png|wav))$'){Assert-SpiritRelativePath $Path;return}
    throw 'Install record contains a path outside public PrintPet files'
}
function Get-ProtectedKindleFiles($Device,[string[]]$Managed){
    $protected=@{};$prefix=$Device.Root.TrimEnd('\')+'\'
    foreach($f in @(Get-ChildItem -LiteralPath (Join-Path $Device.Root 'documents') -Force -Recurse -File)){
        Assert-NoReparsePath $f.FullName
        $rel=$f.FullName.Substring($prefix.Length).Replace('\','/')
        if($Managed -notcontains $rel){$protected[$rel]=(Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash}
    }
    foreach($rel in @('system/version.txt','kt3-standalone/config.json','kt3-standalone/preferences.json')){
        $path=Resolve-DevicePath $Device.Root $rel
        if(Test-Path -LiteralPath $path -PathType Leaf){$protected[$rel]=(Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash}
    }
    return $protected
}
function Assert-ProtectedKindleFiles($Device,$Protected){
    foreach($rel in $Protected.Keys){$path=Resolve-DevicePath $Device.Root $rel;if(!(Test-Path -LiteralPath $path -PathType Leaf) -or (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $Protected[$rel]){throw 'Protected user book, note, or configuration changed'}}
}
function Get-ApprovedDemoFiles([string]$Repo){
    $indexPath=Resolve-DevicePath $Repo 'examples/demo-pack/source-index.json'
    $pngPath=Resolve-DevicePath $Repo 'examples/demo-pack/assets/fish.png'
    if((Get-FileHash -LiteralPath $pngPath -Algorithm SHA256).Hash -ne '05636316B39479105ECD03257C60B971A6E9AF1CF07D5B36F9E5E1E7C7E060F3'){throw 'Selected fish sample differs from reviewed source'}
    $receipt=Read-PublicJson (Resolve-DevicePath $Repo '.local/build/demo-pack-build.json')
    $sig='examples/demo-pack/source-index.json:'+(Get-FileHash -LiteralPath $indexPath -Algorithm SHA256).Hash+'|examples/demo-pack/assets/fish.png:'+(Get-FileHash -LiteralPath $pngPath -Algorithm SHA256).Hash
    if($receipt.version -ne 1 -or $receipt.source_signature -cne $sig){throw 'Demo derivation no longer matches its source; rebuild'}
    $root=Join-Path $Repo '.local/demo-pack';$files=@(Get-SpiritAssetFiles $root)
    $m=Read-PublicJson (Join-Path $root 'manifest.json')
    if(@($m.roles).Count -ne 1 -or $m.roles[0].id -cne 'fish' -or @($m.roles[0].voices.PSObject.Properties).Count -ne 0){throw 'Only the selected silent fish sample can be exported'}
    if(@($receipt.files).Count -ne $files.Count){throw 'Demo file inventory differs from derivation receipt'}
    foreach($f in $files){$rows=@($receipt.files | Where-Object {$_.path -ceq $f.Path});if($rows.Count -ne 1 -or $rows[0].sha256 -ne $f.SHA256){throw 'Demo output hash does not match derivation receipt'}}
    return $files
}
