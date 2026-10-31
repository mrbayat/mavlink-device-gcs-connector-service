#Requires -RunAsAdministrator
param(
    [switch]$Purge
)

$ErrorActionPreference = 'Stop'

$ServiceName = 'mavlink-device-gcs-connector'
$BinDir = 'C:\Program Files\mavlink-device-gcs-connector'
$DataDir = 'C:\ProgramData\mavlink-device-gcs-connector'

$existing = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($null -ne $existing) {
    if ($existing.Status -ne 'Stopped') {
        Stop-Service -Name $ServiceName -Force
        Write-Host "stopped service $ServiceName"
    }
    & sc.exe delete $ServiceName | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "sc.exe delete failed with exit $LASTEXITCODE"
    }
    Write-Host "deleted service $ServiceName"
} else {
    Write-Host "service $ServiceName not found"
}

if (Test-Path -LiteralPath $BinDir) {
    Remove-Item -Recurse -Force -LiteralPath $BinDir
    Write-Host "removed $BinDir"
}

if ($Purge) {
    if (Test-Path -LiteralPath $DataDir) {
        Remove-Item -Recurse -Force -LiteralPath $DataDir
        Write-Host "purged $DataDir (connector.yaml and certs)"
    }
} else {
    Write-Host "kept $DataDir (connector.yaml and certs). Use -Purge to remove."
}
