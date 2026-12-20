# Baselines

The program was called llmpool until 2026-12-20, when commit 50e33fa renamed the project to spareheadroom: the program is `sphr`, its settings file `sphr.json`, its folder `spareheadroom` and its secret variable `SPHR_SECRET`. Every run below was made under the old names and keeps them, so `llmpool` in a command here is today's `sphr`, and `llmpool.json` is `sphr.json`. The runs on the pair under the new names so far loaded no model: the entries of 2026-12-20 headed "The first run under the new names" and "The two installers on the pair".

Commit ids in this file were renumbered on 2026-12-20, when the repository's history was cleaned. A build named here by an id was made from the commit that now carries that id, and at the time it printed the id the commit had then. Two version strings are left as the programs printed them: dev-127422f, which is commit 0ee40e7 today, and v0.1.1-bf97f7b, which is 59fe62a. 776f628 names a build from a branch that is not in the repository.

Model: Qwen3.8-27B, Q4_K_M, 16.8 GB (lmstudio-community build, checksum verified) unless a row names another file. 66 layers counting the output layer. Rows from 2026-11-21 use two files from `unsloth/Qwen3.8-27B-GGUF`, checksums verified: `Qwen3.8-27B-Q4_0.gguf` (16.1 GB) and `Qwen3.8-27B-UD-Q3_K_XL.gguf` (13.1 GB, a step below Q4 in quality).

Method: `llmpool bench`, 3 runs unless a row says 5, about 120 prompt tokens (171 as llama-server counts them), 80 generated tokens per run, context 8192, prompt cache off. Speeds are llama-server's own timers. Thinking tokens count as generated tokens. llama.cpp build b12503, or b12774 (released as v1.1.0) in rows dated 2026-11-27. Splits are written as layers on the PC's graphics card / on the Mac / in the PC's RAM.

| Setup | Generation | Prompt reading | First token | Load time | Memory | Stability |
|---|---|---|---|---|---|---|
| PC alone, GPU + RAM, normal apps open | about 0.13 tok/s | 2.5 to 3.8 tok/s | 51 s median (45 to 68) | 63 s | Server 12.0 GB in RAM, GPU 3.1 of 4 GB, Windows 0.1 GB free, page file use up 1.8 GB | 3 of 3 runs |
| PC alone, GPU + RAM, most apps closed | 0.13 tok/s median (0.12 to 0.13) | 3.0 to 3.5 tok/s | 55 s median (49 to 56) | 31 s | Server 11.2 GB in RAM, GPU 3.1 of 4 GB, Windows 0.3 GB free, page file use up 2.2 GB | 3 of 3 runs |
| Mac alone, graphics memory + RAM, on battery | 0.07 tok/s median (0.07 to 0.08) | 3.8 to 4.3 tok/s | 44 s median (40 to 45) | 43 s | Server 4.3 GB resident, swap in use up from 2.3 to 17.9 GB, 6% of memory free | 3 of 3 runs |
| Mac alone, everything on graphics memory, on battery | 0.09 tok/s (2 runs) | 4.0 to 4.5 tok/s | 43 s (1 run timed) | 30 s | Server 0.5 to 1.9 GB resident, swap in use 1.7 to 3.1 GB, 15% of memory free | 2 runs completed, not a full set of 3 |
| Mac alone, smaller quant that fits | not measured | | | | | |
| **Pooled, Q4_0 file (16.1 GB), llmpool's defaults as of 2026-11-21: drafting on, 7 GPU / 41 Mac / 18 PC RAM** | **6.19 tok/s median (5.65 to 6.55), 5 runs** | 29.0 to 31.6 tok/s | 5.5 s median (5.4 to 5.9) | 40 s | PC: server 8.9 GB in RAM, GPU 3.4 of 4 GB (all programs), 0.2 GB available. Mac: 9% of memory free | 5 of 5 runs |
| Pooled, Q4_0 file, llmpool's defaults as of 2026-11-27: llama.cpp b12774, the Mac's share taken from its real free memory (7 / 43 / 16, then 7 / 42 / 17) | 5.56 tok/s median (4.89 to 6.17) and 5.35 (5.07 to 5.76), 5 runs each | 30.7 to 33.8 tok/s | 5.3 s and 5.4 s median | 48 s | PC: server 10.3 GB in RAM, GPU 3.4 of 4 GB (all programs), 0.2 GB available. Mac: 10 to 14% of memory free | 10 of 10 runs |
| Pooled, same day and build, the 2026-11-21 defaults (fixed 3 GB spare on the Mac, 7 / 41 / 18) | 6.04 tok/s median (4.65 to 6.27), 5 runs | 29.3 to 31.9 tok/s | 5.6 s median | 46 s | Mac: 13 to 15% of memory free in the seeded runs on this split | 5 of 5 runs |
| Pooled, Q4_0 file, llmpool's defaults as of 2026-11-30 (commit e51371d, before that day's changes; 7 / 43 / 16) | 5.41 tok/s median (4.95 to 5.78), 5 runs | 25.2 to 31.6 tok/s | 5.9 s median (5.4 to 6.8) | 64 s | PC: server 9.3 GB in RAM, GPU 3.5 of 4 GB (all programs), 0.85 GB available. Mac: on mains, 17% free, swap 2.6 GB | 5 of 5 runs |
| Pooled, Q4_0 file, llmpool's defaults after the 2026-11-30 changes (`--no-host`, no draft gate; 7 / 46 / 13) | 7.25 tok/s median (5.69 to 7.51), 5 runs. The old defaults on the same split, next load: 5.40 (5.16 to 5.93) | 25.3 to 28.9 tok/s | 6.0 s median (5.9 to 6.9) | 68 s | PC: server 9.9 GB in RAM (7.7 GB private), GPU 3.5 of 4 GB (all programs), 0.56 GB available. Mac: on mains, 14% free | 5 of 5 runs |
| Pooled, Qwen3.6-35B-A3B UD-Q3_K_XL (16.8 GB, mixture of experts), llmpool's defaults: 14 layers on the card, 27 on the Mac, the experts of 11 in the PC's RAM | 10.54 tok/s median (9.68 to 11.84), 5 runs after one warm-up | 77 to 101 tok/s | 1.4 s median | 252 s the first time, sending the Mac its share | PC: server 10.3 GB, GPU 2.9 GB, 0.2 GB available. Mac: on mains, 19% free | 5 of 5 runs |
| The same model on the PC alone, in the same session (30 on the card, 11 in RAM, the experts of 28 in RAM) | 16.68 tok/s median (15.58 to 17.04), 5 runs after one warm-up | 52 to 57 tok/s | 2.3 s median | 10 s (file cached) | Server 10.5 GB, GPU 3.2 GB | 5 of 5 runs |
| Pooled, Q4_0 file, 1 GB less kept spare on the Mac (7 / 45 / 14) | 6.45 tok/s median (6.03 to 6.80), 5 runs; 7.06 in the seeded test | 33.3 to 36.0 tok/s | 4.8 s median | 35 s | PC: server 10.4 GB in RAM, GPU 3.4 of 4 GB, 0.3 GB available. Mac: 4% of memory free | 5 of 5 runs |
| Pooled, Q3_K_XL file (13.1 GB, lower quality), llmpool's defaults (8 / 50 / 8) | 6.87 tok/s median (6.16 to 7.34), 5 runs | 39.4 to 46.3 tok/s | 3.7 s median | 37 s | PC: server 9.6 GB in RAM, GPU 3.5 of 4 GB, 0.35 GB available. Mac: 9% of memory free | 5 of 5 runs |
| Pooled, Q3_K_XL file, 1 GB less kept spare on the Mac (8 / 56 / 2) | 10.02 tok/s median (9.58 to 10.64), 5 runs | 51.8 to 65.1 tok/s | 2.6 s median | 41 s | PC: server 10.3 GB in RAM, GPU 3.5 of 4 GB, 0.4 GB available. Mac: 4% of memory free | 5 of 5 runs |
| Pooled, four requests at once, drafting off (`"parallel": 4`) | 8.10 tok/s in total on the Q4_0 file (about 2.0 each); 9.19 in total on Q3_K_XL (about 2.3 each). Seeded test, 2 rounds of 4 x 120 tokens | | 10 to 12 s for all four | | Mac: 7% free (Q4_0), 13% (Q3_K_XL) | 2 of 2 rounds |
| Pooled, Q4_K_M file, no drafting, over the PC's 5 GHz hotspot (llmpool as it ran on 2026-11-19) | 2.99 tok/s median (2.61 to 2.99) | 31.0 to 32.3 tok/s | 5.4 s median (5.3 to 5.5) | 44 s | PC: server 9.2 GB in RAM, GPU 3.0 of 4 GB, 1.6 GB available. Mac: worker 9.2 GB, 13.1 GB wired, 11% of memory free | 3 of 3 runs |
| Pooled, same link, split tuned by hand (7 GPU / 39 Mac / 20 PC RAM) | 3.32 tok/s median (3.22 to 3.37) | 31.9 to 33.6 tok/s | 5.3 s median (5.1 to 5.4) | 51 s | PC: server 8.1 GB in RAM, GPU 3.5 of 4 GB, 1.4 GB available. Mac: 13.4 GB wired, 12% of memory free | 3 of 3 runs |
| Pooled over 2.4 GHz Wi-Fi, 1 GB spare on the Mac (the default until later on 2026-11-19) | 3.45 tok/s median (3.43 to 3.60) on a freshly started Mac; 2.08 to 2.88 in later sets | 18.6 to 21.7 tok/s | 8.6 s median (8.0 to 9.2) | 57 s; 25 min 25 s the first time | PC: server 8.3 GB in RAM, GPU 3.1 of 4 GB, 0.7 GB available. Mac: worker 11.0 GB, 14.1 GB wired, 2% of memory free | 3 of 3 runs |
| Pooled, same split, llama-server's context checkpoints left on | 3.27 tok/s median (3.01 to 3.51) | 0.82 to 0.86 tok/s | 206 s median (198 to 208) | 25 min 25 s (first load) | PC: server 7.4 GB in RAM, GPU 3.1 of 4 GB, 0.65 GB available. Mac: 14.1 GB wired, 2% of memory free | 3 of 3 runs |
| Pooled 2.0.1, Mac + PC, its own Qwen3.8 27B (Q4_0) | did not run: by its own rules the room has 10 GB of the 16.5 GB it needs | | | | Mac would lend 8 GB, PC 2 GB | not run; an attempt with all margins removed was cut short when the Mac went to sleep |
| mesh-llm, Mac + PC | not run: its documentation says each machine's share is sized on graphics memory alone, which leaves this pair short, as with Pooled | | | | | read from its docs on 2026-11-21, not tried |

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

One attempt was started with all margins removed (`--gb max` on the Mac). It never got as far as loading: the Mac's lid was closed while the model was still downloading (its power log shows "Clamshell Sleep"), the download stopped at 37%, and the Mac stayed off the network until it was opened again. So there is no result from that attempt either way. An earlier version of this note guessed that the Mac had run out of memory; the power log shows it had not.

**Targets taken from Pooled's published numbers.** Pooled's figures are its own, from its README, measured on far larger hardware (an NVIDIA GB10 with enough memory for the whole model); none were reproduced here. For the 27B it reports 10.1 to 10.8 tok/s plain and 20 to 27 tok/s with speculative decoding on one device, against 13.8 tok/s for llama.cpp on the same machine; with three emulated devices, 8.4 plain and 11.0 speculative at no added delay, 3.7 and 6.6 at 50 ms. Scaled to these machines as ratios:

| Pooled's result | As a ratio | Target here |
|---|---|---|
| Runs the 27B at all | n/a | Met: 3.0 to 3.3 tok/s here, where Pooled's planner is 6.5 GB short |
| Plain speed, 73 to 78% of llama.cpp on the same hardware | below 1 | Met by construction: the pool is llama.cpp |
| Speculative decoding across devices, 1.3 to 1.8 times its plain speed | 1.3 to 1.8 | 4.3 to 6 tok/s, from 3.3 plain. Met on 2026-11-21: 6.19 tok/s with llmpool's defaults on the Q4_0 file, 1.5 to 1.7 times the same file without drafting |
| Speculative decoding on one device, about 2 to 2.5 times plain | 2 to 2.5 | 6.6 tok/s or more. Not met with defaults at Q4 (6.19). Met with 1 GB less spare on the Mac (7.06 in the seeded test) or with the Q3_K_XL file (6.87 with defaults, 10.0 with less spare) |
| A device joins with one link or one command | n/a | Not met: llmpool workers are started by hand with addresses in a file |

**Speculative decoding on the pool, first attempts** (2026-11-19). A small model guesses several tokens and the large model checks them in one pass. llama.cpp b12503 has this built in (`--spec-type`).

- `draft-simple` with Qwen3 1.7B as the draft model: rejected at load, "draft model vocab type must match target model". The pool then ran without speculation at 2.53 tok/s on an unfavourable split (8 GPU / 26 Mac / 32 PC RAM), and the third run failed when the connection to the Mac's worker dropped. Why the fitter gave the Mac only 26 layers in that run is not explained.
- `draft-mtp` uses a draft layer inside the main model file. This note first said our file (lmstudio-community Q4_K_M) has none. That was wrong: its header does list the `nextn` tensors, and the first check missed them. Pooled's Q4_0 file has the same layer and was the one tested, below.
- `ngram-mod` needs no extra model and helps only when the output repeats earlier text. Untested.

**Speed work on the pool** (2026-11-20 and 21). Hotspot link as above. On the second day another program was open on the PC throughout and held about 0.9 GB of the GTX 1650's memory and 40% of its time, and another program was using the Mac's graphics, so these are not quiet-machine figures. Two kinds of test: `llmpool bench` for the table rows, and a seeded test for comparing settings (3 runs of 200 tokens on the same prompt with fixed seeds), because unseeded runs of one setting ranged from 4.2 to 5.2 tok/s depending on how many drafted tokens the text happened to accept.

What each change did, Q4_0 file, seeded test, each row adding to the one above:

| Change | Result |
|---|---|
| Start: no drafting, 5 / 40 / 21 | 3.64 and 3.72 tok/s in two sets (about 270 ms per token) |
| Drafting with the model's own draft layer (`--spec-type draft-mtp`), up to 3 drafted tokens, drafts under 50% confidence dropped | 5.60 tok/s. Each trip through the pool takes 518 ms and yields 2.93 tokens |
| 12 threads for batches (`-tb 12`), 6 kept for single tokens | 6.13 tok/s (478 ms per trip) |
| Processing batch of 128 instead of 512, freeing memory for 3 more layers off the PC's processor (7 / 41 / 18) | 451 ms per trip. 6.07 tok/s in that run, which accepted fewer drafts (2.73 tokens per trip) |
| 2 GB kept spare on the Mac instead of 3 GB (7 / 45 / 14) | 7.06 tok/s (390 ms per trip). Mac 5 to 6% free |

The same settings on the Q3_K_XL file: 7.22 tok/s at default margins (8 / 50 / 8; 5.01 without drafting), 10.36 with 2 GB spare on the Mac (8 / 56 / 2), 10.08 with every layer off the processor (9 / 57 / 0, attention cache stored as `q8_0`). So about 250 ms per trip is the floor on this hardware with drafting.

Tried and not adopted:

- Draft length 2: 5.03 tok/s. Length 4: 5.85. Length 3: 5.93 in the same session. Length 5 in an earlier unseeded set: 3.75 against 4.72.
- Dropping drafts under 70% confidence instead of 50%: 4.71 against 5.24, unseeded.
- `UD-IQ4_XS` file (14.35 GB, 7 / 45 / 14): the fastest Q4-class file without drafting (4.11 tok/s) but 5.93 with it, against 6.13 for Q4_0. Its format costs more arithmetic per layer on a processor, which cancels having fewer layers there.
- `--spec-draft-device` (CUDA0 or none): no change in speed or memory. The log shows the draft already runs on the PC's graphics card.
- 12 threads for single tokens too: 280 ms per token against 267. Raised process priority: no change.
- Four request slots with drafting: 6.4 tok/s in total for four requests, 5.9 for one. Without drafting four requests reach 8.0 in total, so several-at-once and drafting are separate modes.
- Context checkpoints on the faster link (`--ctx-checkpoints 8`), three-turn chat: later turns read 30 to 40 new tokens instead of the whole 197 to 233, but every request waited 10 to 11 s for its first token against 6 to 7 s. Re-reading costs about 1 s per 32 tokens, so checkpoints pay once a conversation is past roughly 300 tokens.
- Reading a 1,202-token prompt: 39.7 tok/s at batch 512, 37.5 at 256, 33.4 at 128. llmpool therefore uses 128 only when it moves layers off the host's processor.

