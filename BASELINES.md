# Baselines

Model: Qwen3.8-27B, Q4_K_M, 16.8 GB (lmstudio-community build, checksum verified). 66 layers counting the output layer.

Method: `llmpool bench`, 3 runs, about 120 prompt tokens, 80 generated tokens per run, context 8192, prompt cache off. Speeds are llama-server's own timers. Thinking tokens count as generated tokens. llama.cpp build b12503.

| Setup | Generation | Prompt reading | First token | Load time | Memory | Stability |
|---|---|---|---|---|---|---|
| PC alone, GPU + RAM, normal apps open | about 0.13 tok/s | 2.5 to 3.8 tok/s | 51 s median (45 to 68) | 63 s | Server 12.0 GB in RAM, GPU 3.1 of 4 GB, Windows 0.1 GB free, page file use up 1.8 GB | 3 of 3 runs |
| PC alone, GPU + RAM, most apps closed | 0.13 tok/s median (0.12 to 0.13) | 3.0 to 3.5 tok/s | 55 s median (49 to 56) | 31 s | Server 11.2 GB in RAM, GPU 3.1 of 4 GB, Windows 0.3 GB free, page file use up 2.2 GB | 3 of 3 runs |
| Mac alone, graphics memory + RAM, on battery | 0.07 tok/s median (0.07 to 0.08) | 3.8 to 4.3 tok/s | 44 s median (40 to 45) | 43 s | Server 4.3 GB resident, swap in use up from 2.3 to 17.9 GB, 6% of memory free | 3 of 3 runs |
| Mac alone, everything on graphics memory, on battery | 0.09 tok/s (2 runs) | 4.0 to 4.5 tok/s | 43 s (1 run timed) | 30 s | Server 0.5 to 1.9 GB resident, swap in use 1.7 to 3.1 GB, 15% of memory free | 2 runs completed, not a full set of 3 |
| Mac alone, smaller quant that fits | not measured | | | | | |
| **Pooled, PC host + Mac worker over the PC's 5 GHz hotspot (llmpool as it now runs)** | **2.99 tok/s median (2.61 to 2.99)** | 31.0 to 32.3 tok/s | 5.4 s median (5.3 to 5.5) | 44 s | PC: server 9.2 GB in RAM, GPU 3.0 of 4 GB, 1.6 GB available. Mac: worker 9.2 GB, 13.1 GB wired, 11% of memory free | 3 of 3 runs |
| Pooled, same link, split tuned by hand (7 GPU / 39 Mac / 20 PC RAM) | 3.32 tok/s median (3.22 to 3.37) | 31.9 to 33.6 tok/s | 5.3 s median (5.1 to 5.4) | 51 s | PC: server 8.1 GB in RAM, GPU 3.5 of 4 GB, 1.4 GB available. Mac: 13.4 GB wired, 12% of memory free | 3 of 3 runs |
| Pooled over 2.4 GHz Wi-Fi, 1 GB spare on the Mac (the default until later on 2026-11-19) | 3.45 tok/s median (3.43 to 3.60) on a freshly started Mac; 2.08 to 2.88 in later sets | 18.6 to 21.7 tok/s | 8.6 s median (8.0 to 9.2) | 57 s; 25 min 25 s the first time | PC: server 8.3 GB in RAM, GPU 3.1 of 4 GB, 0.7 GB available. Mac: worker 11.0 GB, 14.1 GB wired, 2% of memory free | 3 of 3 runs |
| Pooled, same split, llama-server's context checkpoints left on | 3.27 tok/s median (3.01 to 3.51) | 0.82 to 0.86 tok/s | 206 s median (198 to 208) | 25 min 25 s (first load) | PC: server 7.4 GB in RAM, GPU 3.1 of 4 GB, 0.65 GB available. Mac: 14.1 GB wired, 2% of memory free | 3 of 3 runs |
| Pooled 2.0.1, Mac + PC, its own Qwen3.8 27B (Q4_0) | did not run: by its own rules the room has 10 GB of the 16.5 GB it needs | | | | Mac would lend 8 GB, PC 2 GB | attempt with all margins removed left the Mac unreachable |
| mesh-llm, Mac + PC | not measured | | | | | |

