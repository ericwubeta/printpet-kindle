# SPDX-License-Identifier: AGPL-3.0-only
param([string]$Go = 'go')
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$build = Join-Path $repo '.local/build'
New-Item -ItemType Directory -Force -Path $build | Out-Null
$names = @('GOOS','GOARCH','GOARM','CGO_ENABLED','GOTOOLCHAIN','GOCACHE','GOTMPDIR','GOPROXY','GOSUMDB')
$saved = @{}
foreach($n in $names){ $saved[$n] = [Environment]::GetEnvironmentVariable($n,'Process') }
try {
    $env:GOTOOLCHAIN='local'; $env:CGO_ENABLED='0'; $env:GOPROXY='off'; $env:GOSUMDB='off'
    $env:GOCACHE=Join-Path $repo '.local/go-cache'; $env:GOTMPDIR=Join-Path $repo '.local/go-tmp'
    New-Item -ItemType Directory -Force -Path $env:GOTMPDIR | Out-Null
    Push-Location (Join-Path $repo 'native')
    try {
        $env:GOOS='windows'; $env:GOARCH='amd64'; Remove-Item Env:GOARM -ErrorAction SilentlyContinue
        $version = & $Go version
        if($LASTEXITCODE -ne 0){throw 'Official Go toolchain required'}
        & $Go test -mod=vendor -v .
        if($LASTEXITCODE -ne 0){throw 'Go tests failed'}
        & $Go vet -mod=vendor .
        if($LASTEXITCODE -ne 0){throw 'Go vet failed'}
        & $Go build -mod=vendor -buildvcs=false -trimpath -ldflags '-s -w' -o (Join-Path $build 'dashboard-windows.exe') .
        if($LASTEXITCODE -ne 0){throw 'Host build failed'}
        # The selected example is the existing fish spirit; no private voice pack.
        # Reuse only an exactly matching generated pack; never overwrite a user's pack.
        $demoOutput=Join-Path $repo '.local/demo-pack'
        $demoReceipt=Join-Path $build 'demo-pack-build.json'
        $demoSources=@('examples/demo-pack/source-index.json','examples/demo-pack/assets/fish.png')
        $demoSignature=(@($demoSources | ForEach-Object {
            if(!(Test-Path -LiteralPath (Join-Path $repo $_) -PathType Leaf)){throw 'Selected spirit example source is missing'}
            $_+':'+(Get-FileHash -LiteralPath (Join-Path $repo $_) -Algorithm SHA256).Hash
        }) -join '|')
        if(Test-Path -LiteralPath $demoOutput){
            if(!(Test-Path -LiteralPath $demoReceipt -PathType Leaf)){throw 'Existing demo pack is unmanaged; preserve it and use a fresh checkout/output'}
            $previousDemo=Get-Content -LiteralPath $demoReceipt -Raw | ConvertFrom-Json
            if($previousDemo.source_signature -ne $demoSignature){throw 'Demo source changed; preserve the previous pack and use a fresh checkout/output'}
            $present=@(Get-ChildItem -LiteralPath $demoOutput -File -Recurse)
            if($present.Count -ne @($previousDemo.files).Count){throw 'Generated demo pack file set changed'}
            foreach($item in $previousDemo.files){
                $relative=[string]$item.path
                if($relative.Contains('..') -or $relative.Contains('\') -or [IO.Path]::IsPathRooted($relative)){throw 'Unsafe generated demo receipt path'}
                if((Get-FileHash -LiteralPath (Join-Path $demoOutput $relative) -Algorithm SHA256).Hash -ne $item.sha256){throw 'Generated demo pack changed; refusing replacement'}
            }
        } else {
            & (Join-Path $build 'dashboard-windows.exe') asset-build --source (Join-Path $repo $demoSources[0]) --out $demoOutput
            if($LASTEXITCODE -ne 0){throw 'Selected spirit example pack build failed'}
            $demoFiles=@(Get-ChildItem -LiteralPath $demoOutput -File -Recurse | ForEach-Object {
                [ordered]@{path=$_.FullName.Substring($demoOutput.Length+1).Replace('\','/');sha256=(Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash}
            })
            [ordered]@{version=1;source_signature=$demoSignature;files=$demoFiles} | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $demoReceipt -Encoding UTF8
        }
        $env:GOOS='linux'; $env:GOARCH='arm'; $env:GOARM='7,softfloat'
        & $Go build -mod=vendor -buildvcs=false -trimpath -ldflags '-s -w' -o (Join-Path $build 'kt3-standalone') .
        if($LASTEXITCODE -ne 0){throw 'ARM build failed'}
        $manifest=[ordered]@{version='0.7.0-rc1';go=$version;target='linux/arm GOARM=7,softfloat CGO_ENABLED=0';sha256=(Get-FileHash -LiteralPath (Join-Path $build 'kt3-standalone') -Algorithm SHA256).Hash;host_sha256=(Get-FileHash -LiteralPath (Join-Path $build 'dashboard-windows.exe') -Algorithm SHA256).Hash;source=@()}
        $sourceFiles=@(Get-ChildItem -LiteralPath (Join-Path $repo 'native') -File | Where-Object {$_.Extension -in @('.go','.json','.mod','.sum')}) + @(Get-ChildItem -LiteralPath (Join-Path $repo 'native/vendor') -File -Recurse) + @(Get-ChildItem -LiteralPath (Join-Path $repo 'device') -File)
        foreach($f in $sourceFiles){$manifest.source+=@{path=$f.FullName.Substring($repo.Length+1).Replace('\','/');sha256=(Get-FileHash -LiteralPath $f.FullName -Algorithm SHA256).Hash}}
        $manifest | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $build 'build.json') -Encoding UTF8
        Write-Output "Built source review $($manifest.version); SHA256=$($manifest.sha256)"
    } finally { Pop-Location }
} finally { foreach($n in $names){[Environment]::SetEnvironmentVariable($n,$saved[$n],'Process')} }
