# SPDX-License-Identifier: AGPL-3.0-only
# Local export only. No USB enumeration, network publication or git operations.
param([string]$OutputDir='',[string]$ZipPath='',[switch]$Execute)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'Kindle.Common.ps1')
$repo=Split-Path $PSScriptRoot -Parent
if(!$OutputDir){$OutputDir=Join-Path $repo '.local/export/printpet-kindle-0.7.0-rc1'}
if(!$ZipPath){$ZipPath=Join-Path $repo '.local/export/printpet-kindle-0.7.0-rc1.zip'}
$OutputDir=[IO.Path]::GetFullPath($OutputDir);$ZipPath=[IO.Path]::GetFullPath($ZipPath)
Assert-NoReparsePath $OutputDir;Assert-NoReparsePath $ZipPath
if((Test-Path -LiteralPath $OutputDir) -or (Test-Path -LiteralPath $ZipPath)){throw 'Export target exists; choose new paths, never overwrite a prior package'}
if($ZipPath.StartsWith($OutputDir.TrimEnd('\')+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'ZIP cannot be created inside its input directory'}
$build=Assert-PublicBuild $repo
$demo=@(Get-ApprovedDemoFiles $repo)
$sourceManifest=Join-Path $repo 'SOURCE_MANIFEST.sha256'
if(!(Test-Path -LiteralPath $sourceManifest -PathType Leaf)){throw 'Finish source review and generate SOURCE_MANIFEST.sha256 before packaging'}
$sourceRows=@{};$copy=New-Object 'System.Collections.Generic.List[object]'
$allowedRoots=@('native','device','scripts','docs','examples','tests','third_party')
$allowedExtensions=@('.md','.go','.mod','.sum','.s','.tmpl','.json','.ps1','.py','.sh','.txt','.sha256','.png')
$vendorSpecial=@('LICENSE','PATENTS','AUTHORS','CONTRIBUTORS')
$topFiles=@('README.md','README.en.md','AGENTS.md','CHANGELOG.md','CHANGELOG.en.md','printpet-kindle-connect.ps1','LICENSE','THIRD_PARTY_NOTICES.md','.gitignore','.gitattributes','VALIDATION.md')
foreach($line in @(Get-Content -LiteralPath $sourceManifest -Encoding UTF8)){
    if($line -notmatch '^([a-fA-F0-9]{64})  (.+)$'){throw 'Invalid source-review manifest line'}
    $hash=$Matches[1];$relative=$Matches[2]
    Assert-SpiritRelativePath $relative
    $first=$relative.Split('/')[0]
    $isVendorNotice=$relative.StartsWith('native/vendor/') -and ([IO.Path]::GetFileName($relative) -in $vendorSpecial)
    if(($relative -notin $topFiles -and $first -notin $allowedRoots) -or ([IO.Path]::GetExtension($relative) -notin $allowedExtensions -and $relative -notin $topFiles -and !$isVendorNotice)){throw 'Source manifest includes a file outside the public allowlist'}
    if($relative -match '(^|/)(?:\.git|\.local|node_modules|__pycache__|logs|backups|delivery|audio-player)(/|$)' -or [IO.Path]::GetFileName($relative) -in @('identity.json','preferences.json','config.json','bambu-import.json','last-run.json','screen-status.json','weather-cache.json','.bambu_token','.env') -or $relative.EndsWith('.private.json')){throw 'Runtime or private material is not allowed in a public export'}
    if($sourceRows.ContainsKey($relative)){throw 'Duplicate source-review manifest entry'}
    $source=Resolve-DevicePath $repo $relative
    if(!(Test-Path -LiteralPath $source -PathType Leaf) -or (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash -ne $hash){throw 'Public source changed after review; regenerate the reviewed source manifest'}
    if([IO.Path]::GetExtension($relative) -eq '.png'){
        if($relative -cne 'examples/demo-pack/assets/fish.png' -or $hash -ine '05636316b39479105ecd03257c60b971a6e9af1cf07d5b36f9e5e1e7c7e060f3'){throw 'Only the explicitly selected fish sample may be included as source artwork'}
    }else{
        $text=Get-Content -LiteralPath $source -Raw -Encoding UTF8
        if($text -match '[A-Za-z]:[\\/](?:Users|Codex workspace|TRAE workspace)[\\/]' -or $text -match '-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----' -or $text -match '\b(?:gh[pousr]_[A-Za-z0-9]{24,}|github_pat_[A-Za-z0-9_]{30,}|sk-[A-Za-z0-9_-]{24,})\b' -or $text -match '\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b'){throw 'A public source privacy pattern was found; values suppressed'}
    }
    $sourceRows[$relative]=$hash
    $copy.Add([pscustomobject]@{Path=$relative;Source=$source;SHA256=$hash})
}
# A manifest is not an allowlist for omitting an unreviewed source file. Reject
# extra files in the tracked public trees instead of silently exporting a subset.
$actual=@(Get-ChildItem -LiteralPath $repo -Recurse -Force -File | Where-Object {
    $rel=$_.FullName.Substring($repo.Length+1).Replace('\','/')
    $parts=$rel.Split('/')
    $parts -notcontains '.local' -and $parts -notcontains '.git' -and $parts -notcontains '__pycache__' -and $parts -notcontains 'dist' -and $rel -cne 'SOURCE_MANIFEST.sha256'
})
if($actual.Count -ne $sourceRows.Count){throw 'Public source file inventory changed after review'}
foreach($file in $actual){$rel=$file.FullName.Substring($repo.Length+1).Replace('\','/');if(!$sourceRows.ContainsKey($rel)){throw 'Unreviewed public source file is present'}}
foreach($required in @('LICENSE','THIRD_PARTY_NOTICES.md','native/go.mod','scripts/Build.ps1','scripts/Manage-Kindle.ps1','scripts/Kindle.Common.ps1','device/KT3_Standalone.sh','device/KT3_PrintPet.sh','device/KT3_Bluetooth.sh','device/Check-Environment.sh','device/guard.sh','examples/config.example.json','examples/demo-pack/source-index.json','examples/demo-pack/assets/fish.png','third_party/licenses/Go-BSD.txt')){
    if(!$sourceRows.ContainsKey($required)){throw 'Required license, source, installer or example is missing from review manifest'}
}
$copy.Add([pscustomobject]@{Path='SOURCE_MANIFEST.sha256';Source=$sourceManifest;SHA256=(Get-FileHash -LiteralPath $sourceManifest -Algorithm SHA256).Hash})
foreach($relative in @('.local/build/build.json','.local/build/kt3-standalone','.local/build/dashboard-windows.exe','.local/build/demo-pack-build.json')){
    $source=Resolve-DevicePath $repo $relative
    $copy.Add([pscustomobject]@{Path=$relative;Source=$source;SHA256=(Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash})
}
foreach($asset in $demo){$copy.Add([pscustomobject]@{Path=('.local/demo-pack/'+$asset.Path);Source=$asset.Source;SHA256=$asset.SHA256})}
if(!$Execute){[pscustomobject]@{Action='Package';DryRun=$true;Version=$build.version;Files=$copy.Count;DefaultInstallMode='Core';SampleRole='fish';BundledVoiceFiles=0;BundledKinAMP=$false};return}
New-Item -ItemType Directory -Path $OutputDir | Out-Null
$rows=@()
foreach($item in $copy){
    $destination=Resolve-DevicePath $OutputDir $item.Path
    Copy-VerifiedFile $item.Source $destination
    if((Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash -ne $item.SHA256){throw 'Source changed during export; incomplete output retained for inspection'}
    $rows+=@{path=$item.Path;bytes=(Get-Item -LiteralPath $destination).Length;sha256=$item.SHA256}
}
$sourceNotice=@'
PrintPet Kindle 0.7.0-rc1 public testing candidate
Corresponding program source and build/install scripts are included in native/, device/, scripts/ and third_party/.
Program license: AGPL-3.0-only; retain all third-party license notices.
The single fish artwork sample is separate from the program license; read examples/demo-pack/README.md and THIRD_PARTY_NOTICES.md.
Default installation mode is Core. The optional silent sample pack is .local/demo-pack/.
Spirit mode supports 800x600 landscape layout and portrait / left-charging / right-charging orientation switching in Settings (copy any local/open-source Chinese .ttf font via -FontPath to enable landscape text rendering; falls back safely to portrait if absent).
No Kindle firmware, jailbreak payload, system font, KinAMP binary or cloned voice audio is included.
Target download and installation page: https://printpet.684159.xyz/kindle.html#install
Local Spirit build verified landscape display, orientation switching, touch navigation, and exit on KT3 (5.16.2.1.1). Fresh-install hardware acceptance of this public candidate is still pending.
Website deployment and online verification are separate from the software checks in this package; see the actual website publication record for their status.
'@
[IO.File]::WriteAllText((Join-Path $OutputDir 'SOURCE.txt'),$sourceNotice,[Text.UTF8Encoding]::new($false))
$rows+=@{path='SOURCE.txt';bytes=(Get-Item -LiteralPath (Join-Path $OutputDir 'SOURCE.txt')).Length;sha256=(Get-FileHash -LiteralPath (Join-Path $OutputDir 'SOURCE.txt') -Algorithm SHA256).Hash}
$publicManifest=[ordered]@{app='KT3_PrintPet';version='0.7.0-rc1';default_mode='core';optional_asset_pack='.local/demo-pack';corresponding_source='native/; device/; scripts/; third_party/';files=$rows}
[IO.File]::WriteAllText((Join-Path $OutputDir 'package-manifest.json'),($publicManifest | ConvertTo-Json -Depth 8),[Text.UTF8Encoding]::new($false))
New-Item -ItemType Directory -Force -Path (Split-Path $ZipPath -Parent) | Out-Null
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::CreateFromDirectory($OutputDir,$ZipPath,[IO.Compression.CompressionLevel]::Optimal,$false)
[pscustomobject]@{Action='Package';Version='0.7.0-rc1';Files=$rows.Count;ZIP=$ZipPath;SHA256=(Get-FileHash -LiteralPath $ZipPath -Algorithm SHA256).Hash;Published=$false}