## Notes on each row

**PC alone, GPU + RAM, normal apps open** (2026-11-19). Ryzen 5 5600X, 16 GB DDR4-3600, GTX 1650 4 GB, Windows 11. Split: 5 layers on the GPU, 61 in RAM. Before loading, 5.3 GB of RAM was free and the GPU already had 1.3 GB in use by desktop apps. The model does not fit, so Windows re-reads parts of it from the SSD for every token.

The generation figure is worked out from wall-clock time: the three runs took 1,946 s in total, of which 164 s was waiting for first tokens, leaving about 1,782 s for 240 tokens. The tool printed "0.1" because it rounded to one decimal at the time; it now prints two.

After stopping the server, 11.3 GB of RAM was free, because the test had pushed other apps into the page file. So an apps-closed run would have more room, though still less than the model needs.

**PC alone, GPU + RAM, most apps closed** (2026-11-19, same machine). Before loading, 7.3 GB of RAM was free, against 5.3 GB in the first run. Other programs were still open, and the desktop still held 1.2 GB of the GPU, so the split was the same: 5 layers on the GPU, 61 in RAM.

The result is the same as the first run. The server's own timers gave 0.12, 0.13 and 0.13 tok/s. By wall clock the three runs took 2,029 s, of which 161 s was waiting for first tokens, leaving about 1,868 s for 240 tokens, which is also 0.13 tok/s. The extra 2 GB of free RAM made no measurable difference, because the model is still several GB larger than the RAM left for it.

The load time of 31 s is not comparable with the first run's 63 s: parts of the model file were probably still in the Windows file cache from the earlier run.

**Pooled over 2.4 GHz Wi-Fi, 1 GB spare on the Mac** (2026-11-19). The PC runs `llama-server` and holds the model file; the Mac runs llama.cpp's `rpc-server` and lends its graphics memory. Split: 5 layers on the PC's GTX 1650, 48 on the Mac's Metal, 13 in the PC's RAM. The PC is on 1 Gbit Ethernet; the Mac was on 2.4 GHz Wi-Fi (channel 11, 20 MHz, link rate 97 Mbit/s) and on battery (39% falling to 32%).

Against the best single machine (PC alone, 0.13 tok/s), the pool is about 26 times faster at generating. Neither machine swaps the model, because each holds only what fits.

Load time: the first load took 25 min 25 s, almost all of it sending the Mac's 10 GB share over Wi-Fi at about 8 MB/s. The Mac's worker was started with `-cache`, which keeps that data on its disk, so later loads took 56 to 58 s.

Context checkpoints: in the first set of runs the first token took about 206 s. While reading a prompt, llama-server saves snapshots of its working memory ("context checkpoints", default 32 per slot). With 48 layers on the Mac, each snapshot is pulled back over the network: the Mac sent about 250 MB to the PC for one 171-token prompt, at about 3 MB/s. With `--ctx-checkpoints 0` the first token arrives in 7 to 9 s and the prompt is read at about 20 tok/s. A check with only that flag changed (2 runs, 40 tokens: 3.66 and 4.00 tok/s, first token after 9.8 and 6.7 s) showed it is the checkpoints alone, not the prompt cache. llmpool now passes this flag whenever the pool has workers; this row was measured with that build and no extra settings.

Later the same day, Mac on mains power, same split: 2.28, 3.06 and 2.88 tok/s (median 2.88), first token after 13 to 18 s. Slower and less steady than the battery runs, so power is not what limits the pool. The Wi-Fi link had got worse in between: delay to the Mac while generating was 36 ms median, 121 ms at the 90th percentile and 572 ms at worst (45 pings), against 19 ms median when idle earlier.

With the GTX 1650's spare memory cut from 1,024 to 384 MiB (7 layers on it, 11 in the PC's RAM, 48 on the Mac): 2.88, 2.92 and 2.83 tok/s. Two fewer layers on the PC's processor made no measurable difference, so the processor is not the bottleneck either.

What crosses the network per generated token, counted on the Mac: about 53 KB in and 23 KB out, in about 76 and 20 packets. The Mac's worker used 2 to 3% of one processor core; its work is on the graphics side. The link's share of each token's time is estimated at a quarter to a third; that is an estimate from the delays above, not a measurement. The tests over a faster link, below, did not bear it out: the Mac's memory was the larger problem.

