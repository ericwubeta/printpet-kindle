#Requires -Version 7.1
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 EricWU and contributors
[CmdletBinding()]
param(
    [ValidateSet('zh','en')][string]$Language = 'zh',
    [string]$StateDir
)

$ErrorActionPreference = 'Stop'
function Message([string]$Chinese, [string]$English) {
    if ($Language -eq 'en') { return $English }
    return $Chinese
}

function Invoke-PrinterCloud([string]$Cloud, [string]$Endpoint, [System.Collections.IDictionary]$Body, [string]$Token) {
    $request = @{
        Uri = $Cloud + $Endpoint; UserAgent = 'PrintPet-Kindle/0.6.0-rc1'
        TimeoutSec = 25; MaximumRedirection = 0; SkipHttpErrorCheck = $true
    }
    if ($null -ne $Body) {
        $request.Method = 'Post'
        $request.ContentType = 'application/json'
        $request.Body = $Body | ConvertTo-Json -Compress
    }
    if ($Token) { $request.Headers = @{ Authorization = "Bearer $Token" } }
    try { $response = Invoke-WebRequest @request } catch {
        throw (Message '连接拓竹云失败，请检查网络。' 'Could not connect to Bambu Cloud. Check your network.')
    }
    switch ([int]$response.StatusCode) {
        { $_ -in 401, 403 } {
            throw (Message '拓竹云拒绝了请求，请核对账号区域和验证码。' 'Bambu Cloud rejected the request. Check the account region and code.')
        }
        429 { throw (Message '拓竹云提示操作频繁，请稍后重试。' 'Bambu Cloud is rate limiting requests. Try again later.') }
        { $_ -lt 200 -or $_ -ge 300 } { throw (Message "拓竹云请求失败（HTTP $_）。" "Bambu Cloud returned HTTP $_.") }
    }
    if ([string]::IsNullOrWhiteSpace($response.Content)) { return @{} }
    try { $result = $response.Content | ConvertFrom-Json -AsHashtable } catch {
        throw (Message '拓竹云响应无法读取。' 'Could not read the Bambu Cloud response.')
    }
    if ($result -isnot [System.Collections.IDictionary] -or $result['success'] -eq $false) {
        throw (Message '拓竹云未接受此次操作，请核对账号和验证码。' 'Bambu Cloud declined the request. Check the account and code.')
    }
    return $result
}

function Find-PrinterCloudUid($Value) {
    if ($Value -is [System.Collections.IDictionary]) {
        $uid = [string]$Value['uid']
        if ($uid -match '^[0-9]{1,32}$') { return $uid }
        $children = $Value.Values
    } elseif ($Value -is [array]) {
        $children = $Value
    } else { return }
    foreach ($child in $children) {
        $uid = Find-PrinterCloudUid $child
        if ($uid) { return $uid }
    }
}

