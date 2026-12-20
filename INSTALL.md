# Installing spareheadroom

This page is for a person installing spareheadroom, and for an AI assistant doing it on that person's behalf. The last section is addressed to assistants.

Two words first. The **host** is the computer you sit at and type into; it holds the model file, runs the model and serves the chat page. Make it the computer with the graphics card and the most RAM: in the tested pair, a Windows PC with an NVIDIA card (a Mac as the host with other machines as workers is not tested yet). A **worker** is a computer that lends its memory to the host. Every computer in the pool needs spareheadroom, installed the same way.

A **terminal** is the window where you type commands: **PowerShell** on Windows (search the Start menu for "PowerShell"), **Terminal** on a Mac (in Applications, Utilities), and the terminal of your choice on Linux.

## Which computers work

| Computer | Release file | Status |
|---|---|---|
| Windows, 64-bit, Intel or AMD processor | `sphr-windows-amd64.exe` | Tested as host; as a worker, only for a host on the same PC |
| Mac with Apple Silicon (M1 or later) | `sphr-macos-arm64` | Tested as a worker and on its own; as the host of a pool, not yet |
| Linux, 64-bit Intel or AMD processor | `sphr-linux-amd64` | Built, not tested yet |

Intel Macs, Windows on ARM, 32-bit systems and Linux on ARM have no release file. On those, [build from source](README.md#build-from-source).

## Install with one command

On **Windows**, in PowerShell (not as administrator):

```powershell
irm https://github.com/denizbalakrishnan/spareheadroom/releases/latest/download/install.ps1 | iex
```

On a **Mac** or **Linux**, in a terminal:

```sh
curl -fsSL https://github.com/denizbalakrishnan/spareheadroom/releases/latest/download/install.sh | sh
```

You can read each script before running it: [install.ps1](install.ps1), [install.sh](install.sh).

These commands take the scripts from the newest release, where they are listed in its `SHA256SUMS`. v0.1.1 is the first release that carries them; v0.1.0, published under the old name llmpool, has none. To do without them, [install by hand](#install-by-hand) or [build from source](README.md#build-from-source).

### What the command does and changes

1. Works out the system and processor, and stops with a message on one that has no release file.
2. Downloads that system's spareheadroom file and `SHA256SUMS` from the latest [release](https://github.com/denizbalakrishnan/spareheadroom/releases). A SHA-256 checksum is a fingerprint of a file: if even one byte differs, so does the fingerprint.
3. Checks the file against its fingerprint in `SHA256SUMS`. If they differ, it stops and changes nothing.
4. Puts the program in place, for your user account only:
   - Windows: `%LOCALAPPDATA%\spareheadroom\bin\sphr.exe`, inside spareheadroom's own folder.
   - Mac and Linux: `~/.local/bin/sphr`.
5. Makes sure a terminal can find it. The **PATH** is the list of folders a terminal searches for commands. If the folder above is not on it:
   - Windows: adds the folder to the end of your user PATH (your account only, not the whole computer). The PowerShell window that ran the command can use `sphr` at once; other windows need to be opened again.
   - Mac and Linux: adds one line, ending in `# added by the spareheadroom installer`, to your shell's startup file: `~/.zshrc` for zsh (the Mac default), `~/.bash_profile` for bash on a Mac, `~/.bashrc` for bash on Linux, `~/.config/fish/config.fish` for fish, otherwise `~/.profile`. Open a new terminal afterwards.
   It prints exactly what it changed.
6. Runs `sphr setup`, which downloads the llama.cpp build spareheadroom is tested with into spareheadroom's own folder and checks it against llama.cpp's published checksums. The download is 16 MB on a Mac and 714 MB on a Windows PC with an NVIDIA graphics card; a Windows PC without one gets the smaller processor-only build. `sphr setup` prints each file's size as it downloads.
7. Prints the next commands.

It never asks for an administrator password or `sudo`, never asks a question, and is safe to run again.

### Options

Set these before the command. On Windows, for example, `$env:SPHR_NO_SETUP = "1"` first; on a Mac or Linux, put them before `sh`: `curl -fsSL ... | SPHR_NO_SETUP=1 sh`.

| Setting | Effect |
|---|---|
| `SPHR_VERSION=v0.1.1` | Installs that release instead of the latest. |
| `SPHR_INSTALL_DIR=FOLDER` | Puts the program in that folder instead. |
| `SPHR_NO_MODIFY_PATH=1` | Leaves your PATH and startup files alone. |
| `SPHR_NO_SETUP=1` | Skips `sphr setup`; run it yourself before using spareheadroom. |
| `SPHR_DOWNLOAD_BASE=ADDRESS` | Takes the release files from that web address or local folder. |

## Check that it worked

Open a new terminal and run:

```
sphr version
```

It prints two lines. The first is the spareheadroom version and the llama.cpp build it needs:

```
sphr v0.1.1 (llama.cpp b12774)
```

The second names the llama.cpp in spareheadroom's folder and its build. If it says `not installed`, run `sphr setup`. v0.1.0 printed only the first line, and it began with `llmpool`.

## Install by hand

1. From the [releases page](https://github.com/denizbalakrishnan/spareheadroom/releases), download the file for your system (see the table above) and `SHA256SUMS`.
2. Check its fingerprint and compare it with that file's line in `SHA256SUMS`:
   - Windows: `certutil -hashfile sphr-windows-amd64.exe SHA256`
   - Mac: `shasum -a 256 sphr-macos-arm64`
   - Linux: `sha256sum sphr-linux-amd64`
   If they differ, delete the file and download it again.
3. Rename it to `sphr` (`sphr.exe` on Windows). On a Mac or Linux also run `chmod +x sphr`. A Mac needs `xattr -d com.apple.quarantine sphr` once if the file came through a browser. The files are not signed, so Windows may ask before the first run.
4. Move it to a folder on your PATH, or run it from its folder as `./sphr` (`.\sphr` in PowerShell).
5. Run `sphr setup`.

## Upgrading

Run the one-line command again. Do it on every computer in the pool: all of them need the same llama.cpp build. If `sphr setup` then says the folder holds a different llama.cpp build, stop the pool (`sphr stop` on the host, Ctrl+C on each worker) and run:

```
sphr setup -force
```

## Removing everything

Stop spareheadroom first: `sphr stop` on the host, Ctrl+C in each worker's window. If you installed what `sphr dedicate` wrote, run the remove commands it printed.

**Windows**

1. Delete the folder `%LOCALAPPDATA%\spareheadroom` (type that into File Explorer's address bar). It holds the program, llama.cpp, the logs, the pool's API key and a worker's secret.
2. Remove `%LOCALAPPDATA%\spareheadroom\bin` from your user PATH: in the Start menu, search for "Edit environment variables for your account", select `Path`, then Edit, select the spareheadroom line and Delete.
3. If a worker ran with `-cache`, delete llama.cpp's cache folder. It is probably `%LOCALAPPDATA%\llama.cpp\rpc`, but that has not been checked on a Windows worker, so look before you delete.

**Mac**

```sh
rm ~/.local/bin/sphr
rm -rf ~/Library/Caches/spareheadroom
```

Then delete the line ending in `# added by the spareheadroom installer` from your shell's startup file (`~/.zshrc` on most Macs). If a worker ran with `-cache`, also delete `~/Library/Caches/llama.cpp/rpc`.

**Linux**

```sh
rm ~/.local/bin/sphr
rm -rf ~/.cache/spareheadroom
```

Then delete the marked line from your shell's startup file.

**Everywhere:** delete `sphr.json` from the folder you ran `sphr init` in, and any model files you no longer want.

## When something goes wrong

| Message | What to do |
|---|---|
| `spareheadroom was not installed: ... does not match its published fingerprint` | The download was damaged or altered. Nothing was changed. Run the command again later; if it keeps happening, [report it](https://github.com/denizbalakrishnan/spareheadroom/issues). |
| `spareheadroom was not installed: could not download ...` | Check the internet connection and run the command again. |
| `spareheadroom was not installed: this is an Intel Mac ...`, `... an ARM processor ...`, `... 32-bit Windows ...`, `... no release file for ...` | No release file exists for this computer. [Build from source](README.md#build-from-source). |
| `spareheadroom was not installed: this looks like Windows` | The Mac and Linux command was run in Git Bash or a similar shell. Use the Windows command in PowerShell. |
| `curl: command not found` | That Linux system has no curl. Install curl with its package manager, then run the command again. |
| `running scripts is disabled on this system` | This happens when `install.ps1` is run as a saved file. The one-line command is not affected; use it instead. |
| `sphr: command not found` (Mac, Linux) or `The term 'sphr' is not recognized` (Windows) | Open a new terminal window. If it still happens, run the program by its full path, shown by the installer in step 4. |
| `spareheadroom was not installed: spareheadroom itself is installed ..., but sphr setup did not finish` | Fix what `sphr setup` printed above it, usually the internet connection, then run `sphr setup`. |
| `spareheadroom was not installed: the upgrade did not happen, and the sphr that was there before is back in place ...` (Windows) | Close every window running sphr, including workers, then run the command again. |
| `... is in use. Stop the pool and any worker on this machine, then run setup again` | Run `sphr stop`, press Ctrl+C in any worker window, then `sphr setup -force`. |
| `... holds llama.cpp ..., but this spareheadroom uses ...` | Stop the pool, then run `sphr setup -force`. |
| `sphr doctor` says `skipped` for llama.cpp: `its build was not recorded` | The folder holds a llama.cpp with no record of its build, such as one copied there by hand. To have it checked, stop the pool and any worker, then run `sphr setup -force`. |

## For AI assistants

You are helping a person install and start spareheadroom. Follow these steps in order. Explain each step in one plain sentence before you do it or ask the person to do it. If you can only chat, give the person each command to paste and wait for them to tell you what it printed; if you can run commands, run them yourself and show what they printed.

1. **Ask which computers take part.** Ask which computer the person sits at (the host) and which ones will help (the workers), and which system each one runs. The host holds the model file, so suggest the computer with the graphics card and the most RAM, as at the top of this page. Check each against "Which computers work" above. If one has no release file, say so and stop for that computer; building from source is a choice for the person to make.
2. **Install on each computer** with the one-line command for its system, in a terminal opened as the person's normal user. If that command cannot find its files, follow "Install by hand" instead. Never use `sudo`, an administrator terminal, or "Run as administrator", and never change the execution policy, firewall or security settings. The installer does not need any of that.
3. **Check it worked** with `sphr version` in a new terminal, as in "Check that it worked".
4. **If a step fails, stop.** Find the message in "When something goes wrong" and do what it says. If the message is not there, or the fix does not work, show the person the exact message and ask before doing anything else. Do not improvise workarounds, download spareheadroom or llama.cpp from anywhere else, or edit the scripts.
5. **Start each worker** on a worker computer:

   ```
   sphr worker -listen 0.0.0.0:50052 -cache -secret
   ```

   It must stay running, so it needs its own terminal window. `-secret` encrypts the link and admits only a host that has the worker's secret. The first time, the worker makes the secret and prints a line for the host that ends in `"secret":"..."`. Have the person copy that line now: later starts print it without the secret, and `sphr worker` with `-secret -show-secret` prints it again. Treat the secret like a password: it goes only into `sphr.json` on the host (step 7), never into a chat, an issue or a log you share. The person carries the line to the host themselves, typed there or on a USB stick: `init` finds the worker, but its answer on the network never carries the secret.

   A worker started without `-secret` or `-allow` runs llama.cpp's `rpc-server` with no password and no encryption, open to anything that can reach its port. Suggest that only if the person says they trust their network completely. `-allow` with the host's address, for example `-allow 192.168.1.10`, refuses every other machine but encrypts nothing; on the host, `ipconfig` (Windows) or `ipconfig getifaddr en0` (Mac) shows that address. In every case, never make a worker reachable from outside the home network, and never set up port forwarding or tunnels to one.

   If Windows or macOS asks whether to allow the program on the network, that question is for the person to answer: tell them to allow it on a private network only. The worker takes the host's connection on TCP port 50052 by default, the port in `-listen`, and answers the host's search on UDP port 50051.
6. **Get a model.** The host needs a model as a `.gguf` file. `sphr model` lists seven that spareheadroom can download, with their sizes and licences and whether they were run on the two test machines; `sphr model NAME` downloads one into the current folder, checks it against its SHA-256, continues a download that was cut off, and needs the file's size plus 1 GB free on the disk. One download with it has run to its end on the test machines, of the 1.06 GB file (2026-12-20). Any other `.gguf` file, such as one from [Hugging Face](https://huggingface.co/models?library=gguf), works too. Which model to use is the person's choice; tell them its file size and licence before they download it. For size, the README reports what was measured, and nothing more is known:
   - The tested pool was a Windows PC with 16 GB of RAM and a 4 GB NVIDIA card plus a MacBook with 16 GB: a 16.1 GB file (Qwen3.8-27B Q4_0) that neither could hold alone ran at 5.35 to 7.49 tokens per second pooled over the PC's 5 GHz Wi-Fi hotspot, from 2026-11-21 to 2026-12-01; 6.15 to 7.49 with the current settings.
   - A model that fits on one device is never spread across the network. Layers that fit on no graphics device run from the host's RAM, which is the slow part; a smaller file moves them onto faster devices.
   - On a Mac, spareheadroom leaves about 2 GB of memory free for the Mac itself.
   - So the file should be smaller than the memory of the whole pool: the graphics memory of every machine plus the host's free RAM. On the tested pair, a 13.1 GB file of the same model (Qwen3.8-27B UD-Q3_K_XL) also ran from 2026-11-21, and faster than the 16.1 GB one. Suggest only what fits that rule, and say which files were tested.
   - `sphr plan` shows how a model would be split, without loading it, and warns when layers fit on no device. Run it before `sphr start`.
7. **Start the pool on the host**, in the folder where the settings file should go:

   ```
   sphr init path/to/model.gguf
   ```

   `init` writes `sphr.json` and lists each machine that answered on the network, with its name, address and devices. Any machine can answer under any name.
   - A worker started with `-secret` is listed with `asks for a secret` and never added, because the secret does not cross the network. Paste the line that worker printed between the `[ ]` of `"workers"` in `sphr.json`. With one worker the file then reads:

     ```json
     {
       "model": "C:/models/model.gguf",
       "workers": [
         {"name":"macbook","addr":"192.168.1.20:50052","devices":["MTL0"],"secret":"<32 characters>"}
       ]
     }
     ```
   - For a worker without a secret, `init` asks `Add NAME at ADDRESS (DEVICES)? [y/N]`. That question is for the person: ask them whether the address is one of their machines, and answer only what they say. Anything but `y` or `yes` is no.
   - A line saying a machine `answered from` one address `but says it listens on` another is not added either. Show it to the person; paste that worker's own printed line only if they confirm the address is theirs.
   - If `init` prints a `WARNING` that more than one machine answered under the same name, show it to the person and have them check the address on that machine itself before adding it.
   - Without a terminal to ask on, `init` adds no worker; paste the lines instead. Do not use `init -yes`, which adds every machine that answered (except a name that answered from more than one address), unless the person asks for it.
   - The search is a broadcast on UDP port 50051. If Windows or macOS asks whether to allow spareheadroom on the network, the person answers: allow it on a private network only.
   - If no machine answers, a firewall is the usual reason: paste each worker's printed line instead, and do not change firewall settings without the person's go-ahead.

   The file is written with mode 0600 (readable by its owner only on a Mac or Linux). Then, on the host:

   ```
   sphr plan
   sphr start
   ```

   The first `start` sends each worker its share of the model and can take many minutes over Wi-Fi.
8. **Finish.** When `start` prints `Ready`, tell the person to open the chat page it printed (`http://127.0.0.1:9931` by default) in a browser. `sphr stop` on the host and Ctrl+C on each worker shut everything down.

The [README](README.md) explains settings, speed and limits; [docs/index.html](docs/index.html) is a visual guide to every command.