**Pooled over the PC's 5 GHz hotspot** (2026-11-19). The PC's unused Wi-Fi card (Intel AX200) ran as a Windows Mobile Hotspot and the Mac joined it: 5 GHz, channel 161, 80 MHz wide, link rate 960 Mbit/s, against 86 to 97 Mbit/s on the home 2.4 GHz network. The PC's Ethernet stayed its route to the internet. Mac on mains power throughout. Each set is 3 runs of 80 tokens.

| Split (PC GPU / Mac / PC RAM) | Generation | Mac memory free | Notes |
|---|---|---|---|
| 5 / 48 / 13 (old default) | 1.92, 2.08, 2.48 tok/s | 1% | Mac swapping hard |
| 7 / 39 / 20 | 3.22, 3.37, 3.32 tok/s | 12% | |
| 7 / 39 / 20, radio kept awake | 3.42, 3.43, 3.46 tok/s | not sampled | |
| 7 / 43 / 16, radio kept awake | 3.48, 3.70, 3.49 tok/s | 4% | |
| 5 / 38 / 23 (new default) | 2.99, 2.61, 2.99 tok/s | 11% | top row of the table |

The faster link helped prompt reading (31 to 38 tok/s, was about 20) and the first token (about 5 s, was 8.6 s). It did not help generation, because the link was not what held generation back.

The Mac's memory was. With 48 layers the Mac had 1% of memory free, 15.4 GB wired, 21.3 GB of its 22.5 GB swap file in use and a load average of 25.6; a remote login took 44 s. Metal reports about three quarters of a Mac's RAM as free whatever else is running, so leaving 1 GB of that spare leaves almost nothing for macOS and open apps. The 3.45 tok/s in the older row was measured soon after the Mac started; the same split gave 2.88 and then 2.08 as the Mac filled its swap. With 39 layers the Mac kept 12% free and logins were instant. llmpool now keeps 3,072 MiB spare on a Metal device by default instead of 1,024.

Wi-Fi power saving on the Mac: with the pool loaded but idle, pings sent every 250 ms averaged 56 ms (median 41, best 2). With the Mac sending one small packet every 10 ms they averaged 7.5 ms (median 3), and 5.6 ms during generation. Generation rose only from 3.32 to 3.43 tok/s, about the spread between runs, so this is a small effect while tokens are flowing. It was done with a shell loop for the test and is not part of llmpool.

Where the time goes: during generation the PC's `llama-server` used about 550% of its six cores, the GTX 1650 sat near 20% and disk paging was small. Comparing the splits, each layer left on the PC's processor costs roughly 10 ms per token, so the 23 such layers in the default split account for most of its 334 ms per token. That figure is an estimate from five sets, with the Mac's memory state varying between them; it was not measured directly.

Not yet tried: a smaller Q4-class file so fewer layers fall to the PC's processor, closing apps on both machines, a wired link, or the Mac as host.

