# Staging install for gcs-connector video on a PC that already has the MAVLink connector.
# Additive: does not replace or restart the MAVLink Windows service.
# No Windows service for video in this pack (Phase 10).
# This file must stay pure ASCII (Windows PowerShell 5.1 ANSI parse).
param(
    [switch]$Check,
    [switch]$Uninstall,
    [switch]$Force,
    [string]$Root = "",
    [int]$WhepPort = 8889,
    [int]$TokenPort = 8443,
    [string]$ReorderWindow = "300ms"
)

$ErrorActionPreference = "Stop"

function Write-Log([string]$msg) { Write-Host $msg }

# connector.yaml keys (packaging/connector.yaml.example):
#   router, server_name, ca_file, cert_file, key_file, id, device, listen
function Get-ConnectorMap([string]$path) {
    $map = @{}
    foreach ($line in Get-Content -LiteralPath $path) {
        $t = ($line -split "#", 2)[0].Trim()
        if (-not $t -or $t.StartsWith(" ") -or -not $t.Contains(":")) { continue }
        $i = $t.IndexOf(":")
        $k = $t.Substring(0, $i).Trim()
        $v = $t.Substring($i + 1).Trim().Trim('"').Trim("'")
        if ($k) { $map[$k] = $v }
    }
    foreach ($need in @("device", "router", "ca_file", "cert_file", "key_file")) {
        if (-not $map.ContainsKey($need) -or [string]::IsNullOrWhiteSpace($map[$need])) {
            throw "connector.yaml missing $need"
        }
    }
    return $map
}

function Get-Host([string]$router) {
    return ($router -split ":", 2)[0]
}

# Lookup rule for connector.yaml:
#   1) C:\ProgramData\mavlink-device-gcs-connector\connector.yaml
#   2) else the only (or lexicographically first) C:\ProgramData\...\ <digits>\connector.yaml
#      (instance subfolder used by some connector installs; certs often under <digits>\certs\)
function Find-ConnectorYaml([string]$dataDir) {
    $rootYaml = Join-Path $dataDir "connector.yaml"
    if (Test-Path -LiteralPath $rootYaml) {
        return $rootYaml
    }
    $found = @()
    if (Test-Path -LiteralPath $dataDir) {
        Get-ChildItem -LiteralPath $dataDir -Directory -ErrorAction SilentlyContinue | ForEach-Object {
            if ($_.Name -match '^\d+$') {
                $cand = Join-Path $_.FullName "connector.yaml"
                if (Test-Path -LiteralPath $cand) { $found += $cand }
            }
        }
    }
    if ($found.Count -eq 1) {
        return $found[0]
    }
    if ($found.Count -gt 1) {
        $sorted = $found | Sort-Object
        Write-Log "multiple instance connector.yaml files; using $($sorted[0])"
        return $sorted[0]
    }
    return $null
}

function Format-YamlPath([string]$p) {
    # YAML double-quoted strings treat backslash as escape; use single quotes.
    $escaped = $p -replace "'", "''"
    return "'$escaped'"
}

