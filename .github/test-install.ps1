# Used by ci.yml: runs install.ps1 the way the README does, piped into
# Invoke-Expression, against the files in $env:RUNNER_TEMP\good and \bad.
$ErrorActionPreference = 'Stop'
$src = Get-Content -Raw install.ps1
$dir = Join-Path $env:RUNNER_TEMP ("ps-" + $PSVersionTable.PSVersion.Major + "\bin")

$env:SPHR_DOWNLOAD_BASE = "$env:RUNNER_TEMP\good"
$env:SPHR_INSTALL_DIR = $dir
$src | Invoke-Expression
$src | Invoke-Expression
& "$dir\sphr.exe" version
if ($LASTEXITCODE -ne 0) { throw 'the installed spareheadroom did not run' }
$before = (Get-FileHash "$dir\sphr.exe").Hash

function Assert-Refused([string]$what) {
    $refused = $false
    try { $src | Invoke-Expression } catch { $refused = $true }
    if (-not $refused) { throw "install.ps1 accepted $what" }
}

$env:SPHR_DOWNLOAD_BASE = "$env:RUNNER_TEMP\bad"
Assert-Refused 'a tampered file over an existing install'
if ((Get-FileHash "$dir\sphr.exe").Hash -ne $before) { throw 'a refused install changed the program' }
$env:SPHR_INSTALL_DIR = "$dir-fresh"
Assert-Refused 'a tampered file'
if (Test-Path $env:SPHR_INSTALL_DIR) { throw 'a refused install left files behind' }

$env:SPHR_DOWNLOAD_BASE = "$env:RUNNER_TEMP\good"
$env:PROCESSOR_ARCHITECTURE = 'ARM64'
Assert-Refused 'an ARM processor'
$env:PROCESSOR_ARCHITECTURE = 'AMD64'

# An upgrade whose new program cannot be moved into place. The installer
# downloads into a folder under TMP, so TMP points at a folder where nothing
# may be deleted, and a move out of it is refused: the move-aside of the old
# program, in the install folder, still works, and the step that fails is the
# one that puts the new program in place. The new program differs from the
# old, so the check can tell which one is left.
$up = "$dir-upgrade"
$env:SPHR_INSTALL_DIR = $up
$src | Invoke-Expression
$old = (Get-FileHash "$up\sphr.exe").Hash
$other = Join-Path $env:RUNNER_TEMP ("other-" + $PSVersionTable.PSVersion.Major)
New-Item -ItemType Directory -Force -Path $other | Out-Null
Copy-Item "$env:RUNNER_TEMP\good\sphr-windows-amd64.exe" $other
[IO.File]::AppendAllText("$other\sphr-windows-amd64.exe", 'y')
$h = (Get-FileHash "$other\sphr-windows-amd64.exe").Hash.ToLower()
[IO.File]::WriteAllText("$other\SHA256SUMS", "$h  sphr-windows-amd64.exe`n")
$locked = Join-Path $env:RUNNER_TEMP ("tmp-locked-" + $PSVersionTable.PSVersion.Major)
New-Item -ItemType Directory -Force -Path $locked | Out-Null
$acl = Get-Acl $locked
$deny = New-Object Security.AccessControl.FileSystemAccessRule(
    [Security.Principal.WindowsIdentity]::GetCurrent().User,
    'Delete, DeleteSubdirectoriesAndFiles', 'ContainerInherit, ObjectInherit', 'InheritOnly', 'Deny')
$acl.AddAccessRule($deny)
Set-Acl $locked $acl
$env:SPHR_DOWNLOAD_BASE = $other
$savedTmp = $env:TMP
$env:TMP = $locked
# A separate PowerShell, so its exit code and printed message can be checked.
$ps = (Get-Process -Id $PID).Path
$ErrorActionPreference = 'Continue'
$out = (& $ps -NoProfile -NonInteractive -Command 'Get-Content -Raw install.ps1 | Invoke-Expression' 2>&1 | Out-String)
$code = $LASTEXITCODE
$ErrorActionPreference = 'Stop'
$env:TMP = $savedTmp
$acl = Get-Acl $locked
[void]$acl.RemoveAccessRule($deny)
Set-Acl $locked $acl
Remove-Item -LiteralPath $locked -Recurse -Force
Write-Host $out
if ($code -eq 0) { throw 'an upgrade whose move failed exited with 0' }
if ($out -notmatch 'the upgrade did not happen, and the sphr that was there before is back in place') { throw 'a failed upgrade did not say the old program is back' }
if ($out -notmatch 'Access to the path') { throw "a failed upgrade did not give the move's own error" }
if ((Get-FileHash "$up\sphr.exe").Hash -ne $old) { throw 'a failed upgrade did not leave the old program in place' }
if (Test-Path "$up\sphr.exe.old") { throw 'a failed upgrade left sphr.exe.old behind' }
& "$up\sphr.exe" version
if ($LASTEXITCODE -ne 0) { throw 'the old program does not run after a failed upgrade' }
Write-Host 'install.ps1 checks passed'