Where the time goes, from llama.cpp's scheduler log (`GGML_SCHED_DEBUG`): the Mac's layers are one piece of the work for single tokens, for draft checking and for prompt reading, so there is one network round trip per trip through the pool. The draft step runs on the GTX 1650 alone. The other pieces are short local hops between the PC's processor and its graphics card. Each extra token checked in a trip added 80 to 100 ms. That is read as the PC's processor layers doing their arithmetic once per token: it fits the gain from 12 threads and the saving per layer moved (about 15 ms per trip with drafting, about 5 ms per token without). It was not measured directly. The earlier estimate of 10 ms per processor layer was too high.

Memory the draft needs with one request slot, which llama.cpp's fitter does not count: about 1.3 GB of the PC's RAM, 0.47 GB on the GTX 1650, and enough on the Mac to take it from 12% to 9% free. With four slots: 2.2 GB on the PC and the Mac at 5%.

Stability: every run in the sets above completed. One seeded run on the Q4_0 file was far slower than the same settings an hour earlier (607 ms per trip against 451), right after the four-slot test had taken the Mac to 4% free; the next run was back to 459. The Mac's worker died once, when the PC restarted mid-transfer; llmpool now starts workers so that a vanished host no longer kills them, checked by killing the host mid-answer.

The Mac restarted itself once. On 2026-11-21 it froze while the pool was being reloaded for a comparison test, and macOS restarted it: a kernel panic, its watchdog having had no answer for 94 seconds. The panic report shows 26 swap files and the memory compressor at 81% of its limit. The reload was the same stop, 3-second wait and start that about 45 earlier runs that day had done without trouble, with one new setting (`--cache-ram 0`), after hours of tests that had left about 24 GB of swap in use. The cause is not established, and no test has loaded the Mac since.

Not tried: a wired link, closing other apps on either machine, `--no-op-offload`, the pool without the GTX 1650, repeat-based drafting (`ngram-mod`), and the Mac as host.

**The memory check, llama.cpp b12774 and the newer commands on two real machines** (2026-11-27). Hotspot link. The Mac was on battery with 73 to 76% of its memory free before every load; other programs were open on both machines. Eleven loads in one session, each started only after the Mac was back above 55% free. All completed, and the Mac's swap stayed near 1 GB.

Seeded test, Q4_0 file, 4 runs of 200 tokens, drafting on:

| Setup | Split | Generation | Per trip | Mac free after |
|---|---|---|---|---|
| b12503, fixed 3 GB spare on the Mac (the defaults of 2026-11-21) | 7 / 41 / 18 | 5.53 tok/s | 498 ms | 13% |
| The same with `--cache-ram 0` | 7 / 41 / 18 | 5.67 | 484 ms | 14% |
| The same with the worker behind `-allow` | 7 / 41 / 18 | 6.04 | 455 ms | 14% |
| b12503, the Mac's share from its real free memory, planned to leave it 2.5 GB | 7 / 44 / 15 | 6.28 | 431 ms | 8% |
| b12774, fixed 3 GB spare | 7 / 41 / 18 | 6.03 over 3 runs; the first request after installing the build ran at 3.44 | | 15% |
| b12774, share from real memory, 3.25 GB kept back | 7 / 39 / 20 | 5.91 | 463 ms | 19% |
| b12774, share from real memory, 2.75 GB kept back (the default now) | 7 / 43 / 16 | 6.76 | 433 ms | 12% |

The three rows on the 2026-11-21 defaults are the same settings where speed is concerned, so 455 to 498 ms per trip is the spread of one setup within one session. Against that, the new default's 433 ms is 5 to 13% faster. `llmpool bench` cannot show a difference that small: its three sets on this day (top table) gave 6.04 for the old default and 5.56 and 5.35 for the new, with ranges that overlap. Its runs are unseeded and each generates different text, which moves the result by 15%.

What the memory check does. A Mac worker now answers a question on the port it is found by: how much memory is really free, and how much swap is in use. The host keeps back enough of Metal's figure to leave the Mac 2 GB, plus an allowance for what a load takes beyond the fitter's count. That allowance was measured: 1.2 GB on b12503 and about 0.75 GB on b12774, whose drafting keeps less saved state. With 12.0 GB free the Mac was lent 43 layers and ended with 12% free, where the fixed margin lent 41. The host also waits for the Mac's free memory to return to where it started before each fitter pass and before the load, and refuses to load if it does not within a minute. No load was refused in these runs. A plan took 17 s.

llama.cpp b12774 against b12503: the same speed within the day's spread, about 0.25 GB less on the Mac, nothing different on the PC. It is the build llama.cpp released as v1.1.0, and llmpool now installs it. The first request after a fresh install is slow once, while the Mac prepares its graphics programs.

`--cache-ram 0`. With llama-server's default, every request in the seeded test after the first spent 2.4 to 3.1 s outside reading the prompt and generating; with `--cache-ram 0`, 2 ms. Generation did not change, and the host used 0.5 GB less RAM. The wait is llama-server saving the previous conversation, part of which is pulled back from the Mac. It happens when a request shares less than half its text with the slot's last one, which is why `llmpool bench`, with 80 generated tokens after a 171-token prompt, never showed it. The cache is worth having when a program returns to a conversation:

| Step (two conversations of about 950 tokens) | Cache on | `--cache-ram 0` |
|---|---|---|
| First turn of A | 41.0 s | 40.8 s |
| First turn of B | 41.2 s, of which 4.5 s saving A | 37.2 s |
| Second turn of A | 21.3 s: 23 tokens read, 6.5 s saving B and restoring A | 43.0 s: 1,055 tokens read |
| Second turn of B | 17.9 s | 37.1 s |

So it is left on, and the README says when to turn it off.

The commands added on 2026-11-23 and 24, run between two real machines for the first time: `llmpool setup` on the Mac (16 MB) and on the PC with the NVIDIA download (714 MB), both checked against the pinned checksums; `llmpool worker -listen 0.0.0.0:50052` printing the right line for the host; `llmpool find` and `llmpool init` on the PC finding the Mac over the hotspot; and `-allow` with the PC's address, through which the pool loaded and ran at 455 ms per trip. The first worker start after `setup` took more than 5 s to answer `find`, while macOS checked the new programs.

**The PC's processor alone, by batch size** (2026-11-29). A run on the PC only, with the usual programs open: 3 to 7 GB of RAM available, and the GTX 1650 already holding 1.2 to 1.6 GB and 40% busy. llama.cpp b12774, which reports "built with Clang 22.1.8" and loads the AVX2 (`haswell`) processor code. Method: `llama-bench -n 0 -p 1,2,3,4,6,8,16,32,64 -r 10`, with each setting run twice in opposite order, so every figure is the median of 20 timings. The two passes agree within about 10% in most cells. Batches of 128 and 512 tokens were run once, 5 timings each. Raw output, command lines and load logs are kept on the test PC, not in this repository.

What the load log shows. In the CUDA build, with the graphics card present, the processor's weights are not repacked into llama.cpp's faster processor layout. The loader prefers the card's pinned host buffer, cannot use it with a memory-mapped file, and falls back to a plain buffer ("cannot be used with preferred buffer type CUDA_Host, using CPU instead"). With `--no-host`, or with no graphics card, 736 of Qwen3-1.7B's 1,002 MiB are repacked (`CPU_REPACK`, `q4_0_8x8`), as are 67% of the 27B's layer weights. The 27B file's `q4_1` tensors (`ffn_down` in its first eight layers) and its `q5_K` tensors (`ssm_out` in every recurrent layer) are never repacked. llmpool passes no such flag, so the pool's processor layers run on the plain path. Separately, at batches of 32 tokens and more the default hands the processor's matrix work to the graphics card ("op offload") and copies the weights over PCIe for every batch.

Qwen3-1.7B Q4_0, processor only (`-ngl 0`), ms per batch / ms per token:

| Batch | Default (6 threads) | `-nopo 1` | `--no-host` | `--no-host -nopo 1` | `-t 12` | `-t 12 --no-host` |
|---|---|---|---|---|---|---|
| 1 | 30.1 | 28.4 | 26.8 | 27.2 | 29.8 | 31.7 |
| 2 | 46.6 / 23.3 | 39.9 / 20.0 | 38.2 / 19.1 | 31.4 / 15.7 | 39.7 / 19.8 | 37.8 / 18.9 |
| 4 | 71.2 / 17.8 | 63.0 / 15.8 | 47.0 / 11.7 | 39.0 / 9.8 | 56.3 / 14.1 | 42.9 / 10.7 |
| 8 | 126 / 15.7 | 113 / 14.2 | 75.3 / 9.4 | 68.1 / 8.5 | 84.3 / 10.5 | 67.0 / 8.4 |
| 16 | 237 / 14.8 | 206 / 12.9 | 125 / 7.8 | 111 / 6.9 | 158 / 9.9 | 104 / 6.5 |
| 32 | 253 / 7.9 | 392 / 12.3 | 257 / 8.0 | 220 / 6.9 | 247 / 7.7 | 203 / 6.3 |
| 64 | 334 / 5.2 | 767 / 12.0 | 496 / 7.7 | 431 / 6.7 | 333 / 5.2 | 398 / 6.2 |
| 512 | 1,536 / 3.0 | 5,508 / 10.8 | 3,816 / 7.5 | 3,622 / 7.1 | 1,539 / 3.0 | 3,003 / 5.9 |

On the default path an extra token costs about half as much as a single token (13 to 15 ms against 27 to 30), all the way to 16 tokens. The cost per token drops at 32 only because the graphics card takes the work over: with `-nopo 1` it stays at 12 ms. Repacked, an extra token costs 4 to 7 ms. With no graphics card at all (`-dev none`) the numbers match the `--no-host -nopo 1` column within the spread. Turning off the memory map (`-lm none`, pinned memory) changed nothing below 32 tokens and was 4 to 7% faster at 32 and 64. This model's matrices are 7 MB, small enough for the processor's 32 MB cache, so it shows the code path but not the memory effect.

The 27B's own layers. A dense model of 4 to 9 GB could not have stayed in the 3 to 7 GB of RAM that was available without paging, and models small enough to fit (the 3B to 4B class) have 14 to 15 MB matrices, which fit in the cache. So instead of downloading a model, I copied the first 4, 8 and 12 layers of `Qwen3.8-27B-Q4_0.gguf` into three timing-only files: the same tensors byte for byte, with the layer count rewritten and the draft layer dropped. Their output text is meaningless. The script, `gguf_tool.py`, was written for this test and is not in this repository; the copies were deleted afterwards. One layer's cost is the 12-layer time minus the 4-layer time, divided by 8, which cancels the embedding and output layers. Layers 4 to 11 are two attention and six recurrent layers, the model's own 1 : 3 mix. Four of them have the `q4_1` `ffn_down`, and the FFN matrices are 47.8 MiB, as in the whole model. These are the same kind of layers the pool puts on the processor (layers 0 to 17). What this test leaves out is the rest of the pool.

One 27B layer, ms per batch / ms per token:

