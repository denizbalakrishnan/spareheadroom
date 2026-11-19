# llmpool

Run one AI model across several ordinary computers, including a mix of Macs and Windows PCs, when it is too big for any one of them.

llmpool does not do the inference itself. [llama.cpp](https://github.com/ggml-org/llama.cpp) does, through its RPC mode. llmpool is the part llama.cpp leaves out: it works out which machine holds which layers, starts and stops everything with one command, and refuses to start when a machine is missing.

## Status

Early. Honest state as of 2026-11-19:

| Works and is tested | Not tested yet |
|---|---|
| Windows host with an NVIDIA GPU | A Mac as the host with other machines as workers |
| Apple Silicon Mac as a worker (macOS 26, Metal), over Wi-Fi | More than two machines |
| Apple Silicon Mac on its own: `start`, `stop`, `status`, `bench` | Starting a remote worker from the host |
| A worker on the same PC over loopback | A wired link between machines |
| `start`, `stop`, `status`, `plan`, `bench`, `worker` on Windows | Linux |
| Chat page and OpenAI-style API on Windows | Long conversations and agent jobs on the pool |

Pooled result so far: a 16.8 GB model (Qwen3.8-27B, Q4_K_M) across a 16 GB PC and a 16 GB MacBook runs at about 3 tokens per second (2.99 with default settings, 3.3 with the split tuned by hand), against 0.13 on the PC alone and 0.07 on the Mac alone. One model, one pair of machines, short tests. Details and method are in [BASELINES.md](BASELINES.md).

## How it works

A model is a stack of layers that run in order. Each machine holds a slice of the stack. For every token, only a small list of numbers crosses the network; the model itself moves once, at load time.

llmpool ranks the devices: the host's own GPU first, then each worker's devices in the order the config lists them. It then adds devices one at a time until the whole model fits, and asks llama.cpp's own fitter how many layers each can hold. A model that fits on one device is never spread across the network.

## Use

You need a llama.cpp release unpacked on every machine (the folder with `llama-server` and `ggml-rpc-server`), and a `.gguf` model on the host.

On each helper machine:

```
llmpool worker -llama /path/to/llama -listen 192.168.1.20:50052 -devices CUDA0,CPU
```

On the machine you sit at, write `llmpool.json` (below), then:

```
llmpool plan      # show the split, load nothing
llmpool start     # start and wait until it answers
llmpool bench     # tokens per second, time to first token, memory
llmpool stop
```

`start` prints two addresses. The chat page opens in a browser. The API address works with anything that speaks the OpenAI API.

## Config

```json
{
  "llama_dir": "C:/tools/llama",
  "model": "C:/models/some-model-Q4_K_M.gguf",
  "listen": "127.0.0.1:9931",
  "ctx": 8192,
  "margin_mib": { "CUDA0": 1024 },
  "workers": [
    { "name": "pc", "addr": "192.168.1.20:50052", "devices": ["CUDA0", "CPU"] }
  ],
  "server_args": ["--reasoning-budget", "0"]
}
```

- `margin_mib`: memory to leave free on a device, by label. Host devices are labelled by name (`CUDA0`, `MTL0`); worker devices as `worker/device` (`pc/CPU`). Default 1024, or 3072 for a Mac's Metal device.
- `workers[].devices`: must match what that worker lends, fastest first.
- `workers[].local`: `true` makes the host start and stop that worker itself. Useful for testing on one machine.
- `server_args`: passed to `llama-server` unchanged.

The `llmpool.json` in this folder is a one-PC loopback test. Its large `CUDA0` margin exists only to force a small test model to split.

## Limits

- **No security on workers.** llama.cpp's `rpc-server` has no password and its own documentation calls it fragile. Run workers only on a network you trust.
- **Thinking models.** A reasoning model can spend thousands of tokens thinking before it answers. At pooled speeds that is minutes. Limit it with `server_args`.
- **A Mac's graphics memory is its RAM.** llama.cpp's fitter treats them as two pools. For a model larger than the Mac's memory it fills the graphics side and puts the rest "in RAM", which is the same memory, so the Mac swaps heavily. Give a Mac only what fits; let other machines hold the rest. Metal also reports about three quarters of the Mac's RAM as free whatever else is running, so llmpool keeps 3 GB of it spare by default. With 1 GB spare, a 16 GB MacBook worker ran out of memory and slowed the whole pool.
- **Layers left on the host's processor are the slow part.** In our tests each layer that ran from the PC's RAM cost roughly 10 ms per token. `plan` warns when layers fit on no device; a smaller model file or more graphics memory is the fix.
- **Context checkpoints are off in a pool.** llama-server normally saves snapshots of its working memory while reading a prompt. With layers on another machine each snapshot crosses the network, which cost minutes per prompt on Wi-Fi. llmpool passes `--ctx-checkpoints 0` when there are workers. Put `"--ctx-checkpoints", "32"` in `server_args` to get them back.
- **The first load is slow.** The host sends each worker its share of the model. Start workers with `-cache` and later loads read that share from the worker's own disk.
- Remote workers are started by hand.
- Memory on other machines is not measured by `bench`.

## Build

```
go test ./...
go build -o llmpool.exe .
GOOS=darwin GOARCH=arm64 go build -o llmpool-macos-arm64 .
```

No dependencies beyond the Go standard library.
