# Used by ci.yml: runs install.ps1 the way the README does, piped into
# Invoke-Expression, against the files in $env:RUNNER_TEMP\good and \bad.
$ErrorActionPreference = 'Stop'
$src = Get-Content -Raw install.ps1
$dir = Join-Path $env:RUNNER_TEMP ("ps-" + $PSVersionTable.PSVersion.Major + "\bin")

$env:LLMPOOL_DOWNLOAD_BASE = "$env:RUNNER_TEMP\good"
$env:LLMPOOL_INSTALL_DIR = $dir
$src | Invoke-Expression
$src | Invoke-Expression
& "$dir\llmpool.exe" version
if ($LASTEXITCODE -ne 0) { throw 'the installed llmpool did not run' }
$before = (Get-FileHash "$dir\llmpool.exe").Hash

function Assert-Refused([string]$what) {
    $refused = $false
    try { $src | Invoke-Expression } catch { $refused = $true }
    if (-not $refused) { throw "install.ps1 accepted $what" }
}

$env:LLMPOOL_DOWNLOAD_BASE = "$env:RUNNER_TEMP\bad"
Assert-Refused 'a tampered file over an existing install'
if ((Get-FileHash "$dir\llmpool.exe").Hash -ne $before) { throw 'a refused install changed the program' }
$env:LLMPOOL_INSTALL_DIR = "$dir-fresh"
Assert-Refused 'a tampered file'
if (Test-Path $env:LLMPOOL_INSTALL_DIR) { throw 'a refused install left files behind' }

$env:LLMPOOL_DOWNLOAD_BASE = "$env:RUNNER_TEMP\good"
$env:PROCESSOR_ARCHITECTURE = 'ARM64'
Assert-Refused 'an ARM processor'
Write-Host 'install.ps1 checks passed'