function Test-IsElevated {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $p = New-Object Security.Principal.WindowsPrincipal($id)
    return $p.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

# ShellLink LinkFlags bit SLDF_RUNAS_USER (0x20) at byte offset 0x15.
function Set-LnkRunAsAdministrator([string]$lnkPath) {
    if (-not (Test-Path -LiteralPath $lnkPath)) {
        throw "shortcut missing: $lnkPath"
    }
    $bytes = [System.IO.File]::ReadAllBytes($lnkPath)
    if ($bytes.Length -lt 0x16) {
        throw "shortcut too small to set Run as administrator: $lnkPath"
    }
    $bytes[0x15] = $bytes[0x15] -bor 0x20
    [System.IO.File]::WriteAllBytes($lnkPath, $bytes)
}

function Test-LnkRunAsAdministrator([string]$lnkPath) {
    if (-not (Test-Path -LiteralPath $lnkPath)) { return $false }
    $bytes = [System.IO.File]::ReadAllBytes($lnkPath)
    if ($bytes.Length -lt 0x16) { return $false }
    return (($bytes[0x15] -band 0x20) -ne 0)
}

function New-StartVideoCmd([string]$exe, [string]$cfg, [string]$log) {
    # Pure ASCII .cmd. Elevation gate matches the Desktop shortcut (Run as administrator).
    return @"
@echo off
setlocal
set LOG=$log
set EXE=$exe
set CFG=$cfg

rem Require the same elevated Administrator identity as the Desktop shortcut.
net session >nul 2>&1
if errorlevel 1 (
  echo ERROR: not elevated.
  echo The MAVLink certs directory is only readable by elevated Administrators.
  echo Use the Desktop "MAVLink Video" shortcut ^(Run as administrator^) and accept UAC.
  echo Log path: %LOG%
  pause
  exit /b 1
)

if exist "%LOG%" for %%A in ("%LOG%") do if %%~zA GTR 5242880 move /Y "%LOG%" "%LOG%.1" >nul

echo Video is running. Log: %LOG%
echo Close this window to stop video.
"%EXE%" video --config "%CFG%" >> "%LOG%" 2>&1
set RC=%ERRORLEVEL%
if not "%RC%"=="0" (
  echo.
  echo ERROR: video exited with code %RC%
  echo Log: %LOG%
  echo ---- last 20 lines ----
  powershell -NoProfile -Command "if (Test-Path -LiteralPath '%LOG%') { Get-Content -LiteralPath '%LOG%' -Tail 20 } else { Write-Output '(log file missing)' }"
  echo ---- end ----
  pause
  exit /b %RC%
)
endlocal
"@
}

$ProgramFilesDir = if ($Root) { Join-Path $Root "ProgramFiles\mavlink-device-gcs-connector" } else { Join-Path ${env:ProgramFiles} "mavlink-device-gcs-connector" }
$DataDir = if ($Root) { Join-Path $Root "ProgramData\mavlink-device-gcs-connector" } else { "C:\ProgramData\mavlink-device-gcs-connector" }
$VideoDir = Join-Path $ProgramFilesDir "video"
$ExeName = "mavlink-device-gcs-connector-video.exe"
$ExeDst = Join-Path $VideoDir $ExeName
$LiveVideoYaml = Join-Path $DataDir "connector-video.yaml"
$StartCmd = Join-Path $VideoDir "start-video.cmd"
$LogFile = Join-Path $DataDir "video.log"
$Marker = Join-Path $DataDir ".video-staging-installed"
$DesktopLnkName = "MAVLink Video.lnk"

if ($Uninstall) {
    Write-Log "uninstall video staging pieces only"
    if (Test-Path -LiteralPath $StartCmd) { Remove-Item -LiteralPath $StartCmd -Force }
    if (Test-Path -LiteralPath $ExeDst) { Remove-Item -LiteralPath $ExeDst -Force }
    if (Test-Path -LiteralPath $Marker) { Remove-Item -LiteralPath $Marker -Force }
    $desk = Join-Path ([Environment]::GetFolderPath("Desktop")) $DesktopLnkName
    if (Test-Path -LiteralPath $desk) { Remove-Item -LiteralPath $desk -Force }
    Write-Log "left $LiveVideoYaml in place if present; MAVLink service untouched"
    exit 0
}

$LiveConnectorYaml = Find-ConnectorYaml $DataDir
if (-not $LiveConnectorYaml) {
    throw "missing connector.yaml under $DataDir (root or <instance>\connector.yaml) - install the MAVLink connector first"
}
Write-Log "using connector.yaml: $LiveConnectorYaml"
$map = Get-ConnectorMap $LiveConnectorYaml
$hostName = Get-Host $map["router"]
$serverName = if ($map.ContainsKey("server_name") -and $map["server_name"]) { $map["server_name"] } else { $hostName }
$device = $map["device"]

$ca = $map["ca_file"]
$cCert = $map["cert_file"]
$cKey = $map["key_file"]
$caQ = Format-YamlPath $ca
$certQ = Format-YamlPath $cCert
$keyQ = Format-YamlPath $cKey

$yaml = @"
# Generated by packaging/install-video.ps1 from connector.yaml (device/router/certs).
video:
  enabled: true
  whep_base_url: "https://${hostName}:${WhepPort}"
  path: "dm/${device}/cam0"
  auth:
    mode: token
    token_url: "https://${hostName}:${TokenPort}/v1/token"
    server_name: "${serverName}"
    ca_file: ${caQ}
    cert_file: ${certQ}
    key_file: ${keyQ}
    timeout: 5s
  output:
    host: "127.0.0.1"
    port: 5600
    payload_type: 96
    reorder_window: ${ReorderWindow}
    reorder_max_packets: 512
  no_media_timeout: 3s
  status_interval: 10s
"@

function Find-VideoExe() {
    $src = Join-Path $PSScriptRoot "mavlink-device-gcs-connector-video.exe"
    if (Test-Path -LiteralPath $src) { return $src }
    $src = Join-Path $ProgramFilesDir "mavlink-device-gcs-connector.exe"
    if (Test-Path -LiteralPath $src) { return $src }
    if ($Root) {
        $src = Join-Path $ProgramFilesDir "mavlink-device-gcs-connector-video.exe"
        if (Test-Path -LiteralPath $src) { return $src }
    }
    return $null
}

function Test-CertReadable([string]$path, [string]$label) {
    if (-not (Test-Path -LiteralPath $path)) {
        throw "missing $label : $path"
    }
    try {
        $fs = [System.IO.File]::Open($path, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::ReadWrite)
        $fs.Close()
    } catch {
        throw "cannot read $label as current identity: $path ($_). packaging/scripts/install.ps1 creates certs under an elevated Administrator; the Desktop shortcut must Run as administrator."
    }
    Write-Log "readable by current identity: $label=$path"
}

function Invoke-VideoCheck([string]$exe, [string]$cfg) {
    Write-Log "running: $exe video --check --config $cfg"
    & $exe video --check --config $cfg
    if ($LASTEXITCODE -ne 0) { throw "video --check failed (token must be HTTP 200)" }
}

function Write-LaunchIdentityNote {
    Write-Log "LAUNCH IDENTITY: Desktop shortcut requires elevated Administrator (UAC). Same identity as this elevated install check."
    Write-Log "Reason: packaging/scripts/install.ps1 creates ProgramData certs with New-Item while #Requires -RunAsAdministrator and sets no explicit ACL; non-elevated users get Access denied on the cert files."
}

if ($Check) {
    Write-Log "---- generated connector-video.yaml (check only) ----"
    Write-Host $yaml
    Write-LaunchIdentityNote
    if (-not $Root) {
        if (-not (Test-IsElevated)) {
            throw "CHECK requires an elevated Administrator PowerShell (same identity as the Desktop shortcut)."
        }
        Test-CertReadable $ca "ca_file"
        Test-CertReadable $cCert "cert_file"
        Test-CertReadable $cKey "key_file"
    }
    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("connector-video-check-" + [guid]::NewGuid().ToString() + ".yaml")
    try {
        Set-Content -LiteralPath $tmp -Value $yaml -Encoding ASCII
        $exe = Find-VideoExe
        if ($exe) {
            Invoke-VideoCheck $exe $tmp
        } else {
            Write-Log "skip video --check (no connector exe found next to script or under Program Files)"
        }
    } finally {
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force }
    }
    Write-Log "CHECK OK (elevated Administrator identity - matches shortcut Run as administrator)"
    exit 0
}

