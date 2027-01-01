# ============================================================================
# build-windows.ps1 - baut die Standanzeige-App fuer Windows (x64) mit dem
# eingebauten Stand-PC und legt sie als ZIP mit Datum/Uhrzeit im Namen unter
# standanzeige\Versionen\ ab. Flutter kann Windows-Programme nur unter
# Windows uebersetzen, deshalb dieses Skript (Linux: build-linux.sh).
#
# Voraussetzungen auf dem Windows-Rechner (einmalig):
#   - Git, Flutter (stable) im PATH
#   - Visual Studio 2022 (Community reicht) mit "Desktopentwicklung mit C++"
#   - Go (https://go.dev/dl/) fuer den eingebauten Stand-PC
#     (ohne Go: fertige standpc.exe neben dieses Skript legen)
#
# Aufruf in PowerShell im Ordner standanzeige:
#   powershell -ExecutionPolicy Bypass -File .\build-windows.ps1
#
# Auf dem Zielrechner: ZIP entpacken, standanzeige.exe starten
# (--vollbild fuer Kiosk-Betrieb, F11 schaltet um). Beim ersten Start mit
# eingebautem Stand-PC fragt die Windows-Firewall nach Netzwerkzugriff fuer
# standpc.exe - fuer private Netzwerke erlauben.
# ============================================================================
$ErrorActionPreference = 'Stop'
$base = $PSScriptRoot
Set-Location $base

flutter pub get
if ($LASTEXITCODE -ne 0) { throw 'flutter pub get fehlgeschlagen' }
flutter build windows --release
if ($LASTEXITCODE -ne 0) { throw 'flutter build windows fehlgeschlagen' }

$bundle = Join-Path $base 'build\windows\x64\runner\Release'
$exe = Join-Path $bundle 'standpc.exe'
if (Get-Command go -ErrorAction SilentlyContinue) {
    Write-Host 'Stand-PC fuer Windows (amd64) ...'
    Push-Location (Join-Path $base '..\standpc')
    $env:CGO_ENABLED = '0'; $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
    go build -trimpath -ldflags='-s -w' -o $exe .
    if ($LASTEXITCODE -ne 0) { Pop-Location; throw 'go build fehlgeschlagen' }
    Pop-Location
} elseif (Test-Path (Join-Path $base 'standpc.exe')) {
    Copy-Item (Join-Path $base 'standpc.exe') $exe -Force
} else {
    Write-Warning 'Go nicht gefunden und keine standpc.exe vorhanden - App ohne eingebauten Stand-PC'
}

$version = ((Select-String -Path pubspec.yaml -Pattern '^version:\s*(\S+)').Matches[0].Groups[1].Value -split '\+')[0]
$stamp = Get-Date -Format 'yyyyMMdd-HHmm'
$out = Join-Path $base 'Versionen'
New-Item -ItemType Directory -Force $out | Out-Null
$zip = Join-Path $out "Standanzeige_${version}_${stamp}_windows-x64.zip"
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("standanzeige-" + [Guid]::NewGuid())
New-Item -ItemType Directory $tmp | Out-Null
Copy-Item $bundle (Join-Path $tmp 'Standanzeige') -Recurse
Compress-Archive -Path (Join-Path $tmp 'Standanzeige') -DestinationPath $zip -Force
Remove-Item $tmp -Recurse -Force
Write-Host ''
Write-Host "Windows-Version abgelegt: $zip"
