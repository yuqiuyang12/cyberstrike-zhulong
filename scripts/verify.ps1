#requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$Target
)

$ErrorActionPreference = "Stop"
if (-not (Test-Path -LiteralPath (Join-Path $Target "go.mod") -PathType Leaf)) {
    throw "目标不是平台根目录（缺 go.mod）：$Target"
}
$script:targetRoot = (Resolve-Path -LiteralPath $Target).Path
$script:failed = $false

function Test-ZhulongFile {
    param([string]$Relative)
    if (Test-Path -LiteralPath (Join-Path $script:targetRoot $Relative) -PathType Leaf) {
        Write-Host "OK   $Relative"
    } else {
        Write-Host "MISS $Relative"
        $script:failed = $true
    }
}

function Test-ZhulongContent {
    param([string]$Relative, [string]$Needle)
    $path = Join-Path $script:targetRoot $Relative
    if ((Test-Path -LiteralPath $path -PathType Leaf) -and
        (Select-String -LiteralPath $path -SimpleMatch -Pattern $Needle -Quiet)) {
        Write-Host "OK   $Relative ⊃ $Needle"
    } else {
        Write-Host "MISS $Relative ⊃ $Needle"
        $script:failed = $true
    }
}

Test-ZhulongFile "internal/zhulong/chain.go"
Test-ZhulongFile "internal/zhulong/chain_rung.go"
Test-ZhulongFile "internal/zhulong/receipt.go"
Test-ZhulongFile "internal/zhulong/autocontinue.go"
Test-ZhulongFile "internal/zhaoheng/store.go"
Test-ZhulongFile "internal/loop2/zhulong_orchestrator.go"
Test-ZhulongFile "internal/app/chain_tools.go"
Test-ZhulongFile "internal/config/config.go"
Test-ZhulongContent "internal/config/config.go" "ZhulongConfig"
Test-ZhulongContent "internal/app/app.go" "registerChainTools"
Test-ZhulongContent "internal/app/app.go" "ZhulongGateCheck"
Test-ZhulongContent "internal/app/chain_tools.go" "ComputeMaxReachable"
Test-ZhulongContent "internal/app/deliver_gate_tools.go" "open-chains"
Test-ZhulongContent "internal/coverage/coverage.go" "ClosedPct"
Test-ZhulongContent "internal/database/database.go" "unattended_mode"
Test-ZhulongContent "internal/mcp/builtin/constants.go" "zl_chain_open"

$rolesRoot = Join-Path $script:targetRoot "roles"
$roleCount = 0
if (Test-Path -LiteralPath $rolesRoot -PathType Container) {
    $roleCount = @(Get-ChildItem -LiteralPath $rolesRoot -Filter "*.yaml" -File |
        Where-Object { Select-String -LiteralPath $_.FullName -SimpleMatch -Pattern "zl_chain_open" -Quiet }).Count
}
if ($roleCount -ge 1) {
    Write-Host "OK   角色白名单含链工具：$roleCount 个"
} else {
    Write-Warning "角色白名单无 zl_chain_*"
}

Write-Host ""
if ($script:failed) {
    Write-Host "VERIFY: FAILED"
    exit 1
}
Write-Host "VERIFY: PASS"
