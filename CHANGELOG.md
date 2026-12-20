# Changes

Each release's notes are the section below with its version. The release workflow publishes that section and stops if there is none.

## v0.1.1 (unreleased)

The project is renamed from llmpool to spareheadroom: the program is `sphr`, the settings file `sphr.json` and the folder `spareheadroom`. Nothing is carried over from the old names: a machine that ran llmpool is set up afresh.

### Installing

- One-line installers. `install.ps1` (Windows) and `install.sh` (Apple Silicon Mac, Linux on x86-64) download the release file for the system, check it against the release's `SHA256SUMS`, install it for the current user without administrator rights or sudo, add it to the PATH if needed and run `sphr setup`. Running one again upgrades. Both are files of this release.
- `INSTALL.md` gives every step by hand, how to upgrade and remove spareheadroom, the usual errors, and instructions an AI assistant can follow for you.
- When `install.ps1` cannot put the new program in place during an upgrade, it puts the old one back before it stops, so a failed upgrade does not leave spareheadroom missing. The putting back was run once in Windows PowerShell 5.1, with the move made to fail on purpose (2026-12-19).
- `sphr version` and `sphr setup` show the llama.cpp build that is installed beside the one spareheadroom needs.

### Security

- `sphr worker -show-secret` without `-secret` is refused before anything starts, and the message gives the command with `-secret` added; before, the option was ignored without a word. `-new-secret` with or without `-show-secret` works as before, and `sphr dedicate` already refused `-show-secret`. Covered by unit tests only.
- On a Mac or Linux account with no home folder, where neither `HOME` nor (on Linux) `XDG_CACHE_HOME` is set, spareheadroom refuses to run and says to set one, instead of keeping its secret, API key and llama.cpp in the temp folder, which other accounts can see into. `sphr find`, `sphr init`, `sphr version` and `sphr help` still run, and `version` says the folder could not be found. Windows is unchanged. Covered by unit tests only.
- `sphr init` shows each worker it finds on the network with its address, and adds none to `sphr.json` until you confirm. `sphr init` and `sphr find` warn when one name answers from more than one address.
- The address shown for a found worker is the one its answer came from. An answer that names a different address is listed but never added, and answers with an unusable name, device or port are ignored.
- Worker names may use only letters, digits, `.`, `-` and `_`, and two workers cannot share a name. Device names in `sphr.json` may use only letters, digits and `_`.
- `sphr.json` is written readable only by its owner on a Mac or Linux.
- The log files of the programs `sphr start` runs are created readable only by their owner on a Mac or Linux. A log file left by an older version is made so the next time it is opened: seen on the Mac for one such file, four times of four (2026-12-19). A log file spareheadroom makes new was not looked at there.
- A worker started with `-secret` prints its secret only when it first creates it, not at every start.
- A worker started with `-secret` limits how many connections it sets up at once.
- A Mac worker reads its memory at most once a second, however often it is asked. Covered by unit tests only.
- A worker started with `-allow` or `-secret` waits for rpc-server to start for as long as rpc-server runs, and says once that it is still waiting after 20 seconds; before, a slower start left the worker taking no connections, without a word. Not tested; no rpc-server has been made to start that slowly.
- `sphr worker -new-secret` makes a new secret in place of the old one, prints its line once as a first `-secret` start does, and runs the worker with it. A failure leaves the old secret in place, and so does a port that another worker holds on any address of this machine: the start stops before the secret is changed. `sphr dedicate` refuses it. Run once on the two test machines, with the running worker on the new start's own address and on another (2026-12-19).
- This changes a default: when other machines can reach `listen`, the pool now asks for an API key, which spareheadroom makes once and keeps in a file in its folder; `sphr status -show-key` prints it, and `"api_key": false` gives back the open pool. `"api_key": true` asks for it on this machine only too. spareheadroom's checks of whether the pool is up send no key; `sphr bench` sends it, and only once the pool's own process in the state file is running. Run on the PC alone (2026-12-16), not yet with a pool other machines can reach; the part about which requests carry the key is covered by unit tests only.
- A worker prints a secret it just made, or was asked to show, also when it prints no line for the host: on an address of this machine only, or with no device found. `-listen localhost:PORT` counts as this machine only, and `-listen :PORT` is shown at this machine's address, as `0.0.0.0` is. The secret shown on an address of this machine only was run once on the Mac (2026-12-19); the rest is covered by unit tests only.
- `sphr stop` and `sphr status` recognise a process spareheadroom started by its program's exact name, so a process id that another program has taken since is never stopped. Covered by unit tests only.
- On Linux, a program that has ended but is still listed, because its parent has not collected it, no longer counts as running: `sphr start` notices a `llama-server` that ends while the model loads, and `sphr stop` does not wait for a program that is gone. Covered by unit tests only.
- A model file whose metadata holds an array of arrays, or a length too large to be real, is refused instead of read on. Covered by unit tests only.
- `sphr setup` refuses a llama.cpp archive with a link to `.` or `..`, which would let a later file in it land outside the install folder. Covered by unit tests only.
- A worker with `"local": true` in `sphr.json` must have an address only this machine can reach, such as `127.0.0.1:50053`; one on `0.0.0.0`, an empty host or a network address is refused, since the host starts that worker itself with nothing guarding it. Covered by unit tests only.
- `SECURITY.md` says how to report a problem privately and what a plain worker, `-allow` and `-secret` do and do not protect.

