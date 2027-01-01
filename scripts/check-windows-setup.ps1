# check-windows-setup: install Vramless with its setup program, open it, install it
# again while it runs, and remove it. For CI: it changes this account's PATH.
#
# Usage: scripts/check-windows-setup.ps1 <Vramless-Windows-x64-Setup.exe> <picture.png>
param([Parameter(Mandatory)][string]$Setup, [Parameter(Mandatory)][string]$Picture)
$ErrorActionPreference = "Stop"

$dir = "$env:LOCALAPPDATA\Programs\Vramless"
$link = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Vramless.lnk"
$key = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Vramless"
function Fail($text) {
  Get-Content "$HOME\.vramless\app.log" -ErrorAction SilentlyContinue | Write-Host
  throw "check-windows-setup: $text"
}
function Get-UserPath { (Get-Item HKCU:\Environment).GetValue("Path", "", "DoNotExpandEnvironmentNames") }
if (Test-Path $dir) { Fail "Vramless is installed on this computer already" }
$before = Get-UserPath

function Install {
  $p = Start-Process (Resolve-Path $Setup) -ArgumentList "/S" -Wait -PassThru
  if ($p.ExitCode -ne 0) { Fail "the setup ended with $($p.ExitCode)" }
}
Install
foreach ($f in "vramless.exe", "vramless-app.exe", "linux-amd64\vramless-agent", "LICENSE", "uninstall.exe") {
  if (-not (Test-Path "$dir\$f")) { Fail "$f isn't there" }
}
if (-not (Test-Path $link)) { Fail "Vramless isn't in the Start menu" }
if ((Get-ItemProperty $key).DisplayName -ne "Vramless") { Fail "Windows doesn't list Vramless among its apps" }
if ((Get-UserPath) -notlike "*$dir") { Fail "the PATH is $(Get-UserPath)" }
foreach ($f in "vramless.exe", "vramless-app.exe") {
  $v = (Get-Item "$dir\$f").VersionInfo
  if ($v.ProductName -ne "Vramless" -or $v.ProductVersion -notlike "$($env:VERSION -replace '^v|-.*$').*") { Fail "$f says that it is $($v.ProductName) $($v.ProductVersion)" }
}
& "$dir\vramless.exe" version
if ($LASTEXITCODE -ne 0) { Fail "vramless doesn't start" }

Start-Process $link
Start-Sleep 12
$app = Get-Process vramless -ErrorAction SilentlyContinue
if (-not $app) { Fail "the app didn't start" }
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$screen = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$image = New-Object System.Drawing.Bitmap $screen.Width, $screen.Height
[System.Drawing.Graphics]::FromImage($image).CopyFromScreen($screen.Location, [System.Drawing.Point]::Empty, $screen.Size)
$image.Save($Picture)

Install # an upgrade while the app is open
if (-not (Get-Process -Id $app[0].Id -ErrorAction SilentlyContinue)) { Fail "an upgrade ended the app" }
if ((Get-UserPath) -ne "$before;$dir".TrimStart(";") -and (Get-UserPath) -ne "$before$dir") { Fail "after a second time the PATH is $(Get-UserPath)" }
# The app updates itself while it is open, and opens again once it is closed.
go test ./internal/upgrade -run 'TestRealInstaller$' -count=1 -v -args "-installer=$((Resolve-Path $Setup).Path)" "-cli=$dir\vramless.exe" "-tag=$env:VERSION" "-pids=$($app.Id)"
if ($LASTEXITCODE -ne 0) { Fail "the app didn't update itself" }
$app | Stop-Process
Start-Sleep 12
$again = Get-Process vramless -ErrorAction SilentlyContinue
if (-not $again) { Fail "the new version didn't open" }
$again | Stop-Process
Start-Sleep 2

Start-Process "$dir\uninstall.exe" -ArgumentList "/S" -Wait
foreach ($i in 1..30) { if (-not (Test-Path $dir)) { break }; Start-Sleep 1 } # it goes on as a copy of itself
if (Test-Path $dir) { Fail "still there: $((Get-ChildItem $dir -Recurse).FullName -join ', ')" }
if (Test-Path $link) { Fail "the Start menu still has it" }
if (Test-Path $key) { Fail "Windows still lists it" }
if ((Get-UserPath).TrimEnd(";") -ne $before.TrimEnd(";")) { Fail "the PATH was $before and is $(Get-UserPath)" }
Write-Host "check-windows-setup: OK"