if ((Test-Path -LiteralPath $LiveVideoYaml) -and -not $Force) {
    throw "$LiveVideoYaml exists (use -Force to backup and overwrite)"
}
if ((Test-Path -LiteralPath $LiveVideoYaml) -and $Force) {
    $bak = "$LiveVideoYaml.bak.$(Get-Date -Format yyyyMMddHHmmss)"
    Copy-Item -LiteralPath $LiveVideoYaml -Destination $bak
    Write-Log "backup -> $bak"
}

New-Item -ItemType Directory -Force -Path $VideoDir, $DataDir | Out-Null

$src = Find-VideoExe
if (-not $src) {
    throw "no connector exe found to copy into video\"
}
Copy-Item -LiteralPath $src -Destination $ExeDst -Force
Write-Log "installed $ExeDst"

Set-Content -LiteralPath $LiveVideoYaml -Value $yaml -Encoding ASCII
Write-Log "wrote $LiveVideoYaml"

Write-LaunchIdentityNote
if (-not $Root) {
    if (-not (Test-IsElevated)) {
        throw "install must run elevated (Admin PowerShell). The shortcut will also require elevation to read certs."
    }
    Test-CertReadable $ca "ca_file"
    Test-CertReadable $cCert "cert_file"
    Test-CertReadable $cKey "key_file"
}

Invoke-VideoCheck $ExeDst $LiveVideoYaml

$cmdText = New-StartVideoCmd -exe $ExeDst -cfg $LiveVideoYaml -log $LogFile
Set-Content -LiteralPath $StartCmd -Value $cmdText -Encoding ASCII
Write-Log "wrote $StartCmd (elevation gate + failure pause; no Windows service)"

$lnkPath = $null
try {
    if ($Root) {
        $deskDir = Join-Path $Root "Desktop"
        New-Item -ItemType Directory -Force -Path $deskDir | Out-Null
        $lnkPath = Join-Path $deskDir $DesktopLnkName
    } else {
        $lnkPath = Join-Path ([Environment]::GetFolderPath("Desktop")) $DesktopLnkName
    }
    $Wsh = New-Object -ComObject WScript.Shell
    $lnk = $Wsh.CreateShortcut($lnkPath)
    $lnk.TargetPath = $StartCmd
    $lnk.WorkingDirectory = $VideoDir
    $lnk.Description = "Start GCS connector video elevated (UAC). Not a Windows service."
    $lnk.Save()
    Set-LnkRunAsAdministrator $lnkPath
    if (-not (Test-LnkRunAsAdministrator $lnkPath)) {
        throw "failed to set Run as administrator on $lnkPath"
    }
    Write-Log "Desktop shortcut: $lnkPath (Run as administrator = yes)"
} catch {
    if ($Root) { throw }
    Write-Log "shortcut skipped: $_"
}

New-Item -ItemType File -Force -Path $Marker | Out-Null
Write-Log "install complete. Start video via Desktop shortcut (accept UAC) or elevated $StartCmd"
Write-Log "CHECK: PASS under elevated Administrator - same identity the shortcut uses after UAC."
Write-Log "Set Mission Planner HUD pipeline (see MISSION-PLANNER-VIDEO.md). No Windows service yet."
