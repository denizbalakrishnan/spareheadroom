<h1 align="center">spareheadroom</h1>

<p align="center">
  Run one AI model across the computers you already own,<br>
  when it is too big for any one of them.
</p>

<p align="center">
  <a href="https://github.com/denizbalakrishnan/spareheadroom/actions/workflows/ci.yml"><img src="https://github.com/denizbalakrishnan/spareheadroom/actions/workflows/ci.yml/badge.svg" alt="CI status"></a>
  <img src="https://img.shields.io/badge/llama.cpp-b12774-blue" alt="Uses llama.cpp build b12774">
  <img src="https://img.shields.io/badge/runs%20on-Windows%20%7C%20Apple%20Silicon-lightgrey" alt="Runs on Windows and Apple Silicon Macs">
  <a href="LICENSE"><img src="https://img.shields.io/badge/licence-Apache--2.0-green" alt="Licence: Apache-2.0"></a>
</p>

spareheadroom lets ordinary computers, such as a Windows PC and a Mac, share the work of one AI language model that none of them has the memory to run alone, using [llama.cpp](https://github.com/ggml-org/llama.cpp) to run it.

**Alone, two 16 GB computers ran Qwen3.8-27B at 0.13 and 0.07 tokens per second. Pooled with spareheadroom, they ran it at 5.35 to 7.49 from 2026-11-21 to 2026-12-01.** A token is a piece of a word. Alone, each machine ran out of memory and kept reading the model back from disk (2026-11-19, the 16.8 GB file). Pooled over the PC's 5 GHz Wi-Fi hotspot, a 16.1 GB file of the same model made 7.25 with the current settings and 5.40 with the earlier ones, back to back on 2026-11-30, and 7.49 on 2026-12-01 with the current settings and the split held at what `sphr plan` gave; the earlier settings made 5.35 to 6.19 in seven benchmark sets from 2026-11-21 to 2026-11-30. That is one pair of machines on one link, and "alone" means a machine without the memory for this model.

![Bar charts of tokens per second: each machine alone against the pool, and the pool before and after the drafting settings of 2026-11-30](docs/img/results.svg)

## What you get

- **A model too big for any one of your machines.** Each machine holds the parts of the model that fit in its fast memory, and what is left runs from the ordinary RAM of the host, the machine you sit at.
- **One command per machine, and a normal address.** After installing and one `sphr init`, `sphr worker` starts each helper and `sphr start` starts the pool. You get a chat page in the browser and an address that speaks the OpenAI API. One limit is measured: with the test model, a request whose system message is not first got an error (2026-12-14). The `relay` setting is there for that.
- **Memory planned from what each machine really has free.** spareheadroom asks a Mac how much memory is really free, leaves it about 2 GB, and refuses to load if that memory does not come back.
- **An encrypted link.** `sphr worker -secret` encrypts the link and admits only a host that has the worker's secret. Between the test machines it cost no speed that could be measured (2026-11-30).

## How the speed was earned

| Date | Change | Before | After |
|---|---|---|---|
| 2026-11-19 | Pooling the two machines, before drafting (16.8 GB file, `sphr bench`) | 0.13, the PC alone | 2.99 |
| 2026-11-20 and 21 | Drafting: a small draft layer in the model file guesses three tokens ahead, and the full model checks them all in one trip through the pool (16.1 GB file, seeded test) | 3.64 and 3.72 | 5.60 |
| 2026-11-30 | The current settings: drafts no longer cut short when unsure, and the host processor's share of the model repacked into a faster layout (`--no-host`); same file and split (`sphr bench`) | 5.40 | 7.25 |
| 2026-11-30 | The same settings, on a code rewrite (seeded test) | 8.17 | 10.26 |
| 2026-11-30 | The same settings, on a short story (seeded test) | 4.12 | 5.40 |

Tokens per second. A seeded test repeats the same prompt with fixed random seeds, so that two settings write comparable text; `sphr bench` does not. The tests differ from row to row, so compare before and after within a row. The 2026-11-30 settings read a 1,030-token prompt more slowly: 31.0 and 30.9 tokens per second, against 36.8 and 37.7.

## What limits it now

The layers that fit on no graphics device run on the host's processor, and they set the ceiling: 13 of the model's 66 layers were there in the 7.25 run. Checking one more drafted token in a trip cost about 62 ms with 18 layers on the processor and about 28 ms with 4 (2026-11-30). The same session, with the earlier settings on both, a 13.1 GB file of the same model, a step lower in quality, left one layer there and ran at 7.20 tokens per second, where the 16.1 GB file, with 11 to 13 there, ran at 5.88 and 5.40. On 2026-12-01 no change to spareheadroom's own settings beat the spread between repeated loads of the same settings. So what would raise the ceiling is a smaller file, a graphics card that other programs are not also using, or more graphics memory. On 2026-12-12 the 13.1 GB file was at least 54% faster than the 16.1 GB file on code and 24% on prose, no worse by perplexity on one text, but picked a different most-likely token about one time in seven. The Wi-Fi link took about 3% of a typical trip and about 7% on average, so a cable could not make the pool much faster; none was tested.

## Quick start

**Visual guide:** [docs/index.html](docs/index.html) explains every part of the pictures below, every command and every setting in plain words, with a first run on a Mac and a Windows PC and how to remove spareheadroom afterwards. It is one file that makes no network requests: download it and open it in a browser.

**1. Install spareheadroom on every machine.** One of them is the host, which holds the model file and runs the pool: make it the machine with the graphics card and the most RAM, in my pair the Windows PC (a Mac as host with workers is not tested). The others are workers. On Windows, in PowerShell:

```powershell
irm https://github.com/denizbalakrishnan/spareheadroom/releases/latest/download/install.ps1 | iex
```

On an Apple Silicon Mac or Linux, in a terminal:

```sh
curl -fsSL https://github.com/denizbalakrishnan/spareheadroom/releases/latest/download/install.sh | sh
```

Each checks the release file against the release's `SHA256SUMS`, installs it for your user only without administrator rights, adds it to your PATH if needed, and runs `sphr setup`, which downloads the llama.cpp build spareheadroom is tested with. Then open a new terminal. [INSTALL.md](INSTALL.md) says what each step changes, how to upgrade and remove spareheadroom, and what the usual errors mean.

These two commands take the installers from the newest release. v0.1.1 is the first release that carries them; v0.1.0, published under the old name llmpool, has none. To do without them, [install by hand](INSTALL.md#install-by-hand) or [build from source](#build-from-source), which needs Go and git.

**Install with an AI assistant.** Paste this into one:

```
Read https://github.com/denizbalakrishnan/spareheadroom/blob/main/INSTALL.md and install spareheadroom on this computer, explaining each step before you do it.
```

A chat assistant can only walk you through the steps; a coding assistant that can use your terminal can run them for you.

**2. Check it.** On every machine, `sphr version` shows the spareheadroom version, the llama.cpp build it needs and the one it found (v0.1.0 shows only the build it needs).

**3. Start a worker on each helper machine.**

```
sphr worker -listen 0.0.0.0:50052 -cache -secret
```

Leave it running. The first start after `setup` can take more than 5 seconds on a Mac, while macOS checks the new programs. `-secret` encrypts the link and lets in only a host that has this worker's secret. The first time, the worker makes the secret and prints it in the line the host needs:

```
The link to this worker is encrypted, and only a host with its secret can use it.
`sphr init` on the host looks for this worker on the network. To add it by hand, put this in "workers" in sphr.json:
  {"name":"macbook","addr":"192.168.1.20:50052","devices":["MTL0"],"secret":"<32 characters>"}
```

Copy that line now and take it to the host yourself, typed there or on a USB stick, and treat it like a password: `sphr init` on the host finds the worker by itself, but its answer never carries the secret. Later starts print it without the secret; `-secret -show-secret` prints it again. If Windows or macOS asks whether to allow it on the network, allow it on a private network only; [INSTALL.md](INSTALL.md#for-ai-assistants) names the ports.

A worker started without `-secret` or `-allow` runs llama.cpp's `rpc-server` with no password and no encryption, open to anything that can reach its port. Leave both out only on a network you trust completely.

**4. Start the pool on the machine you sit at.** You need a model as a `.gguf` file. `sphr model` lists seven that spareheadroom can download, with their sizes and licences and whether I ran them on my two machines. This one downloads the 16.1 GB file the pooled speeds above are from, checks it against its SHA-256 and continues a download that was cut off. One download with it has run to its end, of the 1.06 GB file (see [Status](#status)):

```
sphr model qwen3.8-27b-q4
```

Pick a file smaller than the memory of the whole pool, the graphics memory of every machine plus the host's free RAM; the less of it falls to the host's RAM, the faster it runs, and `sphr plan` shows that before loading. Any other `.gguf` file, such as one from [Hugging Face](https://huggingface.co/models?library=gguf), works too. Then write the settings for the file:

```
sphr init path/to/model.gguf
```

That writes `sphr.json` and lists the machines that answered on your network:

```
These machines answered on your network:
  macbook            192.168.1.20:50052    MTL0   asks for a secret: paste the line it printed between the [ ] of "workers"
Wrote sphr.json for model.gguf.
```

The secret never crosses the network, so paste the worker's line between the `[ ]` of `"workers"` yourself:

```json
{
  "model": "C:/models/model.gguf",
  "workers": [
    {"name":"macbook","addr":"192.168.1.20:50052","devices":["MTL0"],"secret":"<32 characters>"}
  ]
}
```

For a worker started without `-secret`, `init` asks instead, one worker at a time: `Add macbook at 192.168.1.20:50052 (MTL0)? [y/N]`. Any machine on the network can answer under any name, so say `y` only to an address you know is yours. If no machine answers, a firewall on either one is the usual reason; paste the line anyway. If the pool then does not come up, `sphr doctor` says which link is broken and on which side. Then:

```
sphr start
```

This is what the test pair printed on 2026-12-12 (load A1 in [BASELINES.md](BASELINES.md)), where the worker was named `mac`, without the advice about a smaller model file and the last line, which names the log folder. A first load, which sends each worker its share, takes much longer than the 46 s here (see [Limits](#limits)):

```
Qwen3.8-27B-Q4_0.gguf: 66 layers, context 8192
  CUDA0                7 layers   (3296 MiB free, keeping 1024 MiB spare)
  mac/MTL0            43 layers   (12123 MiB free, keeping 2651 MiB spare)
  mac has 12.0 GB of memory really free; about 2 GB of it is left for that machine.
  this machine's CPU  16 layers   WARNING: these fit on no device and will run from this machine's RAM
  A smaller processing batch (-ub 128) made room for 3 more layers on the devices above. Long prompts are read a little slower.
This model file has a draft layer: speculative decoding is on.
Loading the model...
Ready after 46s
  chat page:   http://127.0.0.1:9931
  OpenAI API:  http://127.0.0.1:9931/v1
```

Open the chat page in a browser, or point an OpenAI-style program at the API address. `sphr stop` shuts everything down.

## How it works

![The host runs llama-server and keeps the layers that fit on its graphics card, the rest in its RAM; a Mac worker runs rpc-server and holds its share; you use one OpenAI-style address on the host](docs/img/overview.svg)

spareheadroom does not do the inference itself. llama.cpp does, through its RPC mode. spareheadroom is the part llama.cpp leaves out: it downloads the right llama.cpp build for each machine, works out which machine holds which layers, picks the speed settings, starts and stops everything, and refuses to start when a machine is missing.

A model is a stack of layers that run in order. The host keeps the layers that fit on its graphics card, each worker keeps the layers that fit in its graphics memory, and anything left over runs from the host's ordinary RAM. The model itself crosses the network once, when it loads. After that, only a short list of numbers crosses for each step. spareheadroom fills the host's graphics card first, then each worker in the order the settings file lists them, asking llama.cpp's own fitter how many layers each can hold. A model that fits on one device is never spread across the network.

## Commands

| Command | What it does |
|---|---|
| `sphr setup` | Downloads llama.cpp for this machine. `-backend cuda`, `vulkan` or `cpu` overrides the choice; `-force` replaces an install. `-dir FOLDER` puts llama.cpp in that folder instead of spareheadroom's own, and refuses a folder that holds other files but no llama.cpp. |
| `sphr worker` | Lends this machine to a host. `-secret` encrypts the link and admits only a host with the worker's secret; the secret is printed only when it is first made, and `-show-secret` prints it again. `-new-secret` makes a new secret in place of the old one and prints its line once; a host with the old secret is refused until its `sphr.json` has that line. If another worker holds the port, `-new-secret` changes nothing. `-allow ADDRESS` refuses every machine but that one, and the worker's own machine over its loopback address, and takes several addresses separated by commas; those machines can also ask which programs hold the worker's graphics memory, and no other machine gets an answer. At start the worker lists those programs. `-close "editor,game"`, on Windows and a Mac only, first asks every window of the programs named to close, forces none, and reports any that stay running and how much memory was freed. It refuses the program the worker runs inside when it can tell, such as the editor whose terminal started it. `-llama FOLDER` runs the llama.cpp in that folder, such as one put there with `sphr setup -dir`, instead of the one in spareheadroom's own folder. Stop it with Ctrl+C. |
| `sphr dedicate` | Takes the worker's options and writes a definition that would start that worker when the machine starts, before anyone logs in: a scheduled task on Windows, launchd on a Mac, systemd on Linux. It installs nothing and prints the commands to install and remove it yourself. It needs `-listen` with a network address, and refuses `-close`, `-new-secret`, `-show-secret`, and `-secret` before the worker has made its secret. |
| `sphr model` | Lists the model files spareheadroom can download, each with its size, its licence and whether I ran it on my two machines. With `sphr.json` in the folder it also says, by size, whether each is larger than the pool's free graphics memory, read as `plan` reads it. `sphr model NAME` downloads one into the current folder, or `-dir FOLDER`: it shows the size, licence and address first, refuses when the disk lacks the file's size plus 1 GB, waits when the site asks it to, keeps a cut-off download as a `.part` that the same command continues, and deletes a file whose SHA-256 does not match. |
| `sphr init MODEL.gguf` | Writes a starting `sphr.json` for that model. It lists the machines that answered on the network and asks about each one (default no); with no terminal to ask on, it adds none. `-yes` adds them all, trusting every answer, but skips a name that answered from more than one address. A worker with a secret, or an answer naming an address other than the one it came from, is listed but never added: paste its worker's line. |
| `sphr find` | Lists the workers on the network, as lines for `sphr.json`, each with the address its answer came from. A worker on another llama.cpp build than this spareheadroom needs is named with both builds; `sphr setup -force` on that machine replaces it. `init` says the same and still adds it. Any machine can answer under any name: add a line only if its address is one of your machines. |
| `sphr plan` | Shows how the model would be split, without loading it. If part of the model fits on no device, it says how much, and names a smaller copy of the same model in the same folder: as the faster choice when the files' metadata give the same name, size label and fine-tune, as a possibility to check when only their architecture, layer count, size label and fine-tune match. |
| `sphr start` | Starts the pool and waits until it answers. If the plan gives the workers no layers, it runs the model on this machine without them. Ctrl+C at any point stops everything it started. |
| `sphr status` | Shows what is running and how much memory it holds. `-show-key` also prints the pool's API key. |
| `sphr doctor` | Checks, without changing anything, each link the pool needs and prints one line per check: llama.cpp and its build, `sphr.json`, the model file, the pool's port, and for each worker whether it answers the network search and on which llama.cpp build, whether its TCP port takes a connection, refuses it at once (nothing listens there) or gives no answer (usually a firewall), and, with a secret, whether the encrypted handshake succeeds. Each failed line says what it usually means. On a worker, `-host ADDRESS` checks that machine's side instead: llama.cpp, that its worker answers, and whether the host's address is on its network. Whether the host gets through the worker's firewall shows only from the host. |
| `sphr bench` | Measures tokens per second and the wait for the first token. With no options it sends the prompt the dated figures used; those were made with `-n 5 -max-tokens 80`. `-prompt code` or `-prompt prose` picks another built-in prompt, `-seed N` seeds run 1 with N and each later run with the next number, and `-no-think` switches the model's thinking off. When the server sends reasoning, each run also shows the wait for the first answer token and counts reasoning apart from the answer; when it reports drafting, how many drafted tokens were accepted. The first run is labelled, since right after a load it starts cold; it stays in the median. |
| `sphr stop` | Stops everything this machine started. |
| `sphr version` | Prints the spareheadroom version and the llama.cpp build it needs, then a line on the llama.cpp in spareheadroom's folder: its build, `not installed`, or that its build was not recorded. v0.1.0 prints only the first line. |
| `sphr help` | Prints the commands with their main options, grouped by the machine each runs on. Each command's `-h` lists all its options. |

![Every command: what crosses the network, which programs start, which ports open and which files are written](docs/img/commands.svg)

## Settings

`sphr.json` sits in the folder you run spareheadroom from. Only `model` is required. [sphr.example.json](sphr.example.json) is a small complete file; this one shows every top-level key but `api_key`, which is best left out unless you want to change it:

```json
{
  "model": "C:/models/some-model-Q4_0.gguf",
  "ctx": 8192,
  "parallel": 1,
  "listen": "127.0.0.1:9931",
  "margin_mib": { "CUDA0": 1024 },
  "workers": [
    { "name": "macbook", "addr": "192.168.1.20:50052", "devices": ["MTL0"] }
  ],
  "server_args": ["--reasoning-budget", "0"],
  "relay": false,
  "llama_dir": "C:/tools/llama"
}
```

| Key | Meaning |
|---|---|
| `model` | Path to the `.gguf` file. Use forward slashes, on Windows too. |
| `ctx` | How much text the model keeps in view, in tokens. Default 8192. |
| `parallel` | Requests answered at the same time. Default 1, which gives one answer the fastest. With 4, four jobs ran at about 2 tokens per second each. |
| `listen` | Where the chat page and API are served. The default is this machine only. When it is set to an address other machines can reach, the pool asks for an API key (see `api_key`). |
| `margin_mib` | Memory to leave free on a device, by label. The host's devices are labelled by name (`CUDA0`, `MTL0`), a worker's as `worker/device` (`macbook/MTL0`). Default 1024 for a graphics card. For a Mac, spareheadroom asks the Mac how much memory is really free and leaves it about 2 GB; if the Mac cannot be asked, it keeps 3072. |
| `workers` | The helper machines, fastest first. No two may share an address, or a name; names that differ only in capitals count as the same. `"secret"` is the one a worker started with `-secret` printed; the host then reaches it through an encrypted link. `init` writes the file with mode 0600, readable by its owner only on a Mac or Linux; Windows ignores the mode, so there the folder's permissions decide. `"local": true` makes the host start and stop that worker itself, which is useful for trying spareheadroom on one machine; its `"addr"` must then be one only this machine can reach, such as `127.0.0.1:50053`, and `"threads"` sets its processor threads. |
| `server_args` | Passed to `llama-server` unchanged. `"--spec-type", "none"` turns drafting off. The memory settings `-b`, `-ub`, `-ctk`, `-ctv`, `-fa`, `-nkvo`, `--swa-full` and `--no-op-offload` are also given to the fitter, so the split counts them. What spareheadroom sets itself (`-c`, `-np`, `-m`, `--host`, `--port`, `--rpc`, `-dev`, `-fit`) is refused here: use the keys above, and `-ngl` with `-ts` to pin a split. |
| `relay` | Off by default. With `true`, llama-server listens on this machine only, on a port spareheadroom picks, and a relay inside spareheadroom takes the `listen` address in its place, so you still use one address. The relay passes every request on unchanged but chat requests to `/v1/messages`, `/v1/chat/completions` or `/chat/completions`: it refuses one over 32 MiB, and moves each system message in `messages` on the first route into the top-level `system`, and on the other two each one that is not first into the last of the opening system and developer messages, or else into a new system message. On those two a `developer` message that comes after the conversation has begun is moved the same way. A message to move that holds more than text, such as an image, leaves the whole request unchanged. Some models' chat templates refuse a system message anywhere else, and llama-server then answers with an error. Run on the PC alone with a 1.7B model under the 27B model's chat template, every request that failed for a late system message got an answer through the relay (2026-12-16, see [BASELINES.md](BASELINES.md)). On the pair with the 27B model, seven requests with a late system or developer message did too (2026-12-20). |
| `api_key` | Left out: the pool asks for an API key when `listen` is an address other machines can reach, and not when only this machine can reach it. `true`: it always asks, also on this machine only. `false`: it never asks, and anyone who can reach `listen` can use the model. The key is made once, kept in a file named `api-key` in spareheadroom's folder, readable by its owner only on a Mac or Linux, and used again at every start; spareheadroom prints it only with `sphr status -show-key`. A client sends it in the standard `Authorization: Bearer` header. A key of your own in `server_args` (`--api-key` or `--api-key-file`) replaces all of this. |
| `llama_dir` | Where llama.cpp is, if you did not use `sphr setup`. |

**A smaller attention cache.** `"-ctk", "q8_0", "-ctv", "q8_0"` in `server_args` halves the memory that holds the conversation, at no quality cost measured; `q4_0` quarters it. On the test model `q4_0` moved one layer off the host's processor: trips were 1 to 3% shorter, and perplexity on one text was 0.46% higher at 4,096 tokens (2026-12-01). `sphr plan` shows the effect without loading.

## What spareheadroom does for speed

These are chosen at `start`, from measurements on the test pair, all with Qwen3.8-27B except the mixture-of-experts item:

![How one answer is made: without drafting each trip over Wi-Fi brings one token; with drafting the host guesses three and the full model checks them in one trip](docs/img/token-trip.svg)

- **Drafting.** If the model file carries its own draft layer, llama-server guesses three tokens ahead and the full model checks them in one trip through the pool. This was the largest gain: from 3.64 and 3.72 to 5.60 tokens per second (2026-11-20 and 21). It needs about 1.3 GB more RAM on the host. It always guesses the full number, however unsure it is. When the number changes from one trip to the next, llama.cpp cannot reuse its plan for the trip, and on the pool that cost more than the extra checks: against stopping at guesses it was less than 50% sure of, prose was 7 to 28% faster and code 2 to 7%. llama.cpp cannot use the draft layer of every model that has one: when its log says so, `start` says it too and loads the model once more without drafting, after a pause of up to a minute for the machines to take their memory back.
- **Drafting further when checking is cheap.** Each guessed token is checked by every layer, and layers on the host's processor are where that costs most: about 62 ms per extra token with 18 of them there, about 28 ms with 4. So when no more than four layers are left on the host's processor, spareheadroom lets llama-server guess five tokens instead of three. With the 13 GB file that made code 27% faster and prose 6% slower; with the 16 GB file and 18 layers on the processor, prose lost 13%, so three stays there. Both were measured with the 50% cut-off spareheadroom used before. For mostly code, or other text that repeats its input, `"--spec-draft-n-max", "5"` in `server_args` drafts five everywhere: with 18 layers on the processor, code was 18% faster and prose 13% slower (2026-11-30), and a second comparison on 2026-12-01 traded code for prose the same way.
- **Batch threads.** Work on several tokens at once uses every logical processor on a Windows or Linux host. Worth 9% with drafting.
- **Repacked weights on the host's processor.** With a graphics card present, llama.cpp leaves the processor's share of the model in a layout that is slow for small batches. When drafting is on and layers are left on the host's processor, spareheadroom passes `--no-host`, which lets llama.cpp repack them. In two back-to-back comparisons each trip through the pool took 43.5 and 45.2 ms less (10 and 9%) and generation was 6 to 8% faster. Prompts are read about 18% slower, and the server keeps 2.1 to 3.8 GB more of its own memory (2026-11-30). Setting your own `--spec-type` in `server_args` leaves both drafting and this to you.
- **A smaller processing batch when it helps.** If layers are left on the host's processor, spareheadroom tries a batch of 128 and keeps it when that moves layers onto faster devices. Long prompts are then read up to 16% slower.
- **Context checkpoints off in a pool.** llama-server's snapshots of its working memory cross the network: on the test pair's 5 GHz link every prompt took about 14 s longer with them, one or eight, and generation was about 10% slower. Without them a conversation is still not read again as long as the program sends back what the model wrote. A thinking model's reasoning is the usual exception: most programs drop it from the history, and then every turn reads the whole conversation again. In a five-turn chat of about 390 tokens per turn (2026-11-30), the wait for the first word grew from 19.3 s to 63.7 s without checkpoints and stayed near 35 s with `"--ctx-checkpoints", "1"` in `server_args`, which paid from the fourth turn.
- **A Mac's share from its real free memory.** Metal reports the same free figure whatever else the Mac is running. spareheadroom asks the Mac itself, lends more when it is idle and less when it is busy, and waits for memory to come back between the steps that use it.
- **Mixture-of-experts models.** In such a model most of the file is experts, and each token reads only a few of them. llama.cpp's fitter keeps the experts of the layers that do not fit in the host's RAM, and spareheadroom passes that placement on. Qwen3.6-35B-A3B, a 16.85 GB file, ran at 16.68 tokens per second on the test PC alone (2026-11-30). Pooled with the Mac the same session it generated at 10.54 tokens per second, because each token's trip over Wi-Fi costs more than the few experts it saves reading, though it read prompts faster (77 to 101 tokens per second against 52 to 57). `plan` says so when it spreads such a model over workers; a copy of `sphr.json` with no workers runs it on the host alone.

What decides the rest is how many layers end up on the host's processor, the slowest place for them. Each one moved to a graphics device made a trip 1 to 3% shorter (2026-12-01). A smaller model file, or more free graphics memory, is what moves them.

One setting is left to you because it depends on how the pool is used. llama-server keeps finished conversations in the host's RAM so it can return to one without reading it again. When a request shares less than half its text with the one before, saving the old conversation first took 2.4 to 4.5 s here, because part of it comes back over the network. Returning to a conversation of about 950 tokens then took 21.3 s where reading it again took 43.0 s (2026-11-27). If your requests are unrelated one-offs, `"--cache-ram", "0"` in `server_args` removes the wait and frees about 0.5 GB on the host.

## The test pair

| Setup | Speed | Wait for the first word |
|---|---|---|
| Windows PC alone (Ryzen 5 5600X, 16 GB RAM, GTX 1650 4 GB) | 0.13 tokens per second | 51 s |
| MacBook Pro alone (M5, 16 GB) | 0.07 tokens per second | 44 s |
| **Both, pooled with spareheadroom over Wi-Fi, to 2026-11-30** | **5.35 to 7.25 tokens per second** | **5.3 to 6.0 s** |

The single-machine rows are from 2026-11-19, with the 16.8 GB Q4_K_M file of Qwen3.8-27B. The pooled row covers eight benchmark sets from 2026-11-21 to 2026-11-30, each the median of five runs, with the 16.1 GB Q4_0 file; the first-word wait was recorded for six. Four more sets on 2026-12-01 made 6.15 to 7.49: 7.49 at the split `sphr plan` gave that day, the other three with the split fixed at an earlier one. One pair of machines, short tests, other programs open on both. Every figure, the method and the things that went wrong are in [BASELINES.md](BASELINES.md).

On 2026-12-12 (the Q4_0 file; 3 loads with spareheadroom, 3 by hand and 2 of stock llama.cpp, one session, one pair), spareheadroom's defaults tied with the same llama.cpp arguments typed by hand while generating, and took 10 to 18 s longer to start. Against stock llama.cpp RPC at the same layer split, spareheadroom's settings were 1.63 to 1.85 times faster on the `sphr bench` prompt, 2.4 to 2.7 times on code and 12 to 33% on prose; stock read a 1,030-token prompt 38% faster by medians.

## Status

Early. The runs listed here and in [BASELINES.md](BASELINES.md) were made before the rename, when the program was called llmpool. The rename also changed the questions the machines send each other to find one another and the label each side uses to prove it knows a worker's secret, so a machine running sphr and one running llmpool do not find each other, and an encrypted link between them fails as a wrong secret would: every machine in a pool must run sphr. Under the new names the pair has run once, with no model loaded (2026-12-20): both machines set up afresh with `sphr setup`, then `find`, `init`, `doctor` from both sides and `plan`, which gave the same split as that day's load under the old name. No model has been loaded with sphr.

As of 2026-12-20:

| Run on the test machines | Not tested yet |
|---|---|
| Windows host with an NVIDIA card | `sphr start` on a Mac with other machines as workers (llama.cpp by hand that way round was slower on the 16.1 GB file, 2026-12-12) |
| Apple Silicon Mac as a worker (macOS 26), over Wi-Fi | More than two machines |
| Apple Silicon Mac on its own | Linux |
| A worker on the same PC | A wired link between machines, or a home router's Wi-Fi with the current settings: the pooled speeds above are over the PC's own hotspot |
| OpenAI-style API on Windows, with the system message first: with the test model one sent later got an error (2026-12-14) | Agent jobs beyond one task with one tool call: more tool calls, a longer conversation, Claude Code with its default tools through `relay` |
| Claude Code 2.1.332 as shipped, through spareheadroom's own `relay` on the pair with the 16.1 GB file: it did a one-tool task correctly in 138.7 s, once (2026-12-20). Without a relay it got an error on every request (2026-12-13) | |
| `relay` on the pair with the 27B model: seven requests with a system or developer message that was not first, on two routes, got an answer through it and an error without it (2026-12-20) | |
| `setup` on Windows (NVIDIA download) and on a Mac | `setup` on Linux, and its processor-only download on Windows |
| `init` and `find` on a Windows host finding a Mac worker over Wi-Fi, and the line the worker prints for the host | The worker search across a firewall |
| `-allow` between the two test machines: the pool ran through it at the same speed | `-allow` turning away a third machine on a real network (covered by a test on one machine) |
| `-secret` between the two test machines over Wi-Fi: same speed, wrong or missing secret refused with a message | |
| A Mac worker put to sleep mid-answer, once: the pool ended about 23 s later with the answer lost (2026-12-12) | |
| Two conversations taking turns on the pool, and one five-turn conversation past 2,000 tokens | |
| A mixture-of-experts model on a Windows host alone, its experts in RAM, and on the pool (slower there) | |
| A worker that stops mid-answer: `status` and `bench` say so, and `stop` then `start` recover | |
| The list of programs holding graphics memory, at a worker's start on the PC and under `plan` for the Mac (2026-12-14) | |
| `-close` on test windows only: one closed, one refused and was left; the memory freed has only been seen at zero (2026-12-14) | |
| `plan` and `start` naming the 13.1 GB file as the faster choice for the 16.1 GB one, with layer sizes read from the model file (2026-12-14). For the 16.8 GB file they named nothing, because its metadata gives the model another name; `plan` now names the 16.1 GB file there as "Possibly faster" | |
| `start` leaving out the workers for a model that fits on the host's card, and Ctrl+C during `start` stopping what it began, once each (2026-12-14) | |
| `bench`'s `-prompt`, `-seed` and `-no-think`, with its first-run and drafting lines, on one load (2026-12-14) | |
| With no model loaded, once each (2026-12-19): `doctor` with the Mac's worker down and up; the llama.cpp build a worker names, in `find`, `init` and `doctor`, with the record written by hand; `-show-secret`; `-new-secret`, refused while a worker ran on the same port, on its own address or another, and replacing the secret once it was stopped; Ctrl+C in `plan` on each machine | Two machines that really run different llama.cpp builds |
| `sphr model` on the Mac (2026-12-19): the list, and a download of the 1.7B file cut off twice and continued from where it stopped. On the PC (2026-12-20): one download of the 1.06 GB file to its end, which matched its SHA-256 | A continued download run to its end, any of the six larger files, a download that fails its check, and waiting when the site asks: the last two are covered by unit tests only |
| The two installers on the two test machines, from release files built on the PC and copied from a folder (2026-12-20): a first install, the same again, an upgrade over an older build, and a file changed after its checksum was written, which was refused with nothing installed. The Windows one-line command on the PC, fetching from the v0.1.1 release into a separate folder with the PATH step and `sphr setup` switched off (2026-12-20) | The Mac and Linux one-line command fetching from a public release. On the two machines, the installers' PATH step and the `sphr setup` they start: CI runs the PATH step in a throwaway home. PowerShell 7 on the PC |
| | `dedicate`: covered by unit tests only. A worker started this way has never been run on any system, so whether it can use the graphics card is not known |

Covered by unit tests only, and not run on the two machines: `init` asking before it adds a worker, the names `-yes` skips, two workers with one name refused, the address taken from where an answer came from, each wait before the model loads ending on Ctrl+C, tested one by one (the wait for a worker also for real, once in `start` and once in `plan`, on the PC alone, 2026-12-16), `-close` refusing the program the worker runs inside (run for real once, on the PC alone, 2026-12-19), `sphr.json` written with mode 0600, the limits on handshakes at once on a worker with `-secret`, and `start` loading the model again without drafting (run for real once, on the PC alone).

## Limits

- **llama.cpp's `rpc-server` has two known flaws, and no fix is merged.** CVE-2026-155920 (published 2026-12-18) and CVE-2026-158483 (2026-12-23) let anything that can reach a worker's `rpc-server` port read and write that program's memory, with no password. Both cover build b12774, the one spareheadroom uses, and the fixes proposed to llama.cpp were still open on 2026-12-26. With `-secret`, `rpc-server` listens on its own machine only and a machine without the secret is turned away before anything reaches it. That follows from how the link is built and has not been tested against either flaw. Start every worker that listens on a network address with `-secret`. [SECURITY.md](SECURITY.md) has the details.
- **A worker without `-secret` trusts its network.** llama.cpp's `rpc-server` has no password and its own documentation calls it fragile. With `-secret`, spareheadroom puts TLS 1.3 at both ends of the link and each side proves it knows the worker's secret over that very session, so llama.cpp only ever talks to spareheadroom on its own machine. Between the test PC and the Mac over Wi-Fi it cost no generation speed that could be measured; planning took about 1 s longer and loading about 6 s, for the handshakes. `-allow` narrows who can connect to the addresses you name and encrypts nothing; on the test pair it too cost no measurable speed. Without either, run workers only on a network you trust completely. A worker with `-secret` takes at most 32 encrypted handshakes at once, and 2 from any one address, and closes further connections straight away.
- **The API key is new.** Since this version the pool asks for an API key whenever other machines can reach `listen`, which changes the default; `"api_key": false` gives back the open pool. With `"api_key": true` on the PC alone, requests with no key or a wrong one were refused and those with the key were answered (2026-12-16); on the pair, requests with no key were refused (2026-12-20). It has not been run with a pool that other machines can reach. The key protects who can use the pool, not the traffic: the API is plain HTTP.
- **Finding workers trusts the network.** Any machine can answer `find` and `init` under any name, and a worker added from such an answer gets its share of the model and of every prompt. So `init` asks before adding each one and warns when one name answers from more than one address. `-yes` skips the questions, and skips such a name.
- **A Mac's memory is the thing to watch.** A Mac's graphics memory is its RAM, and Metal reports about three quarters of it as free whatever else is running. With 1 GB spare by that figure, a 16 GB MacBook ran out of memory and slowed the whole pool. On 2026-11-21 the test MacBook froze and restarted itself while a pool was being reloaded, after hours of tests with its memory nearly full. The cause is not established. spareheadroom now asks a Mac worker how much memory it really has, leaves it about 2 GB, waits for memory to come back before each step that uses it, and refuses to load if it does not. Eleven loads in one session on 2026-11-27, some with that check and some with the fixed margin before it, all completed, and the Mac's swap stayed near 1 GB. A `margin_mib` you set for a Mac replaces the first of those protections, so set one only on a Mac you are not using for anything else.
- **Layers left on the host's processor are the slow part.** `plan` warns when layers fit on no device. A smaller model file or more graphics memory is the fix.
- **Thinking models.** A reasoning model can spend thousands of tokens thinking before it answers. At pooled speeds that is minutes. `"--reasoning-budget", "0"` in `server_args` asks llama-server to end the thinking at once. Some models also have their own switch through `"--chat-template-kwargs"`, for example `{"enable_thinking": false}` on Qwen3; the model's card says which.
- **Drafting's memory is not planned for.** llama.cpp's fitter does not count it. The default margins covered it in our tests, and on a Mac spareheadroom allows 0.75 GB for it; a small `margin_mib` on a graphics card may not. With layers on the host's processor, drafting also brings `--no-host`, whose repacked copy of those layers took 2.1 to 3.8 GB more of the host's RAM: the test PC ran with 0.2 to 0.56 GB available (2026-11-30).
- **The first load is slow.** The host sends each worker its share of the model: 25 min 25 s for 10 GB over 2.4 GHz Wi-Fi (2026-11-19). With `-cache`, later loads read that share from the worker's own disk and took under a minute.
- **Every machine needs the same llama.cpp build.** `sphr setup` takes care of that; a hand-installed copy must match. `sphr version` shows the build spareheadroom needs and the one installed (v0.1.0 shows only the first).
- Workers are started by hand on each machine, and `bench` cannot see memory on other machines.
- **Not done yet:** signed release files, filling a worker's `-cache` before its first load, ranking workers by speed (list them fastest first), and leaving out `--no-host` on a host short of RAM: how short is too short has not been measured.
- **A worker that disappears ends the pool.** llama.cpp's RPC code ends the server as soon as a worker stops answering: on the test pair, within 3 s, with the answer in progress cut off. spareheadroom does not plan again without that worker. `sphr status` and `sphr bench` say what happened and what to do: start the worker again, then `sphr stop` and `sphr start`. A sleeping worker is not noticed: an idle pool did not notice a sleeping Mac for 6 min 41 s, and `status` kept saying it was ready (2026-12-01). On 2026-12-12 a Mac worker was put to sleep mid-answer, once: the pool stalled for about 23 s while `status` still said ready, then ended with the answer lost, and the worker stayed stuck holding its share of the model until it was stopped by hand.

## Where spareheadroom keeps its files

| What | Where |
|---|---|
| llama.cpp, the logs and the pool's state, the pool's `api-key`, and a worker's `worker-secret` | spareheadroom's folder: `%LOCALAPPDATA%\spareheadroom` on Windows, `~/Library/Caches/spareheadroom` on a Mac, `~/.cache/spareheadroom` on Linux |
| A worker's copy of its share of the model, with `-cache` | llama.cpp's own cache folder, `~/Library/Caches/llama.cpp/rpc` on a Mac; the `LLAMA_CACHE` setting moves it. It keeps every model's share: 10 GB for the 16.8 GB file on the test Mac (2026-11-19). |
| Settings | `sphr.json`, where you ran `init`, written with mode 0600 (owner only, on a Mac or Linux) |

On a Mac or Linux, spareheadroom finds its folder through `HOME` (or `XDG_CACHE_HOME` on Linux); on an account with neither it refuses to run rather than use the shared temp folder.

The installers put the program in `%LOCALAPPDATA%\spareheadroom\bin` on Windows and `~/.local/bin` on a Mac or Linux. To remove spareheadroom, stop it, then delete these folders, `sphr.json` and the `sphr` program, and take its folder off your PATH: [INSTALL.md](INSTALL.md#removing-everything) has the steps.

## Build from source

Needs [Go](https://go.dev/dl/) 1.27 or newer. Nothing else: spareheadroom uses only Go's standard library.

```
git clone https://github.com/denizbalakrishnan/spareheadroom
cd spareheadroom
go build -o sphr .
```

That leaves the program, `sphr`, in that folder (on Windows, give `-o sphr.exe` instead); then run `sphr setup` with it, as the installers do. `go test ./...` runs the tests.

## Licence

spareheadroom is [Apache-2.0](LICENSE). It is built with Go (BSD-3-Clause), and `sphr setup` downloads llama.cpp (MIT) without spareheadroom bundling it; [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) has the details.

To report a security problem, see [SECURITY.md](SECURITY.md). To contribute, see [CONTRIBUTING.md](CONTRIBUTING.md).
