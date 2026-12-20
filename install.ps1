# Installs spareheadroom for the current user on Windows (x86-64).
#
#   irm https://github.com/denizbalakrishnan/spareheadroom/releases/latest/download/install.ps1 | iex
#
# What it changes: it puts sphr.exe in %LOCALAPPDATA%\spareheadroom\bin,
# inside spareheadroom's own folder, adds that folder to your user PATH if it is
# not there, and runs `sphr setup`, which downloads llama.cpp into the same
# spareheadroom folder. It never asks for administrator rights. Running it again
# upgrades spareheadroom. INSTALL.md explains every step and how to undo them.
#
# Optional settings, given as environment variables before running it, for
# example  $env:SPHR_NO_SETUP = "1"
#   SPHR_VERSION=v0.1.1      install that release instead of the latest
#   SPHR_INSTALL_DIR=DIR     put the program in DIR instead
#   SPHR_NO_MODIFY_PATH=1    leave your user PATH alone
#   SPHR_NO_SETUP=1          skip `sphr setup`
#   SPHR_DOWNLOAD_BASE=URL   take the release files from this web address
#                            or local folder (for mirrors and tests)

# Everything runs inside this block: piped into iex, the settings below would
# otherwise stay changed in your PowerShell window, and a download cut off
# halfway runs nothing.
& {
    $ErrorActionPreference = 'Stop'
    # Windows PowerShell 5.1 draws a progress bar so slowly it slows the download itself.
    $ProgressPreference = 'SilentlyContinue'
    # Windows PowerShell 5.1 may not offer TLS 1.2 by default, and GitHub requires it.
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = 'https://github.com/denizbalakrishnan/spareheadroom'
    $asset = 'sphr-windows-amd64.exe'

    function Say([string]$text) { Write-Host $text }
    # A thrown error stops the script without closing the window it was pasted into.
    function Fail([string]$text) {
        Write-Host ''
        Write-Host "spareheadroom was not installed: $text" -ForegroundColor Red
        throw 'spareheadroom install stopped.'
    }

    if ($env:SPHR_DOWNLOAD_BASE) {
        $base = $env:SPHR_DOWNLOAD_BASE.TrimEnd('/', '\')
    } elseif ($env:SPHR_VERSION) {
        $v = $env:SPHR_VERSION
        if (-not $v.StartsWith('v')) { $v = 'v' + $v }
        $base = "$repo/releases/download/$v"
    } else {
        $base = "$repo/releases/latest/download"
    }
    if ($env:SPHR_INSTALL_DIR) {
        $dir = $env:SPHR_INSTALL_DIR
    } else {
        $dir = Join-Path $env:LOCALAPPDATA 'spareheadroom\bin'
    }
    $exe = Join-Path $dir 'sphr.exe'

    Say 'Installing spareheadroom for this user only. Nothing here needs administrator rights.'

    # A 32-bit PowerShell on 64-bit Windows reports x86 in the first variable
    # and the real processor in the second.
    $arches = @($env:PROCESSOR_ARCHITECTURE, $env:PROCESSOR_ARCHITEW6432)
    try { $arches += [string][Runtime.InteropServices.RuntimeInformation]::OSArchitecture } catch { }
    if ($arches -contains 'ARM64') {
        Fail "this PC has an ARM processor, and spareheadroom's Windows release is built for x86-64 (Intel and AMD) processors only. You can build it from source instead: see $repo#build-from-source"
    }
    if (-not (($arches -contains 'AMD64') -or ($arches -contains 'X64'))) {
        Fail "this is 32-bit Windows, and spareheadroom's Windows release is built for 64-bit Windows only. You can build it from source instead: see $repo#build-from-source"
    }
    Say "1. This computer runs 64-bit Windows on an x86-64 processor, so the file to get is $asset."

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('sphr-install-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        Say "2. Downloading $asset and its checksum list, SHA256SUMS, from $base"
        foreach ($name in @($asset, 'SHA256SUMS')) {
            $out = Join-Path $tmp $name
            if (Test-Path -LiteralPath $base -PathType Container) {
                $from = Join-Path $base $name
                if (-not (Test-Path -LiteralPath $from)) { Fail "$base has no file named $name." }
                Copy-Item -LiteralPath $from -Destination $out
            } else {
                try {
                    Invoke-WebRequest -Uri "$base/$name" -OutFile $out -UseBasicParsing
                } catch {
                    Fail "could not download $base/$name ($($_.Exception.Message)). Check your internet connection and try again."
                }
            }
        }

        Say "3. Checking that the file's SHA-256 fingerprint matches the one published with it."
        $want = $null
        foreach ($line in Get-Content -LiteralPath (Join-Path $tmp 'SHA256SUMS')) {
            $parts = $line.Trim() -split '\s+'
            if ($parts.Count -ge 2 -and $parts[1].TrimStart('*') -eq $asset) { $want = $parts[0]; break }
        }
        if (-not $want) { Fail "SHA256SUMS does not list $asset." }
        $got = (Get-FileHash -LiteralPath (Join-Path $tmp $asset) -Algorithm SHA256).Hash
        if ($got -ne $want) {
            Fail "$asset does not match its published fingerprint, so it was damaged or altered on the way. Nothing was changed. Try again later, and report it at $repo/issues if it keeps happening."
        }
        Say '   It matches.'
        try { $ver = & (Join-Path $tmp $asset) version } catch { $ver = $null }
        if ((-not $ver) -or $LASTEXITCODE -ne 0) { Fail 'the downloaded program does not run on this computer. Nothing was changed.' }

        Say "4. Putting the program at $exe"
        New-Item -ItemType Directory -Force -Path $dir | Out-Null
        # A running sphr.exe cannot be overwritten, but it can be renamed:
        # move it aside, put the new one in place, and tidy up when possible.
        $old = "$exe.old"
        if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
        $movedAside = $false
        if (Test-Path -LiteralPath $exe) { Move-Item -LiteralPath $exe -Destination $old -Force; $movedAside = $true }
        try {
            Move-Item -LiteralPath (Join-Path $tmp $asset) -Destination $exe
        } catch {
            $why = $_.Exception.Message
            # Put the old program back, so a failed upgrade does not leave none.
            if ($movedAside) { Move-Item -LiteralPath $old -Destination $exe -Force -ErrorAction SilentlyContinue }
            if ($movedAside -and (Test-Path -LiteralPath $exe)) {
                Fail "the upgrade did not happen, and the sphr that was there before is back in place at $exe ($why). Close any running sphr, then run the installer again."
            }
            if ($movedAside) {
                Fail "the new program could not be put at $exe, and the one that was there could not be put back; it is at $old ($why). Close any running sphr, then run the installer again."
            }
            Fail "the program could not be put at $exe ($why). Close any running sphr, then run the installer again."
        }
        if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
        Say "   Installed: $(@($ver)[0])"
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    Say '5. Making sure your terminal can find sphr.'
    $pathChanged = $false
    # The user PATH is read and written as stored, so entries such as
    # %USERPROFILE%\bin stay unexpanded.
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
    $userPath = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    $entries = @($userPath -split ';' | Where-Object { $_ } | ForEach-Object { [Environment]::ExpandEnvironmentVariables($_).TrimEnd('\') })
    if ($entries -contains $dir.TrimEnd('\')) {
        Say "   $dir is already on your user PATH."
    } elseif ($env:SPHR_NO_MODIFY_PATH -eq '1') {
        Say "   $dir is not on your PATH, and SPHR_NO_MODIFY_PATH=1 says to leave it so."
        Say "   Run sphr as `"$exe`", or add that folder to your PATH yourself."
    } else {
        $newPath = $userPath.TrimEnd(';')
        if ($newPath) { $newPath += ';' }
        $key.SetValue('Path', $newPath + $dir, [Microsoft.Win32.RegistryValueKind]::ExpandString)
        # Tell Windows the setting changed, so new terminals see it without signing out.
        try {
            Add-Type -Namespace SphrInstall -Name Win32 -MemberDefinition '[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint msg, UIntPtr wParam, string lParam, uint flags, uint timeout, out UIntPtr result);'
            $r = [UIntPtr]::Zero
            [SphrInstall.Win32]::SendMessageTimeout([IntPtr]0xffff, 0x1A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$r) | Out-Null
        } catch { }
        $env:Path = "$env:Path;$dir"
        $pathChanged = $true
        Say "   Added $dir to the end of your user PATH (only for your account), so that new terminals find sphr."
    }
    $key.Close()

    if ($env:SPHR_NO_SETUP -eq '1') {
        Say '6. Skipping sphr setup, because SPHR_NO_SETUP=1. Run it yourself before using spareheadroom: sphr setup'
    } else {
        Say "6. Running sphr setup. It downloads the llama.cpp build spareheadroom is tested with into spareheadroom's own"
        Say '   folder and checks it: about 24 MB, or about 714 MB on a PC with an NVIDIA graphics card.'
        & $exe setup
        if ($LASTEXITCODE -ne 0) {
            Fail "spareheadroom itself is installed at $exe, but sphr setup did not finish. Fix the problem it printed above, then run: sphr setup"
        }
    }

    Say ''
    Say 'spareheadroom is installed.'
    if ($pathChanged) {
        Say 'This window can use spareheadroom now. Other terminal windows need to be closed and opened again first.'
    }
    Say @'

Next, on each computer that helps (a worker), start it and leave it running:
  sphr worker -listen 0.0.0.0:50052 -cache -secret
-secret encrypts the link and lets in only a host that has this worker's
secret. The first time, the worker prints a line that ends with the secret.
Copy that line now: later starts print it without the secret.

On the computer you sit at (the host), with a model file in .gguf format:
  sphr init path/to/model.gguf
Paste each worker's line between the [ ] of "workers" in sphr.json, then:
  sphr start
'@
}
