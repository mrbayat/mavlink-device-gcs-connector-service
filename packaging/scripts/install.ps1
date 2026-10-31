#Requires -RunAsAdministrator
$ErrorActionPreference = 'Stop'

$ServiceName = 'mavlink-device-gcs-connector'
$BinDir = 'C:\Program Files\mavlink-device-gcs-connector'
$DataDir = 'C:\ProgramData\mavlink-device-gcs-connector'
$CertsDir = Join-Path $DataDir 'certs'
$ExeName = 'mavlink-device-gcs-connector.exe'
$ExePath = Join-Path $BinDir $ExeName
$LiveConfig = Join-Path $DataDir 'connector.yaml'
$ExampleName = 'connector.yaml.example'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$SourceExe = Join-Path $ScriptDir $ExeName
$SourceExample = Join-Path $ScriptDir $ExampleName

if (-not (Test-Path -LiteralPath $SourceExe)) {
    throw "missing $SourceExe (run install.ps1 from the extracted zip)"
}
if (-not (Test-Path -LiteralPath $SourceExample)) {
    throw "missing $SourceExample"
}

New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
New-Item -ItemType Directory -Force -Path $DataDir | Out-Null
New-Item -ItemType Directory -Force -Path $CertsDir | Out-Null

Copy-Item -Force -LiteralPath $SourceExe -Destination $ExePath
Copy-Item -Force -LiteralPath $SourceExample -Destination (Join-Path $BinDir $ExampleName)

if (-not (Test-Path -LiteralPath $LiveConfig)) {
    Copy-Item -LiteralPath $SourceExample -Destination $LiveConfig
    Write-Host "created $LiveConfig from example"
} else {
    Write-Host "kept existing $LiveConfig"
}

# Quotes protect Program Files / ProgramData paths with spaces.
$BinPath = '"{0}" --config "{1}"' -f $ExePath, $LiveConfig
$existing = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($null -eq $existing) {
    New-Service `
        -Name $ServiceName `
        -BinaryPathName $BinPath `
        -DisplayName 'MAVLink Device GCS Connector' `
        -Description 'Bridges local Mission Planner TCP to the MAVLink device router over mTLS.' `
        -StartupType Automatic | Out-Null
    Write-Host "created service $ServiceName (Automatic; not started)"
} else {
    # sc.exe requires a space after '='.
    $sc = Start-Process -FilePath sc.exe -ArgumentList @('config', $ServiceName, "binPath= $BinPath", 'start= auto') -Wait -PassThru -NoNewWindow
    if ($sc.ExitCode -ne 0) {
        throw "sc.exe config failed with exit $($sc.ExitCode)"
    }
    Write-Host "updated service $ServiceName binPath (not restarted)"
}

Write-Host "install complete. Place certs under $CertsDir, set id/device in $LiveConfig, then: Start-Service $ServiceName"