| Batch | Default | `-t 12` (llmpool's batch threads) | `--no-host` | `-t 12 --no-host` | `--no-host -nopo 1` |
|---|---|---|---|---|---|
| 1 | 6.2 | 7.1 | 7.6 | 7.1 | 6.5 |
| 2 | 9.2 / 4.6 | 8.4 / 4.2 | 10.4 / 5.2 | 8.1 / 4.1 | 8.1 / 4.1 |
| 4 | 15.6 / 3.9 | 13.1 / 3.3 | 11.3 / 2.8 | 10.2 / 2.6 | 10.0 / 2.5 |
| 8 | 28.4 / 3.6 | 21.3 / 2.7 | 21.3 / 2.7 | 18.1 / 2.3 | 19.2 / 2.4 |
| 16 | 52.6 / 3.3 | 39.4 / 2.5 | 34.2 / 2.1 | 29.0 / 1.8 | 32.7 / 2.0 |
| 32 | 58.7 / 1.8 | 59.1 / 1.8 | 60.9 / 1.9 | 48.4 / 1.5 | 63.9 / 2.0 |
| 64 | 80.2 / 1.25 | 80.6 / 1.26 | 110 / 1.7 | 87.3 / 1.4 | 127 / 2.0 |
| 512 (8-layer less 4-layer copy) | 372 / 0.73 | | | 604 / 1.18 | 1,113 / 2.17 |

These are differences between two larger numbers, so a single cell is uncertain by about 1 ms at small batches. A single token should cost the same in every column, and it reads 6.2 to 7.6 ms. Default at 4 tokens: 14.2 and 16.0 ms in the two passes.

What this means for the pool:

- Measured: with llmpool's settings (6 threads for one token, 12 for batches, default buffers), one 27B layer costs 6.2 ms for one token and 13.1 ms for four. Each extra checked token therefore costs about 2.3 ms per layer, 37% of a single token. Per-token cost falls from the second token on. On the processor's own path there is no batch size where it suddenly gets cheap: the drop at 32 is the graphics card taking over.
- Inferred: 16 processor layers at 2.3 ms come to about 37 ms per extra checked token. The pool measured 80 to 100 ms (the 2026-11-21 note), so the processor tier looks like well under half of what an extra drafted token costs, and the rest is on the Mac, the link or the graphics card. Only the pool's own cost curve can confirm that. It was not run in this session; see below.
- Inferred: an extra token never cost the processor more than about half a single token, so the processor alone does not rule out deeper drafting.
- Measured: the 1,202-token prompt reading at 39.7 tok/s comes from op offload, at 0.73 ms per layer per token at batch 512 with the weights copied to the card each batch. The processor on its own does no better than 1.2 ms (12 threads, repacked).
- `--no-host` is the one setting that clearly helps checks: four tokens in 10.2 ms instead of 13.1 at 12 threads. The cost is that repacked weights cannot be handed to the card, so large batches go from 0.73 to 1.18 ms per layer per token. By arithmetic, not measurement, prompt reading on the pool would fall from about 40 to about 30 tok/s, and each 4-token trip would gain about 45 ms over 16 layers.

Hand-off and threads, with the model split between processor and card (12-layer copy, `-ngl 5`: 8 layers on the processor, 4 layers and the output on the GTX 1650). The first column is ms per token in a 64-token generation; the others are ms per batch.

| Setting | Generation | 2 tokens | 4 tokens | 8 tokens |
|---|---|---|---|---|
| Default | 71.1 | 96.8 | 153 | 284 |
| `GGML_OP_OFFLOAD_MIN_BATCH=64` | 70.6 | 97.3 | 154 | 284 |
| `-nopo 1` | 70.8 | 91.2 | 150 | 277 |
| `-t 5` | 71.2 | 91.2 | 150 | 287 |
| `-t 12` | 76.1 | 92.7 | 124 | 231 |
| `--prio 1` | 71.1 | 96.7 | 156 | 291 |
| `--no-host` | 69.2 | 93.8 | 127 | 224 |
| `--no-host -nopo 1` | 68.3 | 85.4 | 116 | 227 |
| `-t 12 --no-host` | 74.3 | 90.3 | 106 | 190 |
| `-t 12 --no-host`, `MIN_BATCH=64` | 73.7 | 84.5 | 109 | 202 |

On this PC the known hand-off bug costs under 1% per generated token and 0 to 6% on small batches. With `--no-host` it costs up to 9% at four tokens. That is not enough to change a default on its own, and `-nopo 1` would also stop prompt offload. Five threads match six. Twelve threads cost 7% per generated token but save 19% on four-token batches, so llmpool's `-t 6 -tb 12` is right. `--prio 1` made no difference. `--no-host` made generated tokens 3% faster and four-token checks 17% faster at 6 threads (14% at 12 threads). It is the candidate for llmpool's defaults once it has been tried on the pool, given the cost to prompt reading.

Flags in b12774 for the pool test, read from `llama-server --help` without loading a model: `--spec-type` (includes `draft-mtp`, `draft-dflash2`, `ngram-map-k`, `ngram-simple`), `--spec-draft-n-max N` (default 3), `--spec-draft-n-min N` (0), `--spec-draft-p-min P` (0.00), `--spec-draft-p-split P` (0.10), `--spec-synth-len L` and `--spec-synth-rates P0,P1,...` (both marked benchmarking only), `--spec-draft-sampling {greedy,probabilistic}`, `--spec-draft-n-ubatch N`, `--spec-draft-device`. Also `-cmoe/--cpu-moe`, `-ncmoe/--n-cpu-moe N`, `--moe-cache-mib N`, `--moe-cache-cpu-share F`, `-ncffn/--n-cpu-ffn N` (dense FFN weights to the processor), `-lm/--load-mode {auto,none,mmap,mlock,mmap+mlock,dio}`, `--no-host` (no value; `--no-host 0|1` in llama-bench), `--repack`/`--no-repack`, `--op-offload`/`--no-op-offload` (`-nopo 0|1` in llama-bench), `-tb`, `--prio`, `--prio-batch`. `GGML_OP_OFFLOAD_MIN_BATCH` is in `ggml-cuda.dll` and `GGML_RPC_DEBUG` in `ggml-rpc.dll`. `llama-quantize` has `--target-size`, `--target-bpw`, `--target-exclude`, `--state-file` and `--dry-run`, and `llama-perplexity` has `--kl-divergence-base`. Of the report's commands, only `-mmp 0` is gone; `--load-mode none` replaces it. The old `--draft`, `--draft-max` and `--draft-min` are removed.

Not tested or not representative: no other build of llama.cpp. This one is already Clang-built, and the AVX2 code it loads covers everything a Ryzen 5000 has, so a GCC build is not the obvious next step. Since small batches do get cheaper per token, the next steps are `--no-host` on the pool and the pool's cost curve. llama-bench computes logits for the last token of a batch only, while a draft check needs them for every token; on the pool the output layer is on the graphics card. Batches of 128 and 512 were run once. All figures were taken with other programs running.

Not run in this session: the pool tests (the cost curve against draft length, `--no-host` on drafted generation, and a mixture-of-experts model on the pair). The Mac was not reachable.

**A mixture-of-experts model on the PC alone** (2026-11-29, the same session). `Qwen3.6-35B-A3B-UD-Q3_K_XL.gguf` from `unsloth/Qwen3.6-35B-A3B-GGUF`: 16.85 GB, checksum verified, now in `models`. Its size matches the dense 27B Q4_K_M file (16.8 GB) that ran at 0.13 tok/s on the PC alone. It has 40 layers, 256 experts with 8 used per token, and no draft layer. 13.3 GiB of the file is routed experts, so a token reads about 0.4 GiB of them. Method: `llama-server -c 8192 -np 1 -tb 12`, one server per setting, the `llmpool bench` prompt (129 tokens as the server counts them), 3 seeded runs of 120 tokens, prompt cache off. The chat template's thinking was left at its default for every setting, and generated tokens count whatever it produced. Memory was sampled every 3 s. Load took 5 to 7 s for every setting, but the file was still in Windows' cache from the download and checksum, so a cold load was not measured. Raw files are kept on the test PC, not in this repository.

| Setting | Generation | Prompt reading | First token | Graphics memory in use (all programs) | Server's RAM after the runs |
|---|---|---|---|---|---|
| `--cpu-moe` (all experts in RAM, everything else on the GTX 1650), first set | 19.30 tok/s median (10.99 to 19.95) | 3.8 to 57.8 tok/s | 5.2 s median (2.2 to 34.4) | 3.5 of 4 GB | 9.6 GB |
| The same after one uncounted warm-up request | 20.27 tok/s median (20.14 to 21.01) | 53.8 to 58.4 tok/s | 2.4 s median (2.2 to 2.4) | 3.4 GB | 9.9 GB |
| No MoE flags (llama.cpp's fitter: all experts in RAM, 29 of 41 layers' other weights on the card, 1 GB kept free) | 15.34 tok/s median (15.16 to 16.24) | 25.2 to 54.9 tok/s | 2.4 s median (2.4 to 5.1) | 3.2 GB | 10.2 GB |
| `--cpu-moe --moe-cache-mib 256` | 11.03 tok/s median (10.32 to 11.14) | 43.5 to 55.6 tok/s | 2.4 s median (2.3 to 3.0) | 3.6 GB | 10.0 GB |
| The same with `--moe-cache-cpu-share 1` | 19.73 tok/s median (19.15 to 20.45) | 52.0 to 58.5 tok/s | 2.2 s median (2.2 to 2.5) | 3.6 GB | 9.8 GB |

The model does not fit in RAM either. During the runs the server's working set grew from 3.9 GB after loading to 9.5 to 10.3 GB. Available memory fell to between 86 and 255 MB, and Windows read pages back from disk at a median of 11,000 to 47,000 pages per second over each set, with peaks of 167,000 to 183,000 (4 KB pages, so up to about 0.7 GB/s). Page-file use went from 11% before these tests to 15 to 18% during them, and was 15.5% afterwards: about 0.7 GB of other programs' memory was still in the page file. The first set's slow first run (34 s to the first token, 11 tok/s) was the model being read in. The warm-up request removed that from the later sets.

The expert cache does what its name says. The load log reads "CUDA0 MoE cache size = 246.56 MiB for 13618.00 MiB of host experts, 0% of the misses on the CPU", which is under 2% of the experts. With the default, every miss is copied to the card, and generation fell to 11 tok/s. With misses computed on the processor (`--moe-cache-cpu-share 1`) it matched plain `--cpu-moe`. A 4 GB card has no room for a cache that would help.

Against the dense 27B on the PC alone (0.13 tok/s, prompt 2.5 to 3.8 tok/s, first token after about 51 s, 2026-11-19), this file of the same size generates about 150 times faster and reads prompts about 15 times faster. That is a speed comparison only. The two models differ in size, design and quality, and this quantisation is about 3.8 bits per weight against the dense file's 4.8, so nothing here says the answers are as good.

What it means for llmpool (inferred): the processor tier hurts a dense model because every token reads every overflow layer. With experts in RAM, a token reads about 3% of them. That is the report's second lever, and it holds even when the experts do not fit in RAM and Windows pages them. If llmpool runs such models, pass `--cpu-moe` on a small card rather than relying on the fitter, which keeps 1 GB free and moves dense weights to the processor first (about a quarter slower here). Leave `--moe-cache-mib` off on a 4 GB card. How this model runs on the pair, and how it behaves over a long conversation that touches more of the experts, was not tested.

**Two fixes, checked on the PC alone** (2026-11-29, a later session). Same PC, same programs open, llama.cpp b12774. The Mac was not reachable, so nothing in this note ran on the pair.

*Mixture-of-experts models through llmpool.* For such a model `llama-fit-params` answers with a list of tensor overrides (`-ot`) as well as `-ngl`: which layers keep their experts in the host's RAM. llmpool read only `-ngl` and `-ts`, so it would have started llama-server with 24 whole layers of Qwen3.6-35B-A3B on the GTX 1650, experts included. llama.cpp's own estimate for those arguments (`llama-fit-params -fit off -ngl 24 -fitp on`) is 9,766 MiB on a card with 3,296 MiB free, so the model could not have loaded through llmpool. llmpool now passes the list on. Method: `llmpool start` with only `model` set, then `llmpool bench -max-tokens 120` (its usual prompt, unseeded, prompt cache off): one uncounted warm-up run, then sets of 5. The file was still in Windows' file cache, so the loads of 10 to 12 s are warm loads.

| Setting | Split | Generation | Prompt reading | First token | Card memory in use (all programs) |
|---|---|---|---|---|---|
| llmpool's defaults (1,024 MiB kept spare on the card; `-ub 128` chosen) | 30 of 41 layers on the card, with the experts of 28 of them in RAM; the other 11 layers wholly in RAM | 16.57 tok/s median (15.57 to 16.73); 16.16 (14.48 to 17.16) in a second set | 47 to 57 tok/s | 2.3 to 2.4 s median | 3.1 GB |
| The same with `"margin_mib": { "CUDA0": 400 }` | all 41 layers on the card, with the experts of 38 in RAM | 21.06 tok/s median (20.12 to 21.27) | 39 to 60 tok/s | 2.3 s median | 3.7 GB, 276 MiB free |

The second row matches the earlier session's `--cpu-moe` run (20.27). So the gap between `--cpu-moe` and llama.cpp's fitter in the note above came from the spare memory, not from where the fitter puts experts: given the same room, the fitter keeps the other weights on the card and the experts in RAM, as `--cpu-moe` does. llmpool keeps its 1,024 MiB default, because this card also drives the display and 276 MiB free leaves nothing for other programs. At the end of every set the PC had 150 to 180 MB of RAM available and was paging, as in the earlier session's runs.

*An encrypted link to a worker.* `llmpool worker -secret` with the worker's `"secret"` in the host's settings, host and worker on the same PC. Qwen3-1.7B Q4_0 was split 9 layers on the GTX 1650 and 20 on the worker's processor (the card's margin set high to force the split). `llmpool bench -max-tokens 120`, one uncounted warm-up run, then the runs shown.

| Link | Generation | First token |
|---|---|---|
| Plain worker, as before | 44.32 tok/s median (43.96 to 44.68), 5 runs | 1.32 s median |
| Through llmpool's TLS tunnel on the host and the worker's guard | 44.59 tok/s median (41.73 to 45.09), 5 runs; 44.70 (44.31 to 45.31) in a second set of 3 | 1.31 s and 1.30 s median |

No difference beyond the spread. The worker accepted about 126 connections from llama.cpp while the pool was planned and loaded and none while it generated, so the link's handshakes fall on planning and loading. Over Wi-Fi each handshake costs extra round trips; how much longer that makes a plan was not measured. A wrong secret stopped `plan` with "the worker closed the link, most likely because "secret" in llmpool.json is not the one it printed", and a host with no secret was told to paste the worker's line. On one machine this measures what the tunnel costs in processing, not on a network: the link between two machines is untested.

**The pair again: what a trip costs, repacked weights, draft depth, a mixture-of-experts model, the encrypted link, long conversations and a lost worker** (2026-11-30). The Mac on the PC's 5 GHz hotspot, on mains and fully charged throughout, with 72 to 84% of its memory free and 0.4 to 2.9 GB of swap before each load; other programs open on both machines, as usual. llama.cpp b12774, llmpool built from commit e51371d on both machines, the Mac's worker started with `-listen` on its hotspot address and `-cache`. 40 loads, all of which completed. Raw outputs, configs, scripts and the session's notes are kept outside the repository, beside those of 2026-11-29.

Method. A seeded client (`pool_bench.py`, written for these tests and not in this repository) instead of `llmpool bench` wherever settings were compared: a fixed prompt, seeds 1 to N, prompt cache off, llama-server's own timers, and its `/metrics` for drafts. A trip through the pool is one check by the full model; trips are counted as generated tokens minus accepted drafts. The Mac's free memory moved between 11.7 and 13.6 GB during the session, which moved llmpool's own split between 41 and 50 Mac layers, so for comparisons the split was pinned with `-ngl` and `-ts` in `server_args`. Each pinned load gave the Mac no more layers than `llmpool plan` gave it just before; once that check refused a load and the pin was lowered.

*Baseline and the worker search.* `llmpool find` on the PC found the Mac in 2.1 s, at its hotspot address. llmpool's defaults then gave 5.41 tok/s (top table), inside the earlier 5.4 to 6.2.

*What a trip costs.* Synthetic acceptance (`--spec-synth-rates 1,...,1`, `--spec-draft-p-min 0`) makes every trip check exactly K + 1 tokens and keep them all. Relay prompt, 3 runs of 240 tokens per depth, one load per depth, depths in mixed order:

| Drafted tokens K (tokens per check) | 1 (2) | 2 (3) | 3 (4) | 4 (5) | 5 (6) | 6 (7) | 7 (8) | 8 (9) |
|---|---|---|---|---|---|---|---|---|
| Q4_0, 7 / 41 / 18, ms per trip, median (range) | 410 (398 to 410) | 516 (514 to 538) | 466 (465 to 486) | 540 (524 to 546) | 542 (533 to 551) | 659 (631 to 668) | 702 (693 to 755) | 900 (887 to 908) |
| Q4_0, 7 / 42 / 17 | 382 (358 to 415) | 471 (468 to 488) | 439 (436 to 457) | | | | | |
| Q3_K_XL, 6 / 56 / 4 | 266 (261 to 266) | | | 345 (344 to 348) | | | | 575 (559 to 585) |

A straight line through all 24 Q4_0 runs is 261 ms plus 62 ms per checked token. The curve is not a straight line, and the extra cost does not fall as K grows. Three checked tokens cost more than four, on both splits; the 2026-11-29 processor timings show the same thing, and so does this session's (below). Nine cost far more than eight, on both files. On Q3_K_XL, with 4 layers on the processor, a checked token cost 28 ms between 2 and 5 tokens. On Q4_0, between even sizes, it cost 29 ms from 2 to 4, 40 from 4 to 6 and 85 from 6 to 8.

Where the cost is, from timing-only copies of the first 4 and 12 layers of the Q4_0 file (as on 2026-11-29), `llama-bench -p 1..9 -r 10`, two passes in opposite order, one layer = (12-layer copy minus 4-layer copy) / 8, ms per batch:

| Tokens in the batch | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 |
|---|---|---|---|---|---|---|---|---|---|
| Mac, Metal, one layer | 1.81 | 2.07 | 2.09 | 2.10 | 2.10 | 2.16 | 2.17 | 2.18 | 3.60 |
| PC processor, 12 threads, one layer | 7.75 | 12.5 | 14.1 | 10.9 | 17.9 | 17.5 | 24.2 | 28.3 | 24.2 |
| The same with `--no-host` | 6.89 | 8.52 | 9.87 | 9.59 | 12.9 | 15.2 | 15.7 | 17.8 | 19.4 |
| GTX 1650, the whole 4-layer copy (lookup, 4 layers, output) | 16.2 | 16.9 | 18.6 | 20.5 | 21.7 | 23.7 | 25.5 | 27.8 | 48.9 |

The processor row is noisy: the two passes differ by up to 30% at 2 and 8 tokens, with the PC in use. Copying the two files to the Mac took 132 s for 6.6 GiB, 51 MB/s over the hotspot; the copies were deleted afterwards. A 1-layer copy would not run on the card (it has no attention layer).

