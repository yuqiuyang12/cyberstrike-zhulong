#requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$Target,
    [switch]$DryRun
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$sourceRoot = (Resolve-Path -LiteralPath (Join-Path $repoRoot "src")).Path.TrimEnd('\', '/')
if (-not (Test-Path -LiteralPath (Join-Path $Target "go.mod") -PathType Leaf)) {
    throw "目标不是平台根目录（缺 go.mod）：$Target"
}
$targetRoot = (Resolve-Path -LiteralPath $Target).Path

$moduleLine = Select-String -LiteralPath (Join-Path $targetRoot "go.mod") -Pattern '^module\s+' | Select-Object -First 1
if ($null -ne $moduleLine -and $moduleLine.Line -notmatch '^module\s+cyberstrike-ai\s*$') {
    Write-Warning "目标 go.mod 的 module 不是 cyberstrike-ai；需同步调整源码 import 或模块名。"
}

$files = @(Get-ChildItem -LiteralPath $sourceRoot -Recurse -File)
$newCount = 0
$overwriteCount = 0
foreach ($file in $files) {
    $relative = $file.FullName.Substring($sourceRoot.Length + 1)
    if (Test-Path -LiteralPath (Join-Path $targetRoot $relative)) {
        $overwriteCount++
    } else {
        $newCount++
    }
}
Write-Host "== 目标：$targetRoot"
Write-Host "== 将覆盖 $overwriteCount 个既有文件，新增 $newCount 个文件"
if ($DryRun) {
    Write-Host "(dry-run，不写入)"
    exit 0
}

$backupRoot = Join-Path $targetRoot (".zhulong-backup-" + (Get-Date -Format "yyyyMMdd-HHmmss"))
New-Item -ItemType Directory -Path $backupRoot -Force | Out-Null
foreach ($file in $files) {
    $relative = $file.FullName.Substring($sourceRoot.Length + 1)
    $destination = Join-Path $targetRoot $relative
    if (Test-Path -LiteralPath $destination -PathType Leaf) {
        $backup = Join-Path $backupRoot $relative
        New-Item -ItemType Directory -Path (Split-Path -Parent $backup) -Force | Out-Null
        Copy-Item -LiteralPath $destination -Destination $backup -Force
    }
    New-Item -ItemType Directory -Path (Split-Path -Parent $destination) -Force | Out-Null
    Copy-Item -LiteralPath $file.FullName -Destination $destination -Force
}
Write-Host "== 已覆盖；原文件备份在 $backupRoot"
Write-Host ""
Write-Host "下一步："
Write-Host "  1) 确认平台已按 hooks/ANCHORS.md 完成接线"
Write-Host "  2) cd '$targetRoot'; go build ./cmd/server"
Write-Host "  3) pwsh -File '$PSScriptRoot/verify.ps1' '$targetRoot'"