**Pooled 2.0.1** (2026-11-19). [Pooled](https://github.com/Nehanth/pooled) is another project that runs one model across several devices, with its own WebGPU engine and one-link joining. Tested with its command-line tool (`@pooled/cli` 2.0.1 on Node 22) on the same two machines, for its Qwen3.8 27B (Q4_0, 15.0 GB, a different file from ours).

It did not run. What its own tool reported:

- Hosting on the Mac: "lending 8 GB (16 GB of unified memory, less 8 GB kept for the system)" and "This room is 8.5 GB short for Qwen3.8 27B". So it needs 16.5 GB of graphics memory in the room.
- PC, dry run: "Lending 2 GB of GPU memory (3.7 GB free, 1.5 GB kept free)". Room total 10 GB, 6.5 GB short.
- PC with `--gb max`: 3 GB. The Mac would then have to lend about 13.5 GB of its 16 GB.
- Its help text offers ordinary RAM only for "a MoE model's experts", so the 27B has no fallback to RAM. llmpool's pool runs because llama.cpp can leave the overflow in the PC's RAM.

One attempt was made with all margins removed (`--gb max` on the Mac). The Mac downloaded the model at about 80 MB/s and then stopped answering on the network before any result could be read. Not established: whether Pooled's load caused that. It is consistent with the Mac running out of memory, as it did earlier in the day at 15.4 GB wired.

**Targets taken from Pooled's published numbers.** Pooled's figures are its own, from its README, measured on far larger hardware (an NVIDIA GB10 with enough memory for the whole model); none were reproduced here. For the 27B it reports 10.1 to 10.8 tok/s plain and 20 to 27 tok/s with speculative decoding on one device, against 13.8 tok/s for llama.cpp on the same machine; with three emulated devices, 8.4 plain and 11.0 speculative at no added delay, 3.7 and 6.6 at 50 ms. Scaled to these machines as ratios:

| Pooled's result | As a ratio | Target here |
|---|---|---|
| Runs the 27B at all | n/a | Met: 3.0 to 3.3 tok/s here, where Pooled's planner is 6.5 GB short |
| Plain speed, 73 to 78% of llama.cpp on the same hardware | below 1 | Met by construction: the pool is llama.cpp |
| Speculative decoding across devices, 1.3 to 1.8 times its plain speed | 1.3 to 1.8 | 4.3 to 6 tok/s, from 3.3 plain. Not met: no speculative decoding yet |
| Speculative decoding on one device, about 2 to 2.5 times plain | 2 to 2.5 | 6.6 tok/s or more. Not met |
| A device joins with one link or one command | n/a | Not met: llmpool workers are started by hand with addresses in a file |

**Speculative decoding on the pool, first attempts** (2026-11-19). A small model guesses several tokens and the large model checks them in one pass. llama.cpp b12503 has this built in (`--spec-type`).

- `draft-simple` with Qwen3 1.7B as the draft model: rejected at load, "draft model vocab type must match target model". The pool then ran without speculation at 2.53 tok/s on an unfavourable split (8 GPU / 26 Mac / 32 PC RAM), and the third run failed when the connection to the Mac's worker dropped. Why the fitter gave the Mac only 26 layers in that run is not explained.
- `draft-mtp` uses a draft layer inside the main model file. Our file (lmstudio-community Q4_K_M) has none. Pooled's documentation says its Q4_0 file "includes the `nextn` draft layer". Whether llama.cpp accepts that file is untested.
- `ngram-mod` needs no extra model and helps only when the output repeats earlier text. Untested.

**Mac alone, graphics memory + RAM, on battery** (2026-11-19). MacBook Pro, Apple M5, 16 GB, macOS 26.6.2, Low Power Mode off, battery 61% falling to 40%. Driven from the PC over SSH. Split chosen by llama.cpp's fitter: 43 layers on Metal, 23 in RAM. Metal reported 12.1 GB free before loading.

The server's own timers gave 0.08, 0.07 and 0.07 tok/s (80 tokens in 974 s, 1,144 s and 1,155 s). The three runs took 3,401 s in total.

The Mac is slower alone than the PC alone. On a Mac, graphics memory and RAM are the same 16 GB, so the 43 + 23 split still asks for the whole 16.8 GB model plus the system. Swap in use grew from 2.3 GB to 17.9 GB during the test. The likely reason it is worse than the PC: the PC's overflow is model file that Windows can drop and re-read, while the Mac's overflow is graphics memory that macOS must compress and write to the SSD before reusing. That reason is an inference from the swap figures, not something measured directly.

**Mac alone, everything on graphics memory, on battery** (2026-11-19, same Mac). This split came from a bug, since fixed: macOS lists the BLAS maths library as a device with no memory, and offering it to the fitter made the fitter report that all 66 layers fit on Metal.

Two runs completed, hours apart, on the same loaded server. The first, read from the server's log, gave 0.09 tok/s (80 tokens in 834 s) with the prompt read at 4.5 tok/s. The second, timed by `llmpool bench`, gave 0.09 tok/s, the prompt at 4.0 tok/s and the first token after 43 s. A run in between was cancelled part-way. Memory was sampled only around the second run. This is not a full set of three, so treat it as an indication: forcing everything onto Metal is no better than the split.