What this means (inferred from the two tables): the Mac's 41 layers take about 74 ms for one token and only 11 to 15 ms more for two to eight, so the Mac is not where extra drafted tokens cost. The processor's 18 layers cost about 37 to 53 ms per extra token (by the 2026-11-29 timings and by this session's), and the draft layer and output on the card about 10 ms per drafted token (estimated from the 4-layer copy). Together that is about the 62 ms measured. The PC-only prediction of 37 ms was right about the processor and left out the drafting itself. Above eight tokens both graphics backends switch to slower code: 1.42 ms more per Mac layer and about 21 ms more on the card's four layers. So eight checked tokens, seven drafted, is the ceiling on this hardware.

*`--no-host` on the pool.* Seeded relay prompt, 5 runs of 200 tokens, llmpool's drafting (up to 3 tokens, 50% gate), and a 1,030-token prompt read 3 times. Two back-to-back pairs with the same split in each pair:

| Pair | Split | Default: ms per trip, tok/s (total), prompt | `--no-host`: ms per trip, tok/s (total), prompt |
|---|---|---|---|
| 1 | 7 / 42 / 17 | 448.8 (442.5 to 468.9), 6.32, 35.8 tok/s | 403.6 (392.1 to 435.9), 6.81, 29.3 tok/s |
| 2 (3 h 45 min later) | 7 / 41 / 18 | 498.5 (489.2 to 512.4), 5.76, 32.6 tok/s | 455.0 (448.9 to 476.6), 6.08, 26.6 tok/s |

Each trip 43.5 and 45.2 ms shorter, generation 6 to 8% faster (totals: tokens over time across the 5 runs), prompts read 18 to 19% slower. llama-server's private memory went from 5.7 GB to 8.6 to 9.5 GB; the PC had 0.2 to 0.4 GB available either way. The second pair is slower overall than the first because the PC slowed by about 5% over the session as its page file filled, which is also why comparing loads hours apart misled: against a plain load two hours earlier the second `--no-host` load looked only 4% faster. With the code and prose prompts below, the second `--no-host` load gave 7.68 and 3.99 tok/s, against 7.62 and 4.18 on that earlier plain load. llmpool now passes `--no-host` when drafting is on and layers are left on the host's processor. By the timings above, it also makes three-token checks cheap: 9.9 ms per processor layer instead of 14.1.

*Draft depth.* Real drafting with llmpool's 50% gate, thinking off, 3 runs of 200 tokens, on a code rewrite (output close to the input) and on a short story:

| File and split | Depth | Code, tok/s | Prose, tok/s | Code, accepted | Prose, accepted |
|---|---|---|---|---|---|
| Q4_0, 7 / 41 / 18 | 3 | 7.62 (7.54 to 7.80) | 4.18 (3.93 to 4.31) | 94% | 52% |
| | 5 | 9.03 (8.51 to 9.08) | 3.62 (3.33 to 3.87) | | |
| Q3_K_XL, 6 / 56 / 4 | 3 | 10.15 (9.68 to 10.27) | 4.85 (4.33 to 5.27) | 91% | 49% |
| | 4 | 11.86 (11.59 to 12.36) | 4.69 (4.66 to 4.70) | 88% | 44% |
| | 5 | 12.86 (11.42 to 13.31) | 4.54 (4.49 to 4.59) | 84% | 40% |
| | 7 | 13.15 (12.16 to 14.17) | 4.43 (4.13 to 4.56) | 78% | 36% |

With 4 layers on the processor, five drafted tokens made code 27% faster and prose 6% slower; with 18, code 18% faster and prose 13% slower. Taking code and prose together (geometric mean), five was 9% better than three with 4 layers on the processor and 1% better with 18. llmpool now drafts five when no more than four layers are left on the host's processor and keeps llama.cpp's three otherwise. Between 4 and 18 nothing was measured, and neither was a split with no layers on the processor.

Two things make real drafting slower than the synthetic curve. A rejected draft itself costs little: with every draft rejected (`--spec-synth-rates 0,0,0,0`) a 5-token trip took 349 to 357 ms against 344.5 with every draft kept. But the 50% gate stops drafts at different lengths, and llama.cpp can reuse the previous trip's compute graph only when the length repeats. In the server's own counts, code trips reused it about 45 times in 57, prose trips about 32 times in 105, and prose trips took about 90 ms more than the synthetic line predicts for their size. That a new graph costs extra over the network is an inference from those counts, not something measured directly.

So the gate was tested last (one load each, 1.5 to 3 hours after the gated runs, while the PC slowed by about 5%): `--spec-draft-p-min 0`, which makes every draft its full length.

| File and depth | Code, gate 50% / none | Prose, gate 50% / none | ms per trip, prose, gate / none |
|---|---|---|---|
| Q3_K_XL, 6 / 56 / 4, depth 5 | 12.86 / 13.71 (12.69 to 13.77) | 4.54 / 5.80 (5.66 to 5.85) | 425.5 / 355.4 |
| Q4_0, 7 / 41 / 18, depth 3 | 7.62 / 7.79 (7.56 to 8.11) | 4.18 / 4.47 (4.15 to 4.89) | 448.9 / 478.2 |

On the 13 GB layout prose got 28% faster and its trips 16% shorter, though each checked six tokens: the graph was reused. On the 16 GB layout the trips got longer, as the processor checks more tokens, but prose still gained 7% and code 2%. This file records no test of the 50% gate, adopted on 2026-11-20, against no gate; its only recorded comparison was against 70%. llmpool now drafts without it. The gate and the deeper drafting were each measured against the old settings, not together.

*A mixture-of-experts model on the pair* (top table). `plan` took 14 s and put 27 whole layers on the Mac and 14 on the card, with the experts of 11 of the card's layers in the PC's RAM. llama-server then hands over to the PC once per token, inside layer 26. Commit e51371d's passing of the fitter's `-ot` list worked with a worker present at the first try. The first load, sending the Mac its share over the hotspot, took 252 s from `start` to ready. Pooled, the model generated 37% slower than on the PC alone in the same session and read prompts about 70% faster. With little to read per token, the network's share of each token dominates. A smaller card margin would not keep the Mac in the pool: with 400 MiB the whole model fits the card with its experts in RAM, and llmpool then uses no worker at all (the 21 tok/s of 2026-11-29). `plan` now says that such a model can be faster on the host alone.

*The encrypted link and `-allow` over Wi-Fi.* Q4_0 at 7 / 41 / 18, seeded, 5 runs of 200 tokens each, back to back. With the same seeds, all three loads drafted the same counts in every run.

| Link | `plan` | Load | ms per trip | tok/s |
|---|---|---|---|---|
| Plain | 14.6 s | 41 s | 472.4 (464.9 to 499.7) | 5.91 (5.33 to 6.81) |
| `-secret` | 15.5 s | 47 s | 470.0 (457.2 to 505.7) | 6.02 (5.36 to 6.85) |
| `-allow` with the PC's hotspot address | 13.6 s | 42 s | 472.1 (469.4 to 481.4) | 6.02 (5.37 to 6.67) |

A wrong secret was refused at once with `the worker closed the link, most likely because "secret" in llmpool.json is not the one it printed`. With no secret, the refusal said the worker offers 0 devices and to paste the line it printed, with its `"secret"`. The Mac ran the worker's side of the link for the first time.

*Long conversations.* One conversation per setting, 5 turns of about 390 new tokens each, Q4_0 at 7 / 41 / 18. With thinking off the model answered in 69 to 83 tokens. With thinking on it was given 400 tokens, and the client sent back only the answer, as most programs do. Time to the first token per turn, and the prompt tokens llama-server actually read:

| Setting | Turns 1 to 5, first token | Tokens read per turn |
|---|---|---|
| Checkpoints off (llmpool's default), thinking off | 16.1, 11.9, 11.6, 11.7, 11.7 s | 388, 387, 385, 392, 387 |
| `--ctx-checkpoints 8`, thinking off | 26.6, 25.3, 26.0, 29.9, 25.5 s | the same |
| `--ctx-checkpoints 1`, thinking off | 30.1, 25.3, 27.9, 27.0, 27.9 s | the same |
| Checkpoints off, thinking on | 19.3, 27.1, 38.8, 50.8, 63.7 s | 428, 815, 1,271, 1,663, 2,050 (the whole conversation) |
| `--ctx-checkpoints 8`, thinking on | 26.8, 37.4, 36.5, 37.4, 34.8 s | 428, 391, 482, 396, 391 |
| `--ctx-checkpoints 1`, thinking on | 30.1, 33.6, 39.3, 34.1, 34.6 s | the same as with 8 |

The first turn of each set also waited 4 to 6 s while llama-server saved the previous request's state. Without checkpoints a conversation is re-read only when the history sent back differs from what the model produced. Dropping a thinking model's reasoning is enough to cause that. Checkpoints cost about 14 s on every prompt, whether one is kept or eight. llama-server took about three per prompt, each 163 MiB, part of it pulled back from the Mac. Generation was also about 10% slower with them (3.5 to 4.3 tok/s against 4.2 to 4.6 with thinking off). In the thinking conversation they paid from the third turn with eight kept (36.5 s against 38.8) and from the fourth with one (34.1 s against 50.8). No rule llmpool can apply by itself follows from this: whether a program sends back the reasoning cannot be seen from the host. So checkpoints stay off, and the README says when to turn them on.

*A worker that disappears.* With a 600-token answer in progress, the Mac's `ggml-rpc-server` was killed (`pkill -9`; the Mac itself was left alone). The `llmpool worker` around it then exited with "signal: killed". llama-server on the PC ended within about 3 s. The last lines of its log were `recv returned 0 (peer closed?)` and `Remote RPC server crashed or returned malformed response`. The program asking saw only its connection reset. `llmpool status` showed "NOT RUNNING" and the address not answering; the build with this session's change adds that a worker stopped answering and what to do, and `llmpool bench` says the same. `llmpool stop` cleaned up, and nothing was left running. After the worker was started again, `plan` and a fresh `start` were ready in 47 s, with the Mac back at 13.0 GB free, and two bench runs gave 5.27 and 4.25 tok/s. A worker that goes to sleep was not tried.

Also seen: the first request after a load on a freshly started worker can wait about a minute while Metal prepares its programs for quantisation types it has not used since it started (66 s before the first token of the first Q3_K_XL request; normal from the second).

*The new defaults as one set* (over 40 minutes). Plain configs, no `server_args`, the split as llmpool chose it, back to back: the build from e51371d (A: 50% gate, depth 3, no `--no-host`) against this session's build (B). Each load: `llmpool bench -n 5 -max-tokens 80`, then the code and prose prompts (3 runs of 200 tokens, thinking off), then the 1,030-token prompt. The arguments were read from the running llama-server's command line. The Mac was on mains with 80 to 83% free before each load and 8 to 14% after.

| Load | Split | Drafting arguments | Bench, tok/s | Code, tok/s | Prose, tok/s | Long prompt, tok/s |
|---|---|---|---|---|---|---|
| Q4_0, A | 7 / 48 / 11 | gate 0.5, depth 3 | 5.88 (5.56 to 6.51) | 9.58 (9.53 to 9.82), 365 ms/trip | 4.18 (3.57 to 4.41), 465 ms/trip | 38.6, 39.4 |
| Q4_0, B | 7 / 46 / 13 | gate 0, depth 3, `--no-host` | 7.25 (5.69 to 7.51) | 10.26 (10.18 to 10.64), 346 ms/trip | 5.40 (5.28 to 5.61), 359 ms/trip | 31.0, 30.9 |
| Q4_0, A again | 7 / 46 / 13 | gate 0.5, depth 3 | 5.40 (5.16 to 5.93) | 8.17 (8.01 to 8.20), 441 ms/trip | 4.12 (3.80 to 4.44), 465 ms/trip | 36.8, 37.7 |
| Q3_K_XL, A | 8 / 57 / 1 | gate 0.5, depth 3 | 7.20 (6.26 to 8.29) | 12.22 (12.11 to 12.33), 283 ms/trip | 5.08 (4.86 to 5.20), 358 ms/trip | 55.6 |
| Q3_K_XL, B | 8 / 58 / 0 | gate 0, depth 5 | 9.41 (9.18 to 11.03) | 17.82 (17.71 to 17.90), 267 ms/trip | 7.89 (7.17 to 8.52), 269 ms/trip | 96.3 |

Medians with ranges, 5 runs for the bench and 3 for code and prose. On Q4_0 the second A had B's split. Against it, B was 34% faster on the bench, 26% on code and 31% on prose, and read the long prompt 17% slower. That slower reading is `--no-host`'s cost, as measured earlier. On Q3_K_XL llmpool gave B one more Mac layer than A, which left nothing on the processor and so no `--no-host`. B was 31% faster on the bench, 46% on code and 55% on prose. Its faster prompt reading is more likely that split than the drafting. llama-server kept 7.7 GB of its own memory in the Q4_0 B load against 5.6 GB in A, and the PC had 0.56 GB available. This is one set per arm, in one session.

Not tested in this session: `--no-host` together with drafts of five (llmpool chooses that pair only with one to four layers on the processor), drafts deeper than three on the Q4_0 file with `--no-host`, a worker that sleeps, the Mac as host, and anything on a cable.

**A draft depth chosen by measurement, and a smaller attention cache** (2026-12-01). The pair over the hotspot, llama.cpp b12774, the Mac on mains, splits pinned. Each load: `llmpool bench` 5 runs of 80 tokens, then the code and prose prompts (3 runs of 200 tokens, thinking off). Medians, with ranges for code and prose. Code × prose is their geometric mean.

*Draft depth.* A calibration step, since removed from llmpool, timed trips on the pair and picked a draft depth. Its choice was compared with llmpool's rule.

| File, split | Setting | Bench, tok/s | Code, tok/s | Prose, tok/s | Code × prose |
|---|---|---|---|---|---|
| Q4_0, 7 / 41 / 18 | llmpool's rule: depth 3, `--no-host` | 6.70 | 8.45 (8.36 to 9.23) | 4.92 (4.59 to 5.07) | 6.45 |
| | the rule again, next load | 6.23 | 8.46 (8.40 to 9.29) | 4.66 (4.59 to 4.91) | 6.28 |
| | calibrated choice: depth 5, `--no-host` | 5.96 | 10.03 (9.61 to 10.34) | 4.02 (3.75 to 4.15) | 6.35 |
| | the rule again | 6.15 | 8.61 (8.49 to 9.03) | 4.99 (4.60 to 5.03) | 6.55 |
| Q3_K_XL, 8 / 54 / 4 | llmpool's rule: depth 5, `--no-host` | 8.04 | 13.77 (13.46 to 13.85) | 6.05 (5.56 to 6.64) | 9.13 |
| | calibrated choice: depth 3, no `--no-host` | 8.46 | 11.75 (11.45 to 11.91) | 6.42 (6.24 to 6.81) | 8.69 |

The rule was loaded three times on Q4_0 and gave 6.15 to 6.70 on the bench (9% apart), 4.66 to 4.99 on prose (7%) and 6.28 to 6.55 on code × prose (4%). That is the spread of one setup in that session. The calibrated choice was inside it on Q4_0 (6.35) and 5% slower on Q3_K_XL (8.69 against 9.13). On Q4_0 with `--no-host`, depth 5 against depth 3 traded code for prose (10.03 against 8.45 to 8.61, and 4.02 against 4.66 to 4.99), as it did on 2026-11-30. The calibration was dropped.

*A smaller attention cache.* `llmpool plan` on Q4_0, back to back, with the Mac at 12.6 GB really free and nothing loaded. The default (f16 cache, context 8192) gave 7 / 46 / 13. `-ctk q8_0 -ctv q8_0` moved no layer off the processor, `-ctk q4_0 -ctv q4_0` moved one (7 / 47 / 12), `"ctx": 4096` none, q8_0 together with `"ctx": 4096` one, and `-ub 64` none. The card never gained a layer. Speed, with each split pinned to what its plan gave:

| Cache, split | Bench, tok/s | Code, tok/s | Prose, tok/s | ms per trip, code / prose | 1,030-token prompt |
|---|---|---|---|---|---|
| f16, 7 / 46 / 13 | 7.49 | 10.75 (10.27 to 10.91) | 5.52 (5.46 to 6.00) | 337.7 / 347.0 | 35.4 tok/s |
| q4_0, 7 / 47 / 12 | 8.08 | 10.65 (10.26 to 11.08) | 5.92 (5.90 to 6.26) | 333.6 / 336.3 | 35.7 tok/s |

Trips were 1 to 3% shorter with the one layer moved. Code did not change, and the bench and prose differences (8% and 7%) are the size of the spread between the three loads of the rule above. Quality, by `llama-perplexity` through the pool at 7 / 41 / 18 on one local English text of a few thousand tokens: with 4,096-token windows (2 chunks), f16 7.018, q8_0 7.016, q4_0 7.051 (0.46% higher); with 512-token windows (6 chunks), 11.267, 11.269 and 11.228.

What the session showed: nothing tried came out ahead by more than repeated loads of the same settings differed from one another. No default changed.

*A worker whose machine sleeps* (2026-12-01, the same session). A Q4_0 pool on the pair, idle, with the Mac as its worker. The Mac was put to sleep with `pmset sleepnow` sent over SSH. A 600-token answer meant to be in flight had already finished (8.83 tok/s, 182 tokens) when the sleep began. The Mac's power log shows it asleep for 6 min 41 s. For all of it llama-server stayed alive and `llmpool status` said ready; nothing on the host noticed. The Mac's Wi-Fi kept answering ping throughout, so ping cannot tell a sleeping worker from a working one. After it woke, the next two loads both failed 33 s in with `Remote RPC server crashed`, while the Mac's rpc-server, which had not crashed, kept its share of the model on a connection to the PC that no longer existed and did not recover by itself. The Mac's Wi-Fi was slow at the time (8.3 to 8.4 MB/s over SSH); that the sleep caused this is inferred, not shown. Not measured: what a request in flight does when the worker's machine sleeps.

**Where a trip's time goes, and llmpool against llama.cpp by hand and stock** (2026-12-12). The pair over the PC's 5 GHz hotspot, the Mac on mains and fully charged, 74 to 87% of its memory free and under 50 MB of swap before every load. llama.cpp b12774. llmpool built from commit c318531 on both machines; every Mac server ran under `caffeinate -i`. Other programs were open on the PC as usual. Raw outputs, scripts and the session's notes are kept outside the repository, beside those of earlier sessions.

*What a trip costs on the wire.* In b12774, `GGML_RPC_DEBUG=2` prints nothing in the host's llama-server, also at `-lv 4`. Only `rpc-server` prints, one line per command it receives, on stderr and without times. So each line was stamped with its arrival time on the worker, and a small relay on the PC stamped every command llama-server sent and every reply chunk. The relay cost nothing measurable: 23.8 ms per trip on loopback against 24.0 without it. On the pair the Mac's rpc-server ran with `GGML_RPC_DEBUG=2`, printing a line for every command; what that printing cost was not measured. Q4_0 at 7 / 50 / 9 with llmpool's arguments, seeded code and prose, 3 × 200 tokens each:

| Per trip | Pair, code / prose | Loopback CPU worker, Qwen3-1.7B (one token per trip) |
|---|---|---|
| Commands sent | 11: 9 SET_TENSOR (about 170 KB, mostly two 80 KiB activations), 1 GRAPH_RECOMPUTE, 1 GET_TENSOR | 7: 5, 1, 1 |
| Commands that wait for an answer | 1 (GET_TENSOR) | 1 |
| Reply | 81,928 bytes, 2.5 ms from first to last byte | 8 KiB |
| Host's wait for the worker, median | 139.19 / 139.53 ms | 16.48 / 15.72 ms |
| Worker's compute (graph command to data ready), median | 132.41 / 131.46 ms | 16.37 / 15.60 ms |
| Wait minus compute, trip by trip: link and RPC software | median 6.64 / 6.76 ms, mean 18.68 / 21.47 ms, 90th percentile 70.9 / 76.1 ms; over 20 ms in 23% / 30% of trips | 0.11 / 0.12 ms (difference of the two medians) |
| Host's time between the reply and the next request, median | 174.78 / 174.33 ms | 7.85 / 10.93 ms |
| Whole trip, median | 316.96 / 316.44 ms | 24.21 / 26.66 ms |

On the pair the host's wait and the worker's compute medians come from different sets of trips (155 seen by the relay, 170 by the worker), so the wait minus compute row pairs them trip by trip rather than subtracting the medians. Pings to the Mac during generation: median 2 to 3 ms, 90th percentile 12 to 118 ms, none lost. On Metal the graph command returns in a median 8.33 ms (code) and 8.21 ms (prose), and the wait for the GPU lands inside GET_TENSOR, which is why the worker's compute is timed to the moment the data is ready.

What this shows (measured): a trip is one round trip. The relay handed the nine SET_TENSORs on without waiting, in 0.2 ms; their time on the wire falls inside the host's wait. The crossing, the wait beyond the Mac's compute plus the 2.5 ms for the reply to arrive, is about 9 to 11 ms of a 316 ms trip at the median, about 3%, and about 21 to 24 ms on average, about 7%; it varies widely from trip to trip. On loopback RPC adds about 0.1 ms. By medians the trip is about 42% the Mac's compute and about 55% the PC's own work between reply and request. So the link takes about 3% of a typical trip and about 7% on average, and a cable could not make the pool much faster. A cable was not tested.

Inferred, not measured: by the 2026-11-30 single-layer timings, the Mac's 50 layers should take about 105 ms for four tokens (132.41 / 131.46 measured), and the PC's 9 processor layers, its card's layers and the three drafted tokens about 140 ms (174.78 / 174.33 measured). That would put the 30 to 60 ms per trip that device timings never explained inside the two machines rather than on the link. The trip-by-trip crossing weakens this: about 21 to 24 ms on average, and over 20 ms in 23 to 30% of trips, so that conclusion is weaker than the medians alone suggest.

*llmpool against llama.cpp by hand and stock.* The Q4_0 file, the same session, interleaved A, B, A, B, C, A, B, C, one fresh Mac server process per load. A: llmpool's defaults, plain config. B: `ggml-rpc-server -H <Mac> -p 50052 -c` on the Mac and llama-server on the PC with the exact arguments llmpool used in the A load before it. C: stock llama.cpp, `ggml-rpc-server -H <Mac> -p 50052` without `-c`, and `llama-server -m ... --rpc ... -c 8192 -dev RPC0,CUDA0 -ngl 50 -ts 43,7` (C2: 51 and 44,7). The Mac was given the same layers as in A, never llama.cpp's own 1 GB margin, and `-dev RPC0,CUDA0` kept the same layers on the same devices; everything else was llama.cpp's default (no drafting, four slots, checkpoints on). Each load: one uncounted warm-up, the `llmpool bench` request five times, the code and prose prompts (3 × 200 tokens, thinking off), and the long prompt twice. The long prompt is the same text as on 2026-11-30 and 2026-12-01, which llama-server counts as 1,030 tokens.

| Load | Split | Bench, tok/s | Code, tok/s | Prose, tok/s | First token | 1,030-token prompt, tok/s | Start to ready |
|---|---|---|---|---|---|---|---|
| A1, llmpool | 7 / 43 / 16 | 6.90 (6.68 to 7.59) | 9.28 (8.31 to 9.73) | 4.75 (4.70 to 5.20) | 5.93 s | 31.13, 31.55 | 46.3 s |
| B1, by hand | 7 / 43 / 16 | 6.68 (4.78 to 7.34) | 8.42 (8.39 to 9.23) | 3.07 (3.00 to 3.43) | 5.88 s | 26.24, 31.86 | 35.8 s |
| A2 | 7 / 43 / 16 | 6.21 (5.54 to 7.59) | 9.19 (8.89 to 9.36) | 4.24 (3.88 to 5.20) | 6.06 s | 28.82, 31.35 | 54.9 s |
| B2 | 7 / 43 / 16 | 6.89 (5.64 to 7.08) | 8.73 (8.46 to 9.23) | 4.63 (4.53 to 5.17) | 5.93 s | 31.20, 31.43 | 38.9 s |
| C1, stock | 7 / 43 / 16 | 3.72 (3.46 to 3.82) | 3.48 (3.43 to 3.61) | 3.59 (3.28 to 3.77) | 10.43 s | 42.04, 42.96 | 107.3 s |
| A3 | 7 / 44 / 15 | 6.76 (5.73 to 7.13) | 9.27 (8.58 to 9.27) | 4.79 (4.74 to 5.54) | 5.58 s | 32.38, 33.49 | 54.4 s |
| B3 | 7 / 44 / 15 | 6.74 (5.98 to 7.69) | 9.27 (9.11 to 9.39) | 4.83 (4.15 to 5.54) | 5.56 s | 33.17, 33.37 | 36.9 s |
| C2 | 7 / 44 / 15 | 3.81 (3.78 to 3.90) | 3.78 (3.77 to 3.80) | 3.79 (3.71 to 3.81) | 8.49 s | 44.15, 46.15 | 106.2 s |

Bench is the median of five runs; code and prose the median of three, with ranges; first token the median over the bench runs. `llmpool bench` itself, in the A loads: 6.63, 6.16 and 6.86. In loads A1 and A2 `llmpool start` printed 3296 MiB free on the card with 1024 MiB kept spare, and for the Mac 12123 MiB free with 2651 MiB kept spare and 12.0 GB of memory really free.

llmpool against the same command by hand: a tie on every measure (bench 6.21 to 6.90 against 6.68 to 6.89, code 9.19 to 9.28 against 8.42 to 9.27), except B1's prose (3.07 tok/s, 619 ms per trip against 395.98 to 438.48 in the other A and B loads), which B2 and B3 did not repeat and which nothing on either machine explains. llmpool took 10 to 18 s longer to start, which includes its plan, and cost nothing while generating. llmpool against stock llama.cpp at the same split: 1.63 to 1.85 times faster on the bench prompt (6.21 to 6.90 against 3.72 to 3.81), 2.4 to 2.7 times on code (9.19 to 9.28 against 3.48 to 3.78), 12 to 33% on prose (4.24 to 4.79 against 3.59 to 3.79), and a first token 2.43 to 4.84 s sooner. Stock read the long prompt faster: by medians 43.56 against 31.45 tok/s, 38% faster, with ranges of 42.04 to 46.15 against 28.82 to 33.49. Stock took 106.2 and 107.3 s to become ready, about 2.8 times as long as B.

Inferred, not measured: that stock's faster prompt reading is the price of `--no-host` and `-ub 128`, both measured in earlier sessions to slow prompt reading; that its longer load comes from running the Mac's rpc-server without `-c`, so that its share crossed the hotspot each time; and that what llmpool adds on this pair is the choice of settings and split, which anyone can type by hand once they know them. Three loads of llmpool, three by hand and two of stock, one session, one pair.

*The 13.1 GB file against the 16.1 GB file, quality.* `llama-perplexity` through the pool at 7 / 41 / 18, 18 windows of 512 tokens from the same local text as on 2026-12-01, Q4_0 as the `--kl-divergence-base`. Q4_0: perplexity 10.5988 ± 0.44202 (its first six windows match the 2026-12-01 f16 run's to two decimals). Q3_K_XL: 10.501312 ± 0.435579. In the KL pass, where Q4_0 scored 10.592005 ± 0.441233, Q3_K_XL's ratio to it was 0.991438 ± 0.006164, so no worse by perplexity; mean KL divergence 0.068632 ± 0.002199 (median 0.036773, 99th percentile 0.566641, maximum 3.582808); the same top token as Q4_0 86.623 ± 0.502% of the time; RMS Δp 5.957%. The smaller file picks a different most-likely token about one time in seven, which perplexity on this text does not show. The 14 to 14.5 GB file was not measured (not on disk).

*The two files' speed with llmpool's defaults.* Q3_K_XL, two loads (8 / 56 / 2 and 8 / 55 / 3, drafts of five): bench 10.15 and 9.15, code 17.04 and 15.72, prose 7.34 and 6.42 tok/s, first token 2.5 and 2.6 s, long prompt 68 to 76 tok/s. Q4_0, four loads in the same session: the three A loads above, with 43, 43 and 44 layers on the Mac, and one at 7 / 46 / 13 about 1.5 hours apart from them, so these ranges mix splits: bench 6.21 to 7.11, code 9.19 to 10.20, prose 4.24 to 5.18, first token 5.1 to 6.1 s, long prompt 29 to 37 tok/s. The smaller file was at least 54% faster on code and 24% on prose, beyond the spread.

*A `-secret` worker against the real rpc-server.* The same split as load A3 above, 80 minutes later: bench 6.82, code 9.02, prose 4.61 tok/s, against 6.76, 9.27 and 4.79 plain. A tie, as on 2026-11-30.

*The supervisor with a worker lost mid-answer* (c318531, `"supervise": true` in the config, Q4_0 at 7 / 44 / 15). The Mac's rpc-server was killed with `pkill -9` while a prose answer was streaming. llama-server on the PC ended within 3 s and the client saw a connection reset; the answer in flight was lost. `status` said it was restarting and waiting for the worker, whose address was not answering, and `bench` failed with "llama-server stopped because a worker stopped answering. Start `llmpool worker` again ..., then run `llmpool stop` and `llmpool start`". The worker was started again by hand 35 s after the kill. The supervisor then planned (the same split), loaded, and the pool answered 116.7 s after the kill was sent, 81.6 s after the command that restarted the worker; bench afterwards 6.77 tok/s. With a Mac worker the supervisor waits at least 60 s after a failure before it reloads. The worker was answering again 23 s before that wait ran out, so 23 s of the recovery was the fixed wait; the rest was planning and loading. An earlier try, whose answer had finished before the kill, showed that an idle pool does not notice a dead worker: llama-server stayed up and `status` said ready until the next request, which the test sent 20 s later, failed. Recovery in that try took 134.6 s. Two tries, one pair.

*A request in flight when the worker's machine sleeps* (c318531, supervised; this one worker ran without `caffeinate` and without `-awake`). A prose answer was streaming at about 6 tok/s when `pmset sleepnow` was sent to the Mac over SSH. The Mac's power log shows it going to sleep. For about 23 s llama-server stalled while `status` said ready and the Mac's address went on answering ping, with a TTL of 32 where macOS answers with 64. Then llama-server ended with `Remote RPC server crashed or returned malformed response`, and the client's connection was reset with the answer lost. The Mac was on mains with wake-on-network on (`womp 1`). Its power log shows a "DarkWake ... wifibt" 28 s after it went to sleep, as the test's own SSH login arrived; whether the pool's traffic alone would have woken it was not shown. Its rpc-server did not recover: it held its share of the model, the Mac at 14% free, on a connection to the PC's llama-server, which had ended. The supervisor reported "it takes connections but does not answer. Start `llmpool worker` again on that machine" and had not reloaded in the 38 s it was watched, which is less than its own 60 s wait. Stopping the worker by hand brought the Mac straight back to 78% free. This is the stuck state recorded after the sleep of 2026-12-01, this time named in `status`. Inferred, not measured: that the pings were answered by the Wi-Fi chip for the sleeping Mac, and that llmpool cannot recover from this by itself, since the worker has to be restarted on its own machine. One try.

Not tested in this session: the 14 to 14.5 GB file, any cable or third machine, the Mac as host, and anything on home Wi-Fi.

**The Mac as host, by hand** (2026-12-12, over 37 minutes). The pair over the hotspot, llama.cpp b12774, the Mac on mains with 78 to 81% of its memory free before every load. llmpool does not plan for a Mac host, so this was llama.cpp by hand. On the PC: `ggml-rpc-server -H <PC> -p 50052 -d CUDA0,CPU -t 12`, without `-c` because the PC's disk has no room for a cache; Windows asked once to let it through the firewall. On the Mac: `llama-server --rpc <PC>:50052 -dev RPC1,RPC0,MTL0 -ngl 99 -ts <split> --load-mode none --cache-ram 0` with llmpool's own generation arguments (`--ctx-checkpoints 0 -fit off -c 8192 -ub 128 -np 1 --spec-type draft-mtp --spec-draft-p-min 0`, and drafts of five on the smaller file). `--load-mode none` because a Metal host that memory-maps the file keeps all of it resident; `--cache-ram 0` to keep the prompt cache out of the Mac's memory. The device order asks for the PC's processor first, its card next and the Mac last, so that the last layers and the sampling are on the host. llama-server does not print which layer went where at its usual log level, so the placement is as asked for, not confirmed; the memory agrees with it (16.1 GB file: the PC's card 1.5 GB fuller, the PC's worker 5.6 to 5.8 GB, the Mac's llama-server 10.4 GB). A watchdog on the Mac would have stopped the server at 4% of memory free; it never fired. The requests are those of the race above, sent from the PC through an SSH tunnel, and the speeds are the server's own timings. The controls are llmpool c318531 with the PC as host, the same hour, with whatever split it chose.

| File | Host | Split | Bench, tok/s | Code, tok/s | Code, ms per trip | Prose, tok/s | First token | 1,030-token prompt, tok/s | Start to ready | Mac's memory free, loaded |
|---|---|---|---|---|---|---|---|---|---|---|
| Q4_0, 16.1 GB | Mac | 7 / 43 / 16 | 6.45 (5.70 to 6.73) | 8.56 (8.30 to 8.70) | 416.0 (414.9 to 435.7) | 4.66 (4.40 to 4.88) | 8.31 s | 20.67, 21.43 | 94.3 s | 7 to 10% |
| Q4_0, 16.1 GB | PC, llmpool | 7 / 46 / 13 | 7.88 (6.71 to 8.17) | 10.67 (10.66 to 10.96) | 332.9 (330.0 to 345.6) | 5.42 (5.38 to 6.16) | 5.34 s | 30.99, 34.50 | 54.8 s | 14 to 15% |
| Q3_K_XL, 13.1 GB | Mac | 8 / 56 / 2 | 8.71 (7.66 to 10.40) | 13.58 (11.66 to 14.43) | 349.0 (336.3 to 406.5) | 5.82 (5.81 to 6.44) | 2.35 s | 102.54, 105.19 | 27.1 s | 6 to 8% |
| Q3_K_XL, 13.1 GB | PC, llmpool | 8 / 55 / 3 | 9.28 (8.71 to 10.74) | 12.08 (8.10 to 12.71) | 401.6 (364.1 to 614.5) | 6.70 (2.98 to 6.79) | 2.70 s | 72.00, 72.97 | 46.1 s | 15 to 16% |

Split is layers on the PC's card / on the Mac / on the PC's processor. One load per row; medians of five (bench) and three (code, prose) runs, with ranges.

The 16.1 GB file: with the Mac as host every measure was worse than the control. Code 20% slower (trips 25% longer), prose 14%, the bench prompt 18%, the long prompt read 36% slower, the first token 3 s later. The splits differ, and that is part of the result: as a worker the Mac took 46 layers from llmpool and kept 14 to 15% of its memory free, while as host it was down to 7 to 10% with 43, so being the host costs the Mac memory that would otherwise hold layers. Against the same 7 / 43 / 16 split with the PC as host the session before (loads A1, B1, A2 and B2 above: code 8.42 to 9.28, prose 4.24 to 4.75 leaving B1's aside, long prompt 26 to 32, first token 5.9 to 6.1 s), the Mac as host tied on generating and was slower to read a prompt and to start answering. The test was to be dropped unless code trips came in at least 5% under 346 ms, which is 329 ms; they took 416. So on this pair the host stays the PC.

The 13.1 GB file, which leaves two or three layers on the PC's processor: generating was about a tie (code ranges overlap; the control had one slow run in code and one in prose), and both were under the PC-host loads of the session before (code 15.72 and 17.04, prose 6.42 and 7.34). The Mac as host read the long prompt 43% faster and was ready in 27 s, and it left the Mac with half the free memory. Why the prompt is read faster was not looked into.

A same-session control at 7 / 43 / 16 was tried twice, 2 minutes apart, and both failed. By then the hotspot link had gone bad: pings to the Mac took 7 to 128 ms where 2 to 3 is usual. The first load ended after 37 s with `Remote RPC server crashed or returned malformed response`; the second took 600 s to become ready and lost its connection in the fifth bench run. Nothing measured later than a minute before the first of them is used here, and what made the link slow was not found.

Not tested: `llmpool start` on a Mac (still untested), the PC's worker with other thread counts than 12, other device orders, a cache on the PC's worker (`-c`), and a second load of anything.

**Larger contexts, and a first tool call** (2026-12-13). The pair over the hotspot, llama.cpp b12774, llmpool c318531 with a plain config in which only `"ctx"` changed, the 16.1 GB Q4_0 file, the Mac on mains with 78 to 82% of its memory free before each load. Another program was open on the PC throughout; the card had 0.9 GB in use before each load, and the PC 5.4 to 9.0 GB of memory available. The requests are those of the race above. One load per row.

Before these loads the link was checked again, an hour after the two failed loads above: a 200 MB transfer from the Mac ran at 47.5 MB/s, where 51 is usual, while pings on the idle link were still slow (median 39 to 48 ms). All three loads below were ready in under a minute. So slow pings on an idle link do not by themselves show a bad link, and what made those two loads fail is still not known.

| Context | Split | Bench, tok/s | Code, tok/s | Code, ms per trip | Prose, tok/s | First token | 1,030-token prompt, tok/s | Start to ready | Mac's memory free, loaded | PC's llama-server |
|---|---|---|---|---|---|---|---|---|---|---|
| 8,192 | 7 / 48 / 11 | 7.45 (6.75 to 8.61) | 10.46 (10.14 to 10.77) | 345.8 (342.1 to 357.0) | 5.86 (5.80 to 5.88) | 4.87 s | 39.01, 39.47 | 59.3 s | 12 to 14% | 7.3 GB |
| 16,384 | 6 / 45 / 15 | 6.18 (6.11 to 7.04) | 8.53 (8.23 to 8.62) | 419.6 (409.4 to 439.8) | 4.66 (4.56 to 4.93) | 5.68 s | 33.38, 33.76 | 54.0 s | 14% | 8.1 GB |
| 32,768 | 6 / 39 / 21 | 6.09 (5.27 to 6.43) | 8.45 (8.12 to 8.91) | 428.0 (406.2 to 445.8) | 5.31 (4.56 to 5.58) | 6.95 s | 25.61, 26.85 | 50.8 s | 16 to 17% | 9.8 GB |

Split is layers on the PC's card / on the Mac / on the PC's processor, as `llmpool start` chose it.

What a larger context cost here: room for it is taken from the devices, so layers move to the PC's processor. At 16,384, four layers moved (one from the card, three from the Mac) and code was 18% slower, prose 20%, the bench prompt 17%, the long prompt read 14% slower and the first token 0.8 s later. At 32,768, six more left the Mac. Generating was no slower than at 16,384 (the ranges overlap), but the long prompt was read 33% slower than at 8,192 and the first token came 2.1 s later, and the PC was left with 0.8 to 2.4 GB of memory available.

Not measured: a context that is actually filled. Every prompt here was under 1,100 tokens, so this is the cost of reserving the room, not of using it. By arithmetic only: at the 26 to 39 tok/s at which these loads read a prompt, a 10,000-token prompt would take about 4 to 6.5 minutes to read the first time.

*A tool call*, on the 32,768 pool. One function, `get_weather(city)`, and a question about the weather in one city, with the instruction to use the tool. Through `/v1/chat/completions`, thinking off: a structured call came back, `finish_reason` `tool_calls` with `get_weather` and the city as its one argument, in 17.8 s (284 prompt tokens read at 24.5 tok/s, 26 generated at 9.07 tok/s). With the tool's result sent back, a one-sentence answer that gave the temperature and the conditions from that result took 4.5 s. Through `/v1/messages`, the Anthropic-style route, thinking on: a `tool_use` block with the same input and `stop_reason` `tool_use`, in 23.1 s for 320 input tokens. Without a tool, `/v1/messages` and `/v1/responses` each answered in their own format but spent all 64 tokens the test allowed on thinking, so no final text came back; that is the test's budget, not the route. One request each. No agent program was connected to the pool, so agent jobs stay untested.

**An agent program on the pool: Claude Code** (2026-12-13). The pair over the hotspot, llama.cpp b12774, llmpool c318531 (the test build of commit c318531) with a plain config at `"ctx": 32768`, the 16.1 GB Q4_0 file, one load. Split 6 / 43 / 17, ready in 59 s. The Mac was on mains with 83% of its memory free before the load and 9 to 11% while loaded; its swap did not change. The PC was short of memory: 5.5 GB available before the load and 0.6 to 1.5 GB while loaded, with llama-server at 8.0 to 8.5 GB. Every speed in this note was taken in that state.

The agent program was Claude Code 2.1.332, run without a person at it (`claude -p`) in an empty folder outside the project, with a fresh settings folder, pointed at the pool's Anthropic-style route (`/v1/messages`) by `ANTHROPIC_BASE_URL`. The task: read a 7-line text file in that folder and say how many lines it has. That needs one tool call (Read) and has one right answer.

*As shipped, it failed.* Every request came back from llama-server as HTTP 500, `Jinja Exception: System message must be at the beginning.` After the user's message Claude Code sends a second message with the role `system`, describing the folder and the machine, and this model's chat template refuses a system message that is not first. Six requests, six failures, then stopped by hand. Three settings were tried against a stand-in server, not the pool: `CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS=1`, a model name of our own in `ANTHROPIC_MODEL`, and `CLAUDE_CODE_FORCE_MID_CONVERSATION_SYSTEM=0`. The message was sent with each.

*Through a relay, it worked.* The relay is a 70-line Python script written for this test and is not part of llmpool. It sits between Claude Code and the pool, moves that one message to the end of the request's own `system` list, and passes everything else through unchanged. One run per row:

| Claude Code started with | Opening prompt | Read in | Tool call arrived | Second request | Answer | Total |
|---|---|---|---|---|---|---|
| `--tools Read` | 2,740 tokens | 95.0 s (28.8 tok/s) | 110.5 s | 41 tokens read, 6.2 s | 7 lines, correct | 117.0 s |
| its default tools | 20,996 tokens | 797.6 s (26.3 tok/s) | 824.3 s | 41 tokens read, 20.3 s | 7 lines, correct | 845.1 s |

Token counts, reading times and the second request are llama-server's own figures from the pool's log; the time to the tool call and the total are from Claude Code's event stream, counted from the start of the program. Both prompts fitted in 32,768 with nothing truncated; the default one would not fit in 16,384. The second request carries the tool's result, and in both runs only 41 tokens of it had to be read, so the long prompt is read once per conversation. Generating ran at 8.1 and 7.8 tok/s in the first run (88 and 34 tokens) and at 5.6 and 4.4 tok/s in the second (119 and 72 tokens).

So with its default tools, Claude Code's first answer on this pool came 14 minutes after the question, nearly all of it spent reading the prompt once. Limited to one tool it came in under 2 minutes. In the second run the model's reasoning text before its final answer was about a translation nobody had asked for; the answer itself was right.

Not tested: a task with more than one tool call, a longer conversation, writing a file or running a command, any other agent program, and the same runs on a PC with memory to spare.

**The newer commands on the real pair** (2026-12-13 and 14, one session). llmpool b8d195f on both machines, built from that commit, llama.cpp b12774, the pair over the hotspot, the Mac on mains with 71 to 77% of its memory free before each load. Three loads. During the load of the 16.1 GB file the PC was short of memory, 1.1 to 2.0 GB available against 9.2 GB before it, so its speeds were taken in that state.

*What holds memory.* On the PC, `llmpool worker -allow` listed one entry at start: the Windows desktop itself, up to 0.5 GB, marked as not closable. The card had 512 MiB in use, and by Windows' own counters no other program held the 100 MiB the list asks for (the largest held 76 MB). On the Mac no program held the 300 MiB asked for there, so a stand-in was started: a perl process holding 1.2 GB. With the Mac's worker started with `-allow` and the host's address, `llmpool plan` on the host showed under the plan `Programs holding memory on mac: perl up to 1.2 GB, worth up to about 6 layers`. With the worker started without `-allow` the plan had no such section. With `-allow` and `-secret` it had it again.

*`-close`.* Tried only on programs started for the test, never on a program in use. On the PC, two small windows written for this, one that closes when asked and one that refuses: the worker printed `lpt-closes closed.` and `lpt-refuses is still running and was left so.`, and the second was in fact still running. It then printed `Graphics memory in use: 0.5 GB before, 0.5 GB now`; these windows hold next to none. On the Mac, the perl stand-in, which has no window, was reported as still running and left. Not tested: closing a program that holds real graphics memory, so the freed amount has only been seen at zero.

*A smaller copy of the model.* The PC's model folder holds three files of the 27B model: Q4_0 (16.1 GB), Q4_K_M (16.8 GB) and UD-Q3_K_XL (13.1 GB). With Q4_0 as the model, `plan` and `start` named the 13.1 GB file as the faster choice. With the 13.1 GB file as the model they named nothing. With Q4_K_M they also named nothing, though both other files are smaller; why was not looked into. For Q4_0 at one moment and one split (7 / 40 / 19), the part that "fits on no device" was 4.6 GB by c318531, which divides the file evenly among the layers, and 4.2 GB by b8d195f, which reads the layers' sizes from the file.

*Ctrl+C during a load.* `llmpool start` ran in its own console window and got one Ctrl+C, sent by a helper program, not typed, 12 s after `Loading the model...`. It printed `llmpool: interrupted; everything this start had begun is stopped again` and ended at once. Afterwards the PC had no llama-server, local worker or link running and `llmpool status` said `Not running.` The Mac's worker was still up and idle, with the Mac at 71% free.

*`bench`.* One load of the 16.1 GB file at the default context, ready in 56 s, split 7 / 39 / 20. The Mac was at 71% free before it, with 11.4 GB really free by llmpool's reading, so it took fewer layers than in the earlier sessions.

| Command | Median, tok/s | First token | What it printed |
|---|---|---|---|
| `bench` | 6.88 (6.41 to 6.89) | 9.0 s | On run 1: `first run of this bench; if it is the first request since the pool loaded, it starts cold. It counts in the median.` |
| `bench -n 5 -max-tokens 80` | 6.43 (5.59 to 8.12) | 7.0 s | The request of the 2026-12-12 race, where llmpool's three loads gave 6.90, 6.21 and 6.76 at 7 / 43 / 16 and 7 / 44 / 15 |
| `bench -no-think` | 5.53 (5.28 to 6.15) | 5.6 s | `options: thinking off`, no reasoning line, answers of 82 to 91 tokens |
| `bench -prompt code -seed 1` | 5.25 (5.21 to 5.92) | 14.0 s | `options: prompt code; seed 1 for run 1, one more for each later run` |
| the same again | 5.07 (3.46 to 5.40) | 14.7 s | Run for run the same counts as the first time: 200, 199 and 200 chunks, and 118 of 243, 116 of 244 and 123 of 224 drafted tokens accepted |
| `bench -json` | 6.66 (5.80 to 7.47) | 10.2 s | One JSON object: each run's figures, `"first_run": true` on run 1, the medians, memory |

`bench` prints no text, so that the seeded bench repeats its text rests on those matching counts. The line about a cold first run is printed on run 1 of every bench, as its wording allows, not only on the first after a load. While loaded, llama-server's own memory on the PC was 8.8 GB and the Mac was at 16 to 22% free.

*A system message that is not first*, on the same load, through `/v1/chat/completions` with thinking off, one request each. System message first: HTTP 200, `Paris is the capital of France.` in 9.1 s. System message second, after the user's: HTTP 500, `Jinja Exception: System message must be at the beginning.` System message first and another later: HTTP 500, the same. So with this model the OpenAI-style address also refuses a program that sends a system message anywhere but first. It is the same limit Claude Code met in the note above.

*A model that fits on the PC's card*, with the Mac's worker still in the config: Qwen3 1.7B Q4_0, 1.06 GB. `start` printed `mac/MTL0 not needed` and `The model fits on this machine, so the workers are not used.` and was ready in 5 s. llama-server's command line had no `--rpc` (`-dev CUDA0 -ngl 29`), `status` listed llama-server alone, and no local worker or link ran. `bench`: 92.24 tok/s (91.82 to 92.72), with no drafting line. The Mac's worker was asked only what devices it has, and the Mac stayed at 77% free.

Not tested: `llmpool dedicate` on the real PC, which needs a restart.

**llmpool's own relay, on the PC alone** (2026-12-14). llmpool f4b744b, built from that commit, llama.cpp b12774, `"relay": true`, no workers, Qwen3 1.7B Q4_0 (1.06 GB), which fits on the card. 6.8 GB of the PC's memory was available before the load. One load. This shows that the relay starts, passes requests on and stops. It does not show that it cures the HTTP 500 in the two notes above, because this small model's own template accepts a late system message.

*Start and stop.* `start` was ready in 2 s and printed `relay: on; a system message that is not first in a chat request is moved to the start`. llama-server listened on a free port of 127.0.0.1 and the relay on the pool's usual address, also 127.0.0.1; neither listened on the network. `status` listed llama-server and the relay, at 14 MiB. After `llmpool stop` neither process was left, nothing listened on either port, and a request was refused.

*Requests through the relay*, over `/v1/chat/completions` with thinking off, one each: no system message, system message first, second, and first with another later. All four gave HTTP 200, in 0.05 to 0.50 s. The last two also gave HTTP 200 when sent straight to llama-server, so they say nothing about the move itself. A streamed answer came as 9 chunks from 0.03 to 0.10 s, too short to show much about streaming.

*With llama-server ended by hand behind it*, the relay stayed up and answered HTTP 502 in 0.02 s, with the cause in `relay.log`. Two faults showed. The 502 had an empty body, so the program that gets it is told nothing. And `status`, which did say `llama-server NOT RUNNING`, went on to say the address `is still loading`. 25 s later nothing had restarted llama-server, as expected without `"supervise"`.

Not tested: the relay on the pair or with the 27B model, Claude Code through it, and what it costs in speed. The Mac was not reachable, so no pool test ran.

**A draft layer llama.cpp cannot use** (2026-12-16). On the PC alone, llama.cpp b12774, llmpool built from the commit that adds this note. Qwen3 1.7B (Q4_0, 1.06 GB) has no draft layer. Started by hand with `--spec-type draft-mtp`, llama-server loaded the model, printed `context type MTP requested but model doesn't contain MTP layers`, and ended. A copy of that file was then given a metadata entry that llmpool reads as a draft layer and llama.cpp ignores. `llmpool start` switched drafting on, met that refusal, printed it, loaded the model again without drafting and was ready 4 s after it began; one chat request was answered. Not tested: a model with a real draft layer that llama.cpp cannot run, and the same with a worker, where `start` waits 10 s, or 60 s with a Mac, between the two loads.

**The relay on the real failure, and the API key** (2026-12-16). llmpool e3143c8, built from that commit, llama.cpp b12774, on the PC alone. The HTTP 500 comes from the 27B model's chat template, not its weights, so that template was read out of the Q4_0 file and given to Qwen3 1.7B Q4_0 with `"server_args": ["--chat-template-file", ...]`. `"relay": true`, `"api_key": true`, context 8,192, the default listen address, which only this PC can reach. One load, ready in 3 s. The PC was short of memory: 3.1 GB available before the load, 1.7 GB at the lowest.

*Where the system message stands*, over `/v1/chat/completions` with thinking off, one request each, sent straight to llama-server and then through the relay:

| Messages | Straight to llama-server | Through the relay |
|---|---|---|
| system first | 200 | 200 |
| system second | 500 | 200 |
| system first, another later | 500 | 200 |
| developer first | 200 | 200 |
| developer second | 500 | **500** |
| developer first, system later | 500 | 200 |

Every 500 was the same `System message must be at the beginning.` The relay cures it for the role `system`. The template refuses a late `developer` message too, and the relay of this build leaves that one where it is. On `/v1/messages` a late system message gave 500 straight and 200 through the relay, with and without a top-level system prompt.

*Claude Code 2.1.332 through this relay*, as shipped with `--tools Read`, the task of 2026-12-13, the key in its own environment variable: it ended normally after 15 s and no request failed. It did not do the task. The 1.7B model wrote the Read call as plain text, so no tool ran. To check that the relay made the difference, four Claude Code requests kept from 2026-12-13, each with `--tools Read`, were sent again with the answer cut to 30 tokens: all four gave 500 straight and 200 through the relay. A fifth, from a run with `--bare`, gave 200 both ways; its late system message is empty.

*The API key.* `start` said that the pool asks for a key and named the file that holds it; `llmpool status -show-key` printed it. On both chat routes, straight and through the relay: no key 401, a wrong key 401, the key as `Authorization: Bearer` 200, the key as `x-api-key` 200. `/health` answered 200 without a key. `status` and `bench` worked with the key on. The built-in chat page opened without a key, said `Access denied` and offered a button to enter one; none was entered.

*Speed and streaming.* `bench`: 93.63 tok/s (93.62 to 93.73), first token after 0.44 s, through the relay. A streamed answer of 158 chunks came with a median gap of 10.4 ms straight and 10.5 ms through the relay, none held back.

*With llama-server ended by hand behind the relay*, the two faults of the note above are gone. The 502 carried a JSON error in the shape of each route, and `status` ended with ``is not answering: llama-server is not running. Run `llmpool stop`, then `llmpool start`.`` After `stop` no process was left and neither port was listening.

Not tested: the relay with the 27B model itself or on the pair, a tool call completed through it, the key with a pool that other machines can reach, and a state folder whose path has spaces.

*Why Q4_K_M got no suggestion on 2026-12-14*, read from the files' metadata, no load: the Q4_K_M file gives its base name as `Qwen_Qwen3.8`, the other two as `Qwen3.8-27B`, and b8d195f asked for the same name. Architecture, layer count (65) and size label (27B) agree in all three. Since af48973 `plan` takes those as enough for a maybe, and names the Q4_0 file as `Possibly faster`.

**An interrupt while `start` and `plan` wait for a worker** (2026-12-16). On the PC alone, llama.cpp b12774, llmpool 3fce93a beside 4f5d0c7, the build before the change, each built from its commit. Loopback addresses only, a state folder of its own for each run, no model loaded: every run was interrupted before the load. A helper program started llmpool in a new process group and sent it one Ctrl+Break 6 s later, which llmpool takes as it takes Ctrl+C. Nobody typed it, and it reached everything llmpool had started as well. Each case ran once per build.

*A worker that accepts the connection and never answers*, a listening socket standing in for one. 3fce93a: `start` ended less than 0.1 s after the interrupt and `plan` at once, its time not noted. `start` printed `interrupted; everything this start had begun is stopped again`. Nothing was left running and no state file was left. 4f5d0c7: `start` ended without a line and left nothing running.

*A worker of this machine's own started, and a second worker absent.* 4f5d0c7 left the first worker's rpc-server running and `state.json` behind after the interrupt. 3fce93a ended 0.1 s after it and left neither.

Not tested: an interrupt that reaches llmpool alone, as over SSH, which the unit tests cover; an interrupt while llama.cpp's fitter runs; the same on a Mac.

**Worker commands on the real pair, no model loaded** (2026-12-19). llmpool c168abb on both machines, built from that commit, llama.cpp b12774, the pair over the PC's 5 GHz hotspot. The Mac was charging, at 63%, with 67% of its memory free. The PC had 2.4 GB of memory available, which is short, but no model was loaded at any point. Every check ran once. The Mac's worker ran with `-listen 0.0.0.0:50052` and `-allow` with the PC's address. For the build and secret checks it also had a home folder of its own, so the secret the Mac already had stayed as it was; its checksum was the same afterwards.

*llmpool's unit tests on the Mac.* The tests of c168abb were compiled on the PC for the Mac with `go test -c` and run there before any worker started, in a folder of their own: 153 passed and none failed, in under 25 s with the copying. They include the tests for telling a running process from one that has ended, for `stop` waiting for the supervisor, and for loading a model again without drafting.

*`doctor`.* With the Mac's worker down, `doctor` on the PC gave two `not ok` lines for the Mac and ended with 1: no answer on UDP 50051, and on TCP `refused the connection at once: the machine was reached, and nothing listens on that port`. `doctor -host` on the Mac said that no worker answers there, passed the line about the host's address, and ended with 1. With the worker up, both gave `ok` for every line about it and ended with 0. On both machines the line for llama.cpp itself read `skipped`, `its build was not recorded`: both copies were installed before llmpool wrote the build down.

*The build a worker names.* Because the installed copy has no record, the worker ran from two copies of the Mac's llama.cpp folder with a record written in by hand, `b12774` in one and `b12000` in the other. The programs in both were the same b12774. With `b12774`, `find` and `init -yes` on the PC listed the Mac with no remark, and `doctor` said `answers on UDP 50051 as "mac", on llama.cpp b12774`. With `b12000`, all three said `runs llama.cpp b12000, but this llmpool needs b12774, and machines on different builds refuse each other`, and named `llmpool setup -force` on that machine. `doctor` counted it as `not ok`. `init -yes` printed the line and added the worker all the same.

*An older llmpool on one side.* b8d195f is from before a worker named its build. Its `find` on the PC listed a c168abb worker. A b8d195f worker on the Mac was listed by c168abb's `find`, and `doctor` passed it with `answers on UDP 50051 as "mac"` and no word about a build. b8d195f has no `doctor`.

*The secret*, in this order, each start on the Mac and each `doctor` on the PC:

| Step | Result |
|---|---|
| `worker -secret`, the first start | Printed its line with the secret. `doctor`: `the encrypted handshake succeeded with the secret in llmpool.json` |
| `worker -new-secret` on the same address while that worker ran | `bind: address already in use`, then `The secret was not changed. Stop the worker that runs on this port first, then start again with -new-secret`, exit 1. The secret file's checksum was unchanged and the running worker still passed the handshake |
| `worker -secret -show-secret` with no `-listen`, that worker still running | Printed `This worker's secret, for its line in llmpool.json on the host:` with the same secret. It was ended after 5 s |
| `worker -new-secret` with the worker stopped | Printed a different secret. `doctor` with the old one: `not ok`, `the worker closed the link, most likely because "secret" in llmpool.json is not the one it printed`. With the new one the handshake succeeded |
| `worker -secret` again | Printed no secret and said that `-show-secret` prints it again. The handshake with the new secret still succeeded |

In the third step the second worker did start, on 127.0.0.1:50052, beside the one on 0.0.0.0:50052: macOS let both listen.

*A fault found and fixed: `-new-secret` beside a worker on another address.* Found later the same day, each case run once, with real llmpool workers and no model. With c168abb: on the Mac, charging, a `-secret` worker ran on 0.0.0.0:50052, and `worker -new-secret` with no `-listen` was started with the same home folder. It was not refused. macOS gave it 127.0.0.1:50052. It replaced the secret file, printed `This worker has a new secret: a host with the old one is refused until its llmpool.json has the line with the new one`, and ran as a second worker until it was ended 5 s later. The worker that was already running then still passed the handshake with the old secret. So that line was not true of it: the old secret goes on working until that worker is started again, and from then on the host's line no longer fits. The same happened in three more cases: on the Mac with the worker on [::1]:50052; on the PC with the worker on [::1]:50052; and on the PC with the worker on 127.0.0.1:50052 and `-new-secret -listen 127.0.0.2:50052`. It also happened on the PC with a socket that held 0.0.0.0:50052 without listening; with that socket on 127.0.0.1:50052 the command was refused with `The secret was not changed`. The PC's workers listened on loopback addresses only, so a worker on 0.0.0.0 is shown on the Mac alone.

With a5f6eee, built from that commit, the whole of this session was run again, once, the Mac charging at 82% with 69% of its memory free and the PC with 2.1 GB available. All four cases with a worker were refused: `something on this machine already answers on port 50052, at 127.0.0.1:50052`, or `at [::1]:50052` where the worker listened there, then `The secret was not changed. If that is a worker, stop it first, then start again with -new-secret`. The secret file was the same afterwards, no second worker started, and on the Mac the worker on 0.0.0.0 still passed the handshake with its secret. The Mac's unit tests from a5f6eee: 154 passed and none failed, and the new test's [::1] half ran there and was not skipped. Of the other worker checks, 29 of 30 were ok. The one that was not is the script's: for `-new-secret` on the running worker's own address it looked for the old sentence, `Stop the worker that runs on this port first`; the command was refused with the new sentence, exit 1, and the file unchanged. Not run with a5f6eee: a port that is held without answering, which a dial cannot find, and a real worker on 0.0.0.0 on the PC.

With c5331b1, built from that commit, the session was run once more, the Mac on mains and fully charged with 69% of its memory free, the PC with 2.9 GB available. The Mac's unit tests: 156 passed and none failed. `doctor` read as before, with the worker down and up, and the four `-new-secret` cases were refused again. Of the worker checks, 29 of 30 were ok. The one that was not: the first `find` on the PC, run straight after the Mac's worker had started, printed `No workers answered`. `init`, run next, listed the Mac, and so did the three later `find`s of that run. Repeated afterwards: six fresh worker starts with each of c5331b1 and a5f6eee, each followed at once by `find`, and the Mac was listed every time, in 2.0 s. So `find` missed a worker that had just started once in seven such starts with c5331b1 and in none of seven with a5f6eee. The cause was not found. Not shown by this run: a worker that waits more than 20 s for rpc-server to start; the permissions of a new log file, since none was written without a load; a `local` worker on an address other machines can reach, and `"listen": ":PORT"`, neither of which the session's settings have.

With 9195d85, built from that commit, the session was run again, once, the Mac on mains and fully charged with 68% of its memory free, the PC with 3.3 GB available. The Mac's unit tests: 157 passed and none failed. `doctor` read as before, the four `-new-secret` cases were refused again, every `find` listed the Mac at the first try, and the worker's output had no line saying that it was still waiting for rpc-server. Of the worker checks, 31 of 32 were ok. The one that was not is the script's: a new check of log files that used a worker which never answers, so that llmpool opened no log at all. It was run again on its own, as below.

*`find` and a worker that has just started.* The same day, no model. Ten fresh worker starts with 9195d85, each followed by `find` once the worker's rpc-server was up: the Mac was listed at the first try all ten times, in 2.0 s. Then `find` was sent within about half a second of the worker's launch, six times with each build in turn. 9195d85, which asks twice, listed the Mac six times of six. c5331b1, which asks once, missed it five times of six, and a second `find` straight after listed it each time. So the second question finds a worker in its first moments. Whether that explains the one miss above is not shown, as that `find` came after the wait for rpc-server.

*Log files on the Mac.* llmpool makes log files only for what a host starts, so the Mac as a worker writes none. Checked without a load, in a throwaway home: a `-secret` worker on 127.0.0.1 with its rpc-server paused, a file `tunnel-NAME.log` left there as -rw-r--r--, and `plan`, which starts the encrypted link to that worker and so opens the file. With c5331b1 the file was still -rw-r--r-- afterwards, twice of two. With 9195d85 it was -rw-------, four times of four, the umask being 022. An interrupt ended the plan, its link and its llama-server each time. One earlier run with c5331b1 started no link within 4 s and is not counted. Not shown: a log file that llmpool makes new on the Mac, and the host's own logs after a real start there.

*An interrupt in `plan`.* On the PC, `plan` ran against the Mac's `-secret` worker in a console of its own, and a helper program sent one Ctrl+C to that console as soon as the process that carries the encrypted link was running. Nobody typed it, and it reached that process as well. `plan` printed `interrupted; the workers and links this plan started are stopped again`, no llmpool or llama.cpp process was left on the PC, and the Mac's worker passed `doctor` again. Which of its waits `plan` was in was not noted. On the Mac, `plan` ran against a socket on the Mac itself that takes a connection and never answers, with a real model file named. 6 s in it was still waiting, with `llama-server` as its child. `kill -INT` was then sent to llmpool alone. It ended within about 2 s, read once a second, printed the same line, and left no llmpool or llama.cpp process. `plan` loads nothing, so this was not the Mac as host.

*`-close` naming the worker's own terminal*, on the PC only. A worker on a loopback address was started from a copy of `cmd.exe` under a name of its own, with `-close` and that name. It printed `Not asked: this worker runs inside`, the name, `and closing it would end the worker too.` Both were still running 6 s later.

*The session again with 776f628, and what that commit adds.* 776f628 was on the branch `llmpool-model` when this ran. It is on main as 1ac796b, 8781fb4 and ea44bd6, with the same Go code. It adds `llmpool model` and rewrites the download that `setup` and `model` share. The two refusals below came with a3c3c36, which is on main. Both machines ran llmpool built from 776f628, llama.cpp b12774, no model loaded. The session was run in two halves: first everything that starts no llama.cpp program on the PC, then, once the PC's graphics card was free of other work, the rest. The Mac was on mains and fully charged, with 71% and then 69% of its memory free and 96 MB of swap. The PC had 4.2 GB and then 4.1 GB available. The Mac's unit tests: 175 passed, none failed and one was skipped, in both halves. `doctor` read as before, with the worker down and up. Of the worker checks, 31 of 31 were ok in the first half, with three steps left out because they open the PC's card, and 37 of 37 in the second, which had them: the PC's two `-new-secret` cases, the interrupt in `plan` on the PC, and `-close`. Every `find` listed the Mac at the first try, and the worker's output had no line saying that it was still waiting for rpc-server.

*Two refusals, on the Mac.* `worker -show-secret` with neither `-secret` nor `-new-secret` ended with 1 and `-show-secret needs -secret`. No rpc-server started, no worker was left, the secret file was the same afterwards and no secret was printed. With HOME unset, `status` ended with 1, `found no home folder for this account` and `Set HOME to a folder this account owns`. `version` still printed, ended with 0, and said that llama.cpp was `not looked for`. Neither command left a file where it ran or in a throwaway temporary folder.

*`setup` on the Mac, in a throwaway home.* `setup` printed `Downloading llama-b12774-bin-macos-arm64.tar.gz (16 MB)` and ended with 0 in 2 s. It left 62 files, 42 MB, and no `.part` file; its `llama-server` was byte for byte the one the Mac has installed, and `version` named `b12774 metal`. A second `setup` said that the folder `already holds llama.cpp` and fetched nothing. Interrupted once its download had reached 300 KB, `setup` ended with 130 and printed nothing. It left its staging folder `llama.part` with the partly fetched archive in it and no `llama` folder, and the next `setup` removed that and started from the beginning. So `setup` does not continue a download that was cut off. `model` does.

*`model` on the Mac, in the same throwaway home.* With no name, `model` listed its seven files, ended with 0 and wrote nothing. With the network denied to it by the system's sandbox, which was shown to refuse a plain connection, it printed the same. `model qwen3-1.7b-q4`, a 1,007 MB file, was interrupted at 30,049,987 bytes: it ended with 1 and `interrupted. The 28 MB downloaded so far are kept in` its `.part` file, `and the same command continues from there`. Run again, it printed `Continuing Qwen3-1.7B-Q4_0.gguf from 28 MB of 1007 MB` and was interrupted again at 50,643,909 bytes. The first 30,049,987 bytes of the file had the same checksum as before. The folder was then removed, and the Mac's disk had 545,648 MB free before and after.

A fault of the test script here, not of llmpool: on the first run of this check, the interrupt went to a shell that had started llmpool and not to llmpool itself. Two downloads of that file went on for about a minute after the check had removed its folder. They were ended by hand, nothing they fetched was kept, and how much they fetched was not measured. That run's download results are not counted. The script now starts llmpool directly and ends any download left over by name.

*`plan` on two builds.* With the PC's card free, `plan` for the 27B file at `"ctx": 32768` ran against the Mac's worker with a3c3c36 and with 776f628 in turn, twice each, the rounds about a minute apart. In the first round both builds put 6 layers on the card, 34 on the Mac and 26 on the PC's CPU. In the second both put 6, 35 and 25, and their outputs were the same byte for byte. All four printed the same free memory, 3,296 MiB on the card and 12,123 MiB on the Mac's Metal. The Mac's memory really free was 11.0, 11.2, 11.4 and 11.4 GB in the order run; a Mac worker keeps that reading for up to a second, so each figure may be that old. So the two builds chose the same split when asked at the same moment, and the one layer followed the Mac's memory. That is two rounds with one model at one context, and no more is shown.

*The load that did not run.* The 27B load at 32,768 with the relay and the API key was to follow in the same session on 776f628. It was started once and the test script's first check refused it, before the Mac was asked anything: the PC had 4.5 GB available, where the script asks for 5.0 before a load. With its usual programs open the PC had 3.6 to 5.3 GB available then, moving by several hundred MB within seconds. Nothing was loaded. The load ran later, on 2026-12-20, with most other programs on the PC closed; it is the next entry.

Not run with 776f628: a `model` download to its end, so neither its checksum nor its rename (one ran on the PC on 2026-12-20, as `sphr model`, in an entry below); a server that answers 429; `setup` and `model` on the PC.

Not tested in this entry: anything with a model loaded. The next entry has the relay and the API key on the pair. Two machines that really run different llama.cpp builds. `init` asking before it adds a worker, the names it skips, and two workers with one name. `-close` on a Mac, or naming a terminal a person opened. Ctrl+C typed by a person. `dedicate`.

**The pair with llmpool's relay and the API key, one load** (2026-12-20). llmpool 776f628 on both machines, built from that commit, which was on the branch `llmpool-model` when this ran and is on main as 1ac796b, 8781fb4 and ea44bd6, with the same Go code. llama.cpp b12774, the pair over the PC's 5 GHz hotspot, the 16.1 GB Q4_0 file at `"ctx": 32768` with `"relay": true` and `"api_key": true`, one load. llmpool chose 6 / 38 / 22 with `--no-host` and a batch of 128, said that the file's draft layer was on, and was ready after 79 s. The Mac was on mains and fully charged, with 75% of its memory free before the load, 12 to 13% once loaded and 9% at the lowest; its swap stayed at 96 MB. The PC had 7.7 GB available before the load, most other programs having been closed. While the model loaded it fell to 0.2 GB at the lowest, about 30 s in, and was under 0.3 GB for at most about 20 s. It had 0.6 GB at ready and 0.3 to 1.1 GB for the rest of the session, with llama-server at 8.7 GB (8.9 GB private) and the card at 3.4 of 4 GB. Every speed in this note was taken in that state. Windows' page file stayed at 16.3 GB allocated; its use rose from 0.1 GB to 2.5 GB at ready, with a peak of 6.2 GB, and C: had 23.9 GB free before and after. The no-model half of the session had passed on this build three times earlier in the session and was left out of this run.

Each of these ran once, with the key unless the row says otherwise:

| Check | Result |
|---|---|
| `status` | llama-server and the relay both `running`, the pool `ready` |
| Claude Code 2.1.332 as shipped, `--tools Read`, pointed at llmpool's relay | Read the 7-line file and answered 7 lines, correct, in 138.7 s. Opening prompt 2,740 tokens, read in 113.9 s (24.1 tok/s), nothing truncated; tool call after 133.4 s; second request 41 tokens read, in 2.8 s |
| No key, on `/v1/chat/completions`, `/chat/completions` and `/v1/messages` | HTTP 401 `Invalid API Key`, from llama-server asked directly and through the relay |
| A system or developer message that is not first, seven requests on two routes | llama-server asked directly: HTTP 500, `System message must be at the beginning`, seven of seven. Through the relay: HTTP 200 with the right answer, seven of seven |
| The same with that message first, two requests | HTTP 200 with the right answer both ways |
| `bench -n 2 -max-tokens 80` | 6.54 and 5.97 tok/s; prompt read at 21.9 and 22.4 tok/s; first token after 16.5 s and 7.6 s; 51 of 82 and 48 of 89 drafted tokens accepted. Both runs were all reasoning, with no answer inside 80 tokens |
| The relay's cost: one streamed request of 80 tokens, three times straight to llama-server and three times through the relay, in turn | First token after 2.10 s straight and 2.05 s through the relay; the whole request 15.34 s and 15.36 s (medians of three) |
| Who can reach the pool | Both of its ports listened on 127.0.0.1 only. Neither answered on the PC's hotspot address, from the PC or from the Mac |

On 2026-12-13 the same Claude Code task took 117.0 s through the test's own relay script, with the prompt read at 28.8 tok/s. That is one run each, on different days and splits. After `stop`, port 50052 was closed on the Mac on both loopback addresses and its hotspot address, both of the pool's ports were closed on the PC, and no llmpool or llama.cpp process was left on either machine. The worker's output had no line saying that it was still waiting for rpc-server.

An earlier start in the same session ended 22 s into loading, and the fault was the test script's, not llmpool's. Its watcher stopped the pool when the PC read 13 MB available, 5.8 GB ten seconds before, under a rule of 300 MB that pooled loads of this file have run below. `start` then printed `llama-server exited while loading` with its hint about the draft layer, which was not the cause. Its plan had been 6 / 40 / 20. Whether that load would have gone on is not known. The rule now asks for under 100 MB in three readings running, and in the load above it had nothing to stop.

Not tested: a second load, or any check more than once, so the bench has no median worth quoting. A wrong key, as opposed to none. Claude Code with its default tools through llmpool's relay, a task with more than one tool call, and a longer conversation. The same runs with the PC's usual programs open: with them it had 3.6 to 5.3 GB available before a load in that session.

**The first run under the new names, no model loaded** (2026-12-20). spareheadroom 0ee40e7 on both machines, built from that commit, which was main's head when the run began; the two lines of `model.go` changed on main since are dates in the text `sphr model` prints. llama.cpp b12774, the pair over the PC's 5 GHz hotspot. Both machines had been set up afresh under the new names earlier that day with `sphr setup`, and the model files on the PC had been moved into the new folder by renaming, none copied or changed. The tests ran a build of their own, not the installed program, and started the Mac's worker with `-listen 0.0.0.0:50052 -allow` and the PC's address, without `-secret`. The Mac was on mains with 71% of its memory free; the PC had 6.7 GB available and 0.8 GB of its card in use. Nothing was loaded, and `start`, `status` with a pool, `bench`, the relay and the API key were not run.

At that set-up the installed program, which reports itself as dev-127422f, was tried by hand on three commands, outside these tests and with no output among their raw files: `sphr find` on the PC listed the Mac as asking for a secret; `sphr doctor` on the PC was `ok` on all seven lines, the encrypted handshake with the secret in `sphr.json` among them; `sphr doctor -host` on the Mac was `ok` on all four.

| Check | Result |
|---|---|
| The unit tests on the Mac, in a throwaway home | 176 passed, none failed; `TestStopHelper` skipped, as on every run |
| `doctor` on the PC and `doctor -host` on the Mac, worker down | Both exit 1 and say why: no answer on UDP, and on the PC that the Mac was reached and nothing listens on the port |
| The same with the worker up | Both exit 0, every line `ok`; the PC's names the Mac as on llama.cpp b12774 |
| The worker checks: `find`, `init`, a worker on another llama.cpp build, `-secret`, `-new-secret` beside a running worker in five cases, the two refusals, Ctrl+C in `plan` on both machines, `-close` naming its own terminal, the mode of a log file | 39 of 39 in 140 s |
| `plan` on the PC against the Mac's worker, the 16.1 GB Q4_0 file at `"ctx": 32768`, twice | 6 / 38 / 22 both times, with 3,296 MiB free on the card, 12,123 MiB on the Mac and 12.2 GB there really free |
| After the stop | Port 50052 closed on the Mac on both loopback addresses and its hotspot address; no sphr or llama.cpp process left on either machine |

*The plan is the one the old name made.* The load of the same day, as llmpool 776f628, chose 6 / 38 / 22 from the same 3,296 and 12,123 MiB with 12.0 GB really free on the Mac, and printed the same notes: a batch of 128 making room for two more layers, about 4.9 GB of the model on the processor, the same three programs holding graphics memory on the PC. The wording differs in the name alone. Neither listed a program holding memory on the Mac, so the renamed question for that list has had nothing to show on the pair.

*The two names do not see each other.* The rename changed the question a host sends to find workers, so three of the worker checks now ask the opposite of what they asked before it, and that is what they found: a host built from b8d195f, from before the rename, did not list the new worker; a b8d195f worker was up, as its own host showed, and `sphr find` did not list it and `sphr doctor` said `no answer on UDP` for it. Every machine in a pool has to run the same side of the rename.

*The Mac's own secret was left alone.* Every `-secret` and `-new-secret` in the checks ran in a throwaway home, and the hash of the secret file made when the Mac was set up that day read the same before and after.

*Which folder the PC used.* From 2026-12-20 the program's folder on the PC is `%LOCALAPPDATA%\spareheadroom`, and this run read llama.cpp and the model file from it; earlier runs used the old name's folder. The one file the run left there is an empty `tunnel-mac.log`, from the checks that start an encrypted link.

Not tested under the new names: a model loaded by any route, so `start`, `stop` with a pool, `status`, `bench`, the relay and the API key; `setup` and `model` by these tests; `dedicate`; the installers by these tests, which a hand run of the same day covers in an entry below; the installed program beyond the three commands at set-up, as the tests ran their own build of the same commit; a pool started from an ordinary terminal; the pair on a home network.

**`sphr model`, one download to its end, on the PC** (2026-12-20). The installed program, which reports itself as dev-127422f, run once by hand and not by these tests: `sphr model -dir . qwen3-1.7b-q4` in an empty temporary folder with no `sphr.json` in it. It printed the file's name, size and licence, the address it downloads from with its fixed revision, `disk 23.1 GB free; this needs 2.1 GB, keeping 1 GB spare` and `Downloading Qwen3-1.7B-Q4_0.gguf (1007 MB)`, then progress in steps of 10%, `Qwen3-1.7B-Q4_0.gguf matches its published checksum.` and `Next: sphr init Qwen3-1.7B-Q4_0.gguf`. It exited 0 after 9 s, download and check together, by the shell's clock in whole seconds; the kept output carries no times, so that figure is the one noted at the run. The download started from nothing, with no `Continuing` line, and left no `.part` file.

Checked outside the program: `sha256sum` of the downloaded file gave c876f159707a4e4f70e045106c69db15bfc935a4981706fd4f65c6e7ea1e81c5, the value in `model.go`, and `cmp` found it byte for byte the same as the copy of that file already in the models folder. That older copy, hashed again for this entry, gives the same value at 1,056,782,912 bytes. The downloaded copy was then deleted, and C: had the same free space before and after. The same file is `1.1 GB` on one line and `1007 MB` on another: the first counts in thousands and the second in 1,024s.

Not tested: a server that answers 429; a real download whose checksum is wrong; a continued download run to its end, as the Mac's of 2026-12-19 was cut off twice and never finished; `model` to its end on the Mac; any of the six larger files; `model` in a folder that has a `sphr.json`.

**The two installers on the pair, from release files built on the PC** (2026-12-20). Run by hand and not by these tests, and no output was kept: what follows is what was read at the run. The eight release files were built on the PC from 59fe62a, main's head, with the release's own script, `.github/release-build.sh build v0.1.1-bf97f7b DIR`: three programs, both installers, the two licence files and `SHA256SUMS` with seven lines, all seven of which `sha256sum -c` passed. The programs print `sphr v0.1.1-bf97f7b (llama.cpp b12774)`. This is not the release: nothing was tagged or published. Each run had `SPHR_DOWNLOAD_BASE` at the folder holding the eight files, `SPHR_INSTALL_DIR` at a temporary folder, and `SPHR_NO_MODIFY_PATH=1` and `SPHR_NO_SETUP=1`. So the installer copied from a folder and fetched nothing from the internet, and its PATH step and the `sphr setup` it starts were switched off. On the PC, `install.ps1` was piped to `Invoke-Expression` in a child Windows PowerShell 5.1. On the Mac (macOS 26.6.2, arm64) it was `sh < install.sh` over SSH, with the files copied into a temporary folder first.

| Case | PC | Mac |
|---|---|---|
| First install into an empty folder | Exit 0, steps 1 to 6 printed with `It matches.`; the installed file has the SHA-256 of the built one, `version` runs, and the folder holds `sphr.exe` alone | The same; the installed file is `-rwxr-xr-x` |
| The same again over it | The same result | The same result |
| Upgrade over a copy of the installed dev-127422f | Exit 0; the folder then holds the new program alone, with no `sphr.exe.old` | Exit 0, the new program in place |
| The program with one byte added after `SHA256SUMS` was written | Exit 1, with a message that begins `spareheadroom was not installed: sphr-windows-amd64.exe does not match its published fingerprint, so it was damaged or altered on the way. Nothing was changed.` The install folder was not made | Exit 1 with the same words naming `sphr-macos-arm64`; the folder was not made |

Afterwards on the PC the user's PATH value in the registry and the hash of the real install's `sphr.exe` were as before, and no installer folder was left in the temp folder. On the Mac the SHA-256 of `.zshrc`, `.zprofile`, `.zshenv` and `.bash_profile` was unchanged, `.bashrc` and `.profile` were absent before and after, `~/.local/bin/sphr` was unchanged, the temporary folder was removed, and no sphr or llama.cpp process was running. No worker was started and nothing was loaded.

Not tested: the one-line form that fetches from a public release, as there is none yet; the installer's own PATH step on either machine, which CI runs in a throwaway home; `sphr setup` started by the installer; PowerShell 7 on the PC, which does not have it; `install.sh` on Linux outside CI; the message of a failed upgrade on a real machine.

**Mac alone, graphics memory + RAM, on battery** (2026-11-19). MacBook Pro, Apple M5, 16 GB, macOS 26.6.2, Low Power Mode off, battery 61% falling to 40%. Driven from the PC over SSH. Split chosen by llama.cpp's fitter: 43 layers on Metal, 23 in RAM. Metal reported 12.1 GB free before loading.

The server's own timers gave 0.08, 0.07 and 0.07 tok/s (80 tokens in 974 s, 1,144 s and 1,155 s). The three runs took 3,401 s in total.

The Mac is slower alone than the PC alone. On a Mac, graphics memory and RAM are the same 16 GB, so the 43 + 23 split still asks for the whole 16.8 GB model plus the system. Swap in use grew from 2.3 GB to 17.9 GB during the test. The likely reason it is worse than the PC: the PC's overflow is model file that Windows can drop and re-read, while the Mac's overflow is graphics memory that macOS must compress and write to the SSD before reusing. That reason is an inference from the swap figures, not something measured directly.

**Mac alone, everything on graphics memory, on battery** (2026-11-19, same Mac). This split came from a bug, since fixed: macOS lists the BLAS maths library as a device with no memory, and offering it to the fitter made the fitter report that all 66 layers fit on Metal.

Two runs completed, hours apart, on the same loaded server. The first, read from the server's log, gave 0.09 tok/s (80 tokens in 834 s) with the prompt read at 4.5 tok/s. The second, timed by `llmpool bench`, gave 0.09 tok/s, the prompt at 4.0 tok/s and the first token after 43 s. A run in between was cancelled part-way. Memory was sampled only around the second run. This is not a full set of three, so treat it as an indication: forcing everything onto Metal is no better than the split.