### Commands and errors

- `sphr find`, `sphr init` and `sphr doctor` ask the network for workers twice, the second time a third of the way into the wait, so one lost question, or a worker that has only just started, no longer ends in "No workers answered". On the two test machines, a `find` sent within about half a second of the worker's start listed the Mac six times of six; the version that asked once missed it five times of six (2026-12-19).
- `server_args` that set something spareheadroom sets itself (`-c`, `-np`, `-m`, `--host`, `--port`, `--rpc`, `-dev`, `-fit`) are refused, so the split is planned for what actually loads.
- The planner gives llama.cpp's fitter every memory setting it honours: `-b`, `-ub`, `-ctk`, `-ctv`, `-fa`, `-nkvo`, `--swa-full` and `--no-op-offload`.
- `sphr start` says it is still loading during a long first load, and says how to turn drafting off when a load fails with it on. When llama-server's log shows that llama.cpp cannot use the model's draft layer, it loads the model once more without drafting.
- `help`, `-h` and `version` work as expected; an unknown command or a stray argument is named instead of ignored.
- `sphr bench` refuses zero runs or zero tokens.
- `sphr bench` takes `-prompt relay|code|prose`, `-seed N` and `-no-think`, the settings of the seeded test, and with none of them sends the same request as before. It shows the wait for the first answer token and counts reasoning apart from the answer when the server sends reasoning, shows accepted drafts when the server reports drafting, and labels the first run, which stays in the median.
- When layers are left on the host's processor, `sphr plan` and `sphr start` list the programs holding graphics memory on the host and on each worker that answers, each with up to how much closing it could free and up to how many layers that is worth. A worker lists them when it starts, and answers the question only to a host named in its `-allow`.
- `sphr worker -close NAMES` asks the programs named to close before the worker lends, forces none, and reports which closed, which are still running and how much graphics memory was freed. It refuses the program the worker runs inside, such as the editor whose terminal started it, and its hint at start leaves that one out; Windows Terminal may not be recognised this way. On a Mac, a request to close is given up after 30 seconds. The refusal was run once, on the PC alone (2026-12-19); the hint and the Mac's limit are covered by unit tests only.
- `sphr dedicate`, with the worker's options, writes a definition that would start the worker when the machine starts, before anyone logs in, and prints the commands to install and remove it. It installs nothing itself. A relative `-llama` is written as a full path. Without `-secret` or `-allow` it prints the warning the worker would print at each start. Whether a worker started this way can use the graphics card has not been tested.
- When layers are left on the host's processor, `sphr plan` and `sphr start` name a smaller file of the same model in the model's folder, if its metadata shows one, as the faster choice whose answers can differ slightly. A file of the same name but another size label or fine-tune, such as a base model beside its instruct one, is not taken as a copy, and a file that cannot be loaded, such as a partial download, is passed over. When only the architecture, layer count, size label and fine-tune match and the name differs, as with copies from two uploaders, they say the file may be one and to check first. The configured file is still the one used.
- When the plan gives no worker any layer, `sphr start` says the model fits on this machine, stops the local workers and encrypted links it started, and runs llama-server without the workers, with its context checkpoints left on.
- Ctrl+C at any point of `sphr start` or `sphr plan` stops everything it had begun, and nothing is started after it; before, only Ctrl+C during the model's load did. This includes llama.cpp's device listing and memory fitter, which a silent worker could otherwise hold forever. Ctrl+C during the load was run once on the PC (2026-12-14); each earlier wait is covered by unit tests on its own, and the wait for a worker was also interrupted for real, once in `start` and once in `plan`, on the PC alone (2026-12-16). `sphr stop` gives the supervisor a few seconds to end by itself before it ends it. How much of the model fits on no device, and how many layers freed memory is worth, now come from the sizes of the layers in the model file's tensor table instead of taking every layer as the same size.
- `sphr doctor` checks, without changing anything, llama.cpp and its build, `sphr.json`, the model file, the pool's port and each worker: whether it answers on UDP, whether its TCP port takes a connection, refuses it or gives no answer, and whether the encrypted handshake succeeds with the secret in `sphr.json`. Each failed line says what it usually means. `sphr doctor -host ADDRESS` checks a worker's own side. The model check reads the file's table of weights too, so a download cut off before the last weights begin is found; one cut within the last is not.
- A worker names its llama.cpp build in its answer to the network search. `sphr find`, `sphr init` and `sphr doctor` say when a worker runs another build than this spareheadroom needs, which build that is, and that `sphr setup -force` on that machine replaces it. An older worker that names no build is taken as before. Run once on the two test machines, with the build record written by hand (2026-12-19); two machines that really run different builds have not been tried.
- The pool's state file is written in one step.
- `"listen": ":9931"` in `sphr.json` starts llama-server on every address of this machine, as `0.0.0.0:9931` does, instead of giving it an empty host. Covered by unit tests only.
- Two workers in `sphr.json` on `localhost` and `127.0.0.1` with the same port are refused as sharing one address, and every error about a worker there names the file. Covered by unit tests only.
- `sphr model` lists seven model files fixed in spareheadroom, each with its size, its licence and whether I ran it on my two machines, and, with `sphr.json` in the folder, whether it is larger than the pool's free graphics memory. `sphr model NAME` downloads one from Hugging Face into the current folder or `-dir FOLDER`: it refuses when the disk lacks the file's size plus 1 GB, waits when the site answers 429, keeps a cut-off download as a `.part` that the same command continues, and deletes a file whose SHA-256 does not match. `sphr setup` downloads through the same code, so within one run it tries again after a lost connection and waits on a 429; it still starts its download afresh on every run. Covered by unit tests against a local test server only; no real model was downloaded with it.
- `"relay": true` in `sphr.json`, off by default, puts a relay inside spareheadroom on the pool's address and llama-server behind it on this machine only. It moves a system message that is not first in a chat request's `messages` to the start, for models whose chat template refuses it, and passes everything else on unchanged. On `/v1/chat/completions` and `/chat/completions` a late `developer` message is moved too. While llama-server is not answering, it returns a short error in the route's own JSON shape. When the pool asks for an API key, a chat request without it is passed on unread, for llama-server to refuse; the relay reads at most two chat bodies at once, of up to 32 MiB each, and gives each two minutes to arrive. Run on the PC alone (2026-12-16), not yet on the pair; the `developer` part, `/chat/completions` and these limits are covered by unit tests only.

### Documentation

- The README leads with the measured result and how it was reached. `BASELINES.md` adds the measurements of 2026-12-01 and 2026-12-12.
- A visual guide, `docs/index.html`: one file that makes no network requests, explaining every command and setting, with a first run on a Mac and a Windows PC.
- `CONTRIBUTING.md` and two issue templates, for a failed run and for a measurement.

### Release files

- `install.sh`, `install.ps1`, `LICENSE` and `THIRD_PARTY_NOTICES` are published beside the programs, and `SHA256SUMS` lists them all.
- When the repository is public, each program also gets a GitHub build provenance attestation, which `gh attestation verify` can check. The programs are not signed.

Tested on one pair of machines, a Windows PC with an NVIDIA card and an Apple Silicon Mac; the README's Status section lists what has and has not been tested.

## v0.1.0 (2026-11-30)

The first release: `llmpool` for Windows (x86-64), macOS (Apple Silicon) and Linux (x86-64), with `SHA256SUMS`. It was published under the old name llmpool.