function Get-BoundPrinters([System.Collections.IDictionary]$Response) {
    $devices = $Response['devices']
    if ($null -eq $devices -and $Response['data'] -is [System.Collections.IDictionary]) {
        $devices = $Response['data']['devices']
    }
    if ($devices -isnot [array]) {
        throw (Message '拓竹云没有返回设备列表。' 'Bambu Cloud did not return a printer list.')
    }
    $seen = [System.Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
    foreach ($entry in $devices) {
        if ($entry -isnot [System.Collections.IDictionary]) { continue }
        $id = [string]$entry['dev_id']
        if ($id -cnotmatch '^[A-Za-z0-9_-]{4,64}$' -or !$seen.Add($id)) { continue }
        $name = ([string]$entry['name'] -replace '[\p{Cc}\p{Cf}]').Trim()
        if (!$name) { $name = Message '未命名打印机' 'Unnamed printer' }
        $model = [string]($entry['dev_product_name'] ?? $entry['dev_model_name'])
        [pscustomobject]@{ Id = $id; Name = $name; Model = ($model -replace '[\p{Cc}\p{Cf}]'); Tail = $id.Substring($id.Length - 4) }
    }
}

function New-KindlePrinterCredential([string]$Uid, [string]$Token, $Device, [string]$Region) {
    return [ordered]@{ username = 'u_' + $Uid; token = $Token; serial = $Device.Id; region = $Region; name = $Device.Name }
}

if ($MyInvocation.InvocationName -eq '.') { return }

$manage = Join-Path $PSScriptRoot 'scripts/Manage-Kindle.ps1'
$common = Join-Path $PSScriptRoot 'scripts/Kindle.Common.ps1'
if (!(Test-Path -LiteralPath $manage -PathType Leaf) -or !(Test-Path -LiteralPath $common -PathType Leaf)) {
    throw (Message '请将此脚本放在已解压的 PrintPet Kindle 安装包目录。' 'Put this script in the extracted PrintPet Kindle installation folder.')
}
if (!$StateDir) { $StateDir = Join-Path $PSScriptRoot '.local/session' }
$StateDir = [IO.Path]::GetFullPath($StateDir)
. $common
$kindle = Resolve-Kindle $StateDir
Assert-StateLocation $StateDir $kindle
Assert-NoReparsePath $StateDir
$marker = Resolve-DevicePath $kindle.Root 'kt3-standalone/app-id.txt'
if (!(Test-Path -LiteralPath $marker -PathType Leaf) -or
    (Get-Content -LiteralPath $marker -Raw).Trim() -notin @('KT3_PrintPet 0.5.0-rc1','KT3_PrintPet 0.6.0-rc1')) {
    throw (Message '请先按官网指南安装 PrintPet Kindle。' 'Install PrintPet Kindle using the website guide first.')
}
$configuration = Read-PublicJson (Resolve-DevicePath $kindle.Root 'kt3-standalone/config.json')
$printerEnabled = $configuration.PSObject.Properties['printer_enabled']
if (!$printerEnabled -or $printerEnabled.Value -isnot [bool] -or !$printerEnabled.Value) {
    throw (Message '请先按官网说明在 Kindle 配置中开启 printer_enabled。' 'Enable printer_enabled in the Kindle configuration as shown in the guide.')
}
$pending = Resolve-DevicePath $kindle.Root 'kt3-standalone/bambu-import.json'
if (Test-Path -LiteralPath $pending) {
    throw (Message 'Kindle 上已有待导入配置，请先在书库打开 PrintPet 完成上次导入。' 'The Kindle already has a pending import. Open PrintPet from the library to finish it first.')
}
Assert-Backup $StateDir $kindle

Write-Host (Message 'PrintPet Kindle · 连接拓竹云' 'PrintPet Kindle · Connect to Bambu Cloud') -ForegroundColor Cyan
$regionChoice = (Read-Host (Message '账号区域 1 中国区  2 全球区（回车选中国区）' 'Account region 1 Mainland China  2 Global (Enter for Global)')).Trim()
if ($regionChoice -eq '') { $regionChoice = if ($Language -eq 'en') { '2' } else { '1' } }
switch ($regionChoice) {
    '1' { $region = 'china'; $cloud = 'https://api.bambulab.cn'; $field = 'phone'; $send = '/v1/user-service/user/sendsmscode' }
    '2' { $region = 'global'; $cloud = 'https://api.bambulab.com'; $field = 'email'; $send = '/v1/user-service/user/sendemail/code' }
    default { throw (Message '请选择有效的账号区域。' 'Choose a valid account region.') }
}
$prompt = if ($field -eq 'phone') {
    Message '拓竹账号手机号（回车后发送验证码）' 'Bambu account phone number (Enter to request a code)'
} else {
    Message '拓竹账号邮箱（回车后发送验证码）' 'Bambu account email (Enter to request a code)'
}
$account = (Read-Host $prompt).Trim()
if (!$account) { return }
if (($field -eq 'phone' -and $account -notmatch '^[0-9]{11}$') -or
    ($field -eq 'email' -and $account -notmatch '^[^@\s]+@[^@\s]+\.[^@\s]+$')) {
    throw (Message '账号格式有误。' 'Check the account format.')
}
Invoke-PrinterCloud $cloud $send @{ $field = $account; type = 'codeLogin' } | Out-Null
$code = (Read-Host (Message '输入收到的 6 位验证码' 'Enter the six-digit verification code') -MaskInput).Trim()
if ($code -notmatch '^[0-9]{6}$') { throw (Message '请输入 6 位数字验证码。' 'Enter a six-digit code.') }
try { $login = Invoke-PrinterCloud $cloud '/v1/user-service/user/login' @{ account = $account; code = $code } }
finally { $code = $null; $account = $null }
$token = $login['accessToken']
if (!$token -and $login['data'] -is [System.Collections.IDictionary]) { $token = $login['data']['accessToken'] }
$login = $null
if ($token -isnot [string] -or $token.Length -lt 20 -or $token.Length -gt 16384 -or $token -match '[\p{Cc}\s]') {
    throw (Message '登录未完成，请检查验证码。' 'Sign-in did not complete. Check your verification code.')
}
$devices = @(Get-BoundPrinters (Invoke-PrinterCloud $cloud '/v1/iot-service/api/user/bind' -Token $token))
if (!$devices.Count) {
    throw (Message '这个账号下没有可用打印机。请先在 Bambu Handy 绑定。' 'This account has no available printers. Bind a printer in Bambu Handy first.')
}
$uid = Find-PrinterCloudUid (Invoke-PrinterCloud $cloud '/v1/design-user-service/my/preference' -Token $token)
if (!$uid) { throw (Message '未能读取拓竹云账号标识。' 'Could not read the Bambu Cloud account identifier.') }

Write-Host (Message '选一台要监控的打印机。同名设备按识别码尾号区分。' 'Choose one printer. Match the ID ending if the names are the same.')
for ($index = 0; $index -lt $devices.Count; $index++) {
    $device = $devices[$index]
    Write-Host ('{0}. {1}  {2}  …{3}' -f ($index + 1), $device.Name, $device.Model, $device.Tail)
}
$choice = 0
$selection = Read-Host (Message '输入序号确认写入 Kindle，留空取消' 'Enter a number to stage it for Kindle, or leave blank to cancel')
if (!$selection) { return }
if (![int]::TryParse($selection, [ref]$choice) -or $choice -lt 1 -or $choice -gt $devices.Count) {
    throw (Message '没有选中有效的打印机。' 'Choose a valid printer number.')
}
$device = $devices[$choice - 1]

$privateFile = Join-Path $StateDir ('.printer-connect-' + [guid]::NewGuid().ToString('N') + '.json')
try {
    New-KindlePrinterCredential $uid $token $device $region |
        ConvertTo-Json -Compress | Set-Content -LiteralPath $privateFile -Encoding utf8NoBOM
    $token = $null
    & $manage -Action ImportPrinter -StateDir $StateDir -CredentialPath $privateFile -Execute | Out-Null
} finally {
    if (Test-Path -LiteralPath $privateFile -PathType Leaf) { Remove-Item -LiteralPath $privateFile }
}
Write-Host (Message '配置已暂存。安全弹出后，打开对应的书库入口完成导入。' 'Printer staged. Safely eject, then open the matching Kindle library entry to import it.') -ForegroundColor Green
