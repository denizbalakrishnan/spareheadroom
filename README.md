<h1 align="center">llmpool</h1>

<p align="center">
  Run one AI model across the computers you already own,<br>
  when it is too big for any one of them.
</p>

<p align="center">
  <a href="https://github.com/denizbalakrishnan/llmpool/actions/workflows/ci.yml"><img src="https://github.com/denizbalakrishnan/llmpool/actions/workflows/ci.yml/badge.svg" alt="CI status"></a>
  <img src="https://img.shields.io/badge/llama.cpp-b12774-blue" alt="Uses llama.cpp build b12774">
  <img src="https://img.shields.io/badge/runs%20on-Windows%20%7C%20Apple%20Silicon-lightgrey" alt="Runs on Windows and Apple Silicon Macs">
  <a href="LICENSE"><img src="https://img.shields.io/badge/licence-Apache--2.0-green" alt="Licence: Apache-2.0"></a>
</p>

llmpool joins ordinary computers, Macs and Windows PCs together, into one machine for a large language model. You start it with one command and use it like any local model: a chat page in the browser, or an address that works with any program that speaks the OpenAI API.

It does not do the inference itself. [llama.cpp](https://github.com/ggml-org/llama.cpp) does, through its RPC mode. llmpool is the part llama.cpp leaves out: it downloads the right llama.cpp build for each machine, works out which machine holds which layers, picks the speed settings, starts and stops everything, and refuses to start when a machine is missing.

## What it did on two 16 GB machines

One model, Qwen3.8-27B at Q4 quality, a 16 GB file. Neither machine can hold it alone.

| Setup | Speed | Wait for the first word |
|---|---|---|
| Windows PC alone (Ryzen 5 5600X, 16 GB RAM, GTX 1650 4 GB) | 0.13 tokens per second | 51 s |
| MacBook Pro alone (M5, 16 GB) | 0.07 tokens per second | 44 s |
| **Both, pooled with llmpool over Wi-Fi** | **about 6 tokens per second** | **5.5 s** |

The pooled figure is the middle of four benchmark sets on two days, which ranged from 5.4 to 6.2. That is one pair of machines and short tests, with other programs open on both. The single-machine rows used a slightly larger file of the same model. Every figure, the method and the things that went wrong are in [BASELINES.md](BASELINES.md).

## How it works

```mermaid
flowchart LR
    you["Chat page, or any program<br>that speaks the OpenAI API"]
    subgraph host["Host: the computer you sit at"]
        server["llama-server<br>holds the model file and<br>the layers that fit here"]
    end
    subgraph worker["Worker: each helper computer"]
        rpc["rpc-server<br>holds the layers<br>that fit there"]
    end
    you -->|questions and answers| server
    server <-->|a short list of numbers per token| rpc
```

A model is a stack of layers that run in order. The host keeps the layers that fit on its graphics card, each worker keeps the layers that fit in its graphics memory, and anything left over runs from the host's ordinary RAM. The model itself crosses the network once, when it loads. After that, only a short list of numbers crosses for each step.

llmpool ranks the devices: the host's own graphics card first, then each worker's in the order the settings file lists them. It adds devices one at a time until the whole model fits and asks llama.cpp's own fitter how many layers each can hold. A model that fits on one device is never spread across the network.

## Quick start

**1. Put llmpool on every machine.** Each [release](https://github.com/denizbalakrishnan/llmpool/releases) carries one file per system: Windows, Apple Silicon Mac and Linux. Rename it to `llmpool` (`llmpool.exe` on Windows); on a Mac or Linux also run `chmod +x llmpool`. Until the first release is published, [build it from source](#build-from-source), which is one command.

**2. Let it fetch llama.cpp.** On every machine:

```
llmpool setup
```

This downloads the llama.cpp build llmpool is tested with and checks it against published checksums. The download is 16 MB on a Mac, 24 MB for a PC without a graphics card and about 715 MB for a Windows PC with an NVIDIA card.

**3. Start a worker on each helper machine.**

```
llmpool worker -listen 0.0.0.0:50052 -cache
```

Leave it running. The host looks for it on your network in the next step. The first start after `setup` can take ten seconds or more on a Mac, while macOS checks the new programs. It also prints a line for adding it by hand:

```
`llmpool init` on the host looks for this worker on the network. To add it by hand, put this in "workers" in llmpool.json:
  {"name":"macbook","addr":"192.168.1.20:50052","devices":["MTL0"]}
```

On its own a worker has no password, so do this only on a network you trust, such as your home network. Adding `-secret` encrypts the link and lets in only a host that has the worker's secret: the line it prints then ends with `"secret":"..."`. The host cannot learn the secret over the network, so for such a worker paste that line into `llmpool.json` instead of relying on `init`. Adding `-allow` with the host's address, for example `-allow 192.168.1.10`, makes the worker refuse every other machine.

**4. Start the pool on the machine you sit at.** You need a model as a `.gguf` file, which is how models are shared on [Hugging Face](https://huggingface.co/models?library=gguf).

```
llmpool init path/to/model.gguf
```

That writes `llmpool.json` and adds the workers it finds on your network, listing them so you can check they are yours. If it finds none, a firewall on either machine is the usual reason: paste each worker's line between the `[ ]` of `"workers"` instead. Then:

```
llmpool start
```

This is what the test pair printed on 2026-11-27, without the advice about a smaller model file and the last line, which names the log folder:

```
Qwen3.8-27B-Q4_0.gguf: 66 layers, context 8192
  CUDA0                7 layers   (3296 MiB free, keeping 1024 MiB spare)
  mac/MTL0            43 layers   (12123 MiB free, keeping 2651 MiB spare)
  mac has 12.0 GB of memory really free; about 2 GB of it is left for that machine.
  this machine's CPU  16 layers   WARNING: these fit on no device and will run from this machine's RAM
  A smaller processing batch (-ub 128) made room for 3 more layers on the devices above. Long prompts are read a little slower.
This model file has a draft layer: speculative decoding is on.
Loading the model...
Ready after 48s
  chat page:   http://127.0.0.1:9931
  OpenAI API:  http://127.0.0.1:9931/v1
```

Open the chat page in a browser, or point any OpenAI-style program at the API address. `llmpool stop` shuts everything down.

## Commands

| Command | What it does |
|---|---|
| `llmpool setup` | Downloads llama.cpp for this machine. `-backend cuda`, `vulkan` or `cpu` overrides the choice; `-force` replaces an install. |
| `llmpool worker` | Lends this machine to a host. `-secret` encrypts the link and admits only a host with the worker's secret. `-allow ADDRESS` refuses every machine but that one. Stop it with Ctrl+C. |
| `llmpool init MODEL.gguf` | Writes a starting `llmpool.json` for that model, with the workers found on the network. |
| `llmpool find` | Lists the workers on the network, as lines for `llmpool.json`. |
| `llmpool plan` | Shows how the model would be split, without loading it. If part of the model fits on no device, it says how much. |
| `llmpool start` | Starts the pool and waits until it answers. |
| `llmpool status` | Shows what is running and how much memory it holds. |
| `llmpool bench` | Measures tokens per second and the wait for the first token. |
| `llmpool stop` | Stops everything this machine started. |

## Settings

`llmpool.json` sits in the folder you run llmpool from. Only `model` is required. [llmpool.example.json](llmpool.example.json) is a small complete file; this one shows every key:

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
  "llama_dir": "C:/tools/llama"
}
```

| Key | Meaning |
|---|---|
| `model` | Path to the `.gguf` file. Use forward slashes, on Windows too. |
| `ctx` | How much text the model keeps in view, in tokens. Default 8192. |
| `parallel` | Requests answered at the same time. Default 1, which gives one answer the fastest. With 4, four jobs ran at about 2 tokens per second each. |
| `listen` | Where the chat page and API are served. The default is this machine only. |
| `margin_mib` | Memory to leave free on a device, by label. The host's devices are labelled by name (`CUDA0`, `MTL0`), a worker's as `worker/device` (`macbook/MTL0`). Default 1024 for a graphics card. For a Mac, llmpool asks the Mac how much memory is really free and leaves it about 2 GB; if the Mac cannot be asked, it keeps 3072. |
| `workers` | The helper machines, fastest first. `"secret"` is the one a worker started with `-secret` printed; the host then reaches it through an encrypted link. `"local": true` makes the host start and stop that worker itself, which is useful for trying llmpool on one machine. |
| `server_args` | Passed to `llama-server` unchanged. `"--spec-type", "none"` turns drafting off. `-ub`, `-ctk` and `-ctv` are also given to the fitter, so the split counts the memory they free. |
| `llama_dir` | Where llama.cpp is, if you did not use `llmpool setup`. |

## What llmpool does for speed

These are chosen at `start`, from measurements on the test pair:

- **Drafting.** If the model file carries its own draft layer, llama-server guesses up to three tokens ahead and the full model checks them in one trip through the pool. This was the largest gain: 3.6 to 5.6 tokens per second. It needs about 1.3 GB more RAM on the host.
- **Batch threads.** Work on several tokens at once uses every logical processor on the host. Worth 9% with drafting.
- **A smaller processing batch when it helps.** If layers are left on the host's processor, llmpool tries a batch of 128 and keeps it when that moves layers onto faster devices. Long prompts are then read up to 16% slower.
- **Context checkpoints off in a pool.** llama-server's snapshots of its working memory would cross the network on every prompt: minutes on slow Wi-Fi. On a fast link, `"--ctx-checkpoints", "8"` in `server_args` is worth it once conversations pass roughly 300 tokens.
- **A Mac's share from its real free memory.** Metal reports the same free figure whatever else the Mac is running. llmpool asks the Mac itself, lends more when it is idle and less when it is busy, and waits for memory to come back between the steps that use it.
- **Mixture-of-experts models.** In such a model most of the file is experts, and each token reads only a few of them. llama.cpp's fitter keeps the experts of the layers that do not fit in the host's RAM, and llmpool passes that placement on. Qwen3.6-35B-A3B, a 16.9 GB file, ran at about 16.5 tokens per second on the test PC alone. With `"margin_mib": { "CUDA0": 400 }` it ran at 21, with the 4 GB card almost full.

What decides the rest is how many layers end up on the host's processor, the slowest place for them. Each one moved to a graphics device was worth about 4%. A smaller model file, or more free graphics memory, is what moves them.

One setting is left to you because it depends on how the pool is used. llama-server keeps finished conversations in the host's RAM so it can return to one without reading it again. When a request shares less than half its text with the one before, saving the old conversation first took 2.4 to 4.5 s here, because part of it comes back over the network. Returning to a 1,000-token conversation then took 21 s where reading it again took 43 s. If your requests are unrelated one-offs, `"--cache-ram", "0"` in `server_args` removes the wait and frees about 0.5 GB on the host.

## Status

Early. As of 2026-11-29:

| Works and is tested | Not tested yet |
|---|---|
| Windows host with an NVIDIA card | A Mac as the host with other machines as workers |
| Apple Silicon Mac as a worker (macOS 26), over Wi-Fi | More than two machines |
| Apple Silicon Mac on its own | Linux |
| A worker on the same PC | A wired link between machines |
| Chat page and OpenAI-style API on Windows | Long conversations and agent jobs on the pool |
| `setup` on Windows (processor-only and NVIDIA downloads) and on a Mac | `setup` on Linux |
| `init` and `find` on a Windows host finding a Mac worker over Wi-Fi, and the line the worker prints for the host | The worker search across a firewall |
| `-allow` between the two test machines: the pool ran through it at the same speed | `-allow` turning away a third machine on a real network (covered by a test on one machine) |
| Two conversations taking turns on the pool | A mixture-of-experts model on the pool |
| A mixture-of-experts model on a Windows host alone, its experts in RAM | `-secret` between two machines, over Wi-Fi, and on a Mac |
| `-secret` between a host and a worker on the same PC: same speed, wrong or missing secret refused | |

## Limits

- **A worker without `-secret` trusts its network.** llama.cpp's `rpc-server` has no password and its own documentation calls it fragile. With `-secret`, llmpool puts TLS 1.3 at both ends of the link and each side proves it knows the worker's secret over that very session, so llama.cpp only ever talks to llmpool on its own machine. That has been run on one PC, where it cost no speed that could be measured; it has not yet crossed a real network. `-allow` narrows who can connect to the addresses you name and encrypts nothing; on the test pair it too cost no measurable speed. Without either, run workers only on a network you trust.
- **A Mac's memory is the thing to watch.** A Mac's graphics memory is its RAM, and Metal reports about three quarters of it as free whatever else is running. With 1 GB spare by that figure, a 16 GB MacBook ran out of memory and slowed the whole pool. On 2026-11-21 the test MacBook froze and restarted itself while a pool was being reloaded, after hours of tests with its memory nearly full. The cause is not established. llmpool now asks a Mac worker how much memory it really has, leaves it about 2 GB, waits for memory to come back before each step that uses it, and refuses to load if it does not. Eleven loads in a row ran that way on 2026-11-27 without trouble. A `margin_mib` you set for a Mac replaces the first of those protections, so set one only on a Mac you are not using for anything else.
- **Layers left on the host's processor are the slow part.** `plan` warns when layers fit on no device. A smaller model file or more graphics memory is the fix.
- **Thinking models.** A reasoning model can spend thousands of tokens thinking before it answers. At pooled speeds that is minutes. Limit it with `server_args`.
- **Drafting's memory is not planned for.** llama.cpp's fitter does not count it. The default margins covered it in our tests, and on a Mac llmpool allows 0.75 GB for it; a small `margin_mib` on a graphics card may not.
- **The first load is slow.** The host sends each worker its share of the model: 25 minutes for 10 GB over slow Wi-Fi. With `-cache`, later loads read that share from the worker's own disk and took under a minute.
- **Every machine needs the same llama.cpp build.** `llmpool setup` takes care of that; a hand-installed copy must match (`llmpool version` shows the build).
- Workers are started by hand on each machine, and `bench` cannot see memory on other machines.
- **A worker that disappears is not handled.** llama.cpp's RPC code ends the server when a worker's connection breaks, and llmpool neither notices nor plans again without that worker; `llmpool status` then shows the server as not running. A worker that goes to sleep has not been tested.

## Build from source

Needs [Go](https://go.dev/dl/) 1.27 or newer. Nothing else: llmpool uses only Go's standard library.

```
git clone https://github.com/denizbalakrishnan/llmpool
cd llmpool
go build .
```

`go test ./...` runs the tests in about a second.

## Licence

[Apache-2.0](LICENSE).
