# Security

## Reporting a problem

Please do not put the details of a security problem in a public issue.

Report it privately through GitHub: on this repository's **Security** tab, choose **Report a vulnerability**. That button appears only once the repository is public and private reporting is switched on for it. If you do not see it, open an issue that says only that you have a security problem to report, with no details, and you will be given a private way to send them.

It helps to include the output of `sphr version`, the systems involved, how the worker was started (plain, `-allow` or `-secret`) and the steps that show the problem. spareheadroom is maintained by one person, so there is no promised reply time. Fixes go into the next release; older releases are not patched.

## What spareheadroom protects and what it does not

This section describes what the code does. It has not been audited.

spareheadroom does not run the model itself. It starts llama.cpp's `rpc-server` on each worker and `llama-server` on the host, and everything below is about what spareheadroom puts around those two programs.

### Known flaws in the llama.cpp build spareheadroom uses

spareheadroom uses llama.cpp build b12774. Two flaws in that build's `rpc-server` are public, and on 2026-12-26 llama.cpp had merged a fix for neither.

- [CVE-2026-155920](https://nvd.nist.gov/vuln/detail/CVE-2026-155920), published 2026-12-18, covers builds b12658 to b13656. A tensor sent with a stride of zero gets past `rpc-server`'s bounds checks. VulnCheck, which reported it, rates it 9.8 out of 10 (CVSS 3.1).
- [CVE-2026-158483](https://nvd.nist.gov/vuln/detail/CVE-2026-158483), published 2026-12-23, covers every build up to b13656. A tensor sent with a stride smaller than its type gets past the same checks. VulnCheck rates it 8.6.

With either, a machine that can reach `rpc-server`'s port can read and write that program's memory outside the buffers it was given, with no password. Treat that as able to crash the worker or run code in it. The fixes proposed to llama.cpp are pull requests [34105](https://github.com/ggml-org/llama.cpp/pull/34105) and [35110](https://github.com/ggml-org/llama.cpp/pull/35110), both open on 2026-12-26. The source of b12774 has none of the checks they add.

What that means for each way of starting a worker:

- **Plain.** Anything that can reach the port can use both flaws. Do not run a plain worker on a network that has a machine you do not control.
- **`-allow`.** Only the addresses you named reach `rpc-server`, but a machine that takes one of those addresses gets in, and can then use both flaws.
- **`-secret`.** `rpc-server` listens on the worker's own machine only, and a connection from the network reaches it only after the host has proved it knows the secret. A machine without the secret should therefore not be able to reach the flawed code. That follows from how the link is built. It has not been tested against either flaw. Programs on the worker's own machine, and a host that has the secret, can still reach `rpc-server` and use both.

Until spareheadroom moves to a llama.cpp build that has the fix, start every worker that listens on a network address with `-secret`. No build with the fix existed on 2026-12-26.

### A plain worker

`sphr worker -listen` with a network address and neither `-secret` nor `-allow` runs `rpc-server` directly on that address. It has no password and no encryption. Anything that can reach the port can use the worker's memory and processors, and through a fault in `rpc-server` may be able to crash it or run code in it. Anything that can see the traffic can read what the host sends: the worker's share of the model and the intermediate values of every prompt. llama.cpp's own documentation describes its RPC server as fragile and insecure and says not to run it on an open network. The worker prints a warning when started this way.

Use a plain worker only on a network you trust completely, such as a home network with no guests. Without `-listen`, a worker accepts connections from its own machine only.

### `-allow`

With `-allow`, `rpc-server` listens on the worker's own machine only, and spareheadroom passes on connections that come from the addresses you named, or from the worker's own machine over its loopback address, and drops the rest. A connection the worker's own machine makes to the worker's network address usually comes from that address, and is refused unless it is named too.

It checks the source address and nothing else. It encrypts nothing, so the traffic can still be read on the network, and it cannot tell the host from another machine that uses the host's address, for example while the host is switched off. A machine that takes the host's address gets in.

### `-secret`

With `-secret`, the worker makes a random 128-bit secret the first time and keeps it in a file named `worker-secret` in spareheadroom's folder (see "Where spareheadroom keeps its files" in the README). It prints the secret, as part of the line for `sphr.json`, when it first creates it; at later starts it prints the line without the secret unless asked to show it again. The secret is then copied to the host by hand.

Each connection from the host is then handled like this:

- The host and the worker set up a TLS 1.3 session. Older TLS versions are refused.
- The worker makes a new certificate at each start, and the host does not check it. Instead, each side proves it knows the secret: it sends an HMAC-SHA-256 of a value that TLS derives for that one session, keyed with the secret. The secret itself never crosses the network.
- The host proves first. The worker checks that proof before it sends its own and before anything reaches `rpc-server`. A worker that is given a wrong proof closes the connection.
- A proof is tied to its session, so it cannot be replayed on another one. A machine in the middle holds two separate sessions and can prove neither.
- A connection must finish all of this within 10 seconds, and the worker limits how many connections it is setting up at once.
- On the host, the secret reaches the process that runs the encrypted link through its environment, not its command line.

What `-secret` leaves open:

- **Programs on the same machine.** On the worker, `rpc-server` listens on a port of the loopback address (127.0.0.1), and any program on that machine can reach it there without the secret. On the host, the local end of the encrypted link also listens on a loopback port, and any program on the host can use it to reach the worker. `-secret` protects the link between machines, not against other programs or other users on either end. The worker's loopback port is chosen just before `rpc-server` takes it, so a program already running there could take it first.
- **Changing the secret is by hand on each host.** `sphr worker -new-secret` makes a new secret in place of the old one and prints the new line once. A host with the old secret is refused until that line is in its `sphr.json`, and a worker already running keeps the old secret until it is stopped. Started on the port of a worker that is running, `-new-secret` changes nothing and says to stop that worker first.
- **The settings file holds the secret.** When `sphr.json` has a `"secret"`, treat it like a password file: do not share it, commit it or paste it into an issue. `sphr init` writes it readable only by its owner on a Mac or Linux. On Windows it is protected by whatever permissions its folder has.
- **The worker trusts a host with the secret completely.** Such a host can do anything `rpc-server` allows. Give the secret only to hosts you control.

### Finding workers on the network

A worker that listens on a network address answers questions on UDP port 50051 with the machine's name, its address and port, the devices it lends, whether it asks for a secret and the llama.cpp build `sphr setup` recorded for it, such as `b12774`. On a Mac it also answers a second question with how much memory is free and how much swap is in use. A third question, `sphr held?`, gets an answer only from a worker started with `-allow`, and only to those addresses and its own machine's loopback address: the names of the programs holding its graphics memory, and how much each holds. It answers anyone on the network who asks, unless it was started with `-allow`, in which case it answers only those addresses and its own machine's loopback address. It never sends the secret. It listens for these questions on every network the machine is on, whatever address `-listen` names. Each answer is larger than the question that asked for it, so a question sent with a forged return address makes the worker send more to that address than the sender spent: never forward UDP port 50051 to a worker from the internet.

The answers are not checked. Any machine on the network can answer `sphr init` or `sphr find` as if it were a worker, with any name and address. `sphr init` shows each worker it finds with its address and adds none to `sphr.json` until you confirm it, unless you tell it to add every answer without asking. It warns when one name answers from more than one address. Check that each name and address is one of your machines before you do. A worker you add receives its share of the model and the intermediate values of every prompt, and the host uses whatever it sends back.

### The host's chat page and API

`llama-server` serves the chat page and the OpenAI-style API at the `listen` address in `sphr.json`, by default `127.0.0.1:9931`, which only the host itself can reach. When `listen` is set to an address other machines can reach, `sphr start` makes `llama-server` ask for an API key. The key is random, made once and kept in a file named `api-key` in spareheadroom's folder, readable only by its owner on a Mac or Linux; on Windows its folder's permissions decide. `llama-server` reads it from that file, so it is not on any command line, and spareheadroom prints it only with `sphr status -show-key`. With the relay on, `llama-server` behind the relay still checks the key. The relay reads and rewrites only chat requests that carry the key; one without it goes to `llama-server` as it came, unread, and `llama-server` refuses it. With the relay on, spareheadroom picks the port `llama-server` will use before `llama-server` takes it, so another program already running on the host could take that port first and would then receive the clients' requests, with any API key they send. Other machines cannot do this, since that address is reachable from the host only. spareheadroom itself sends the key only from `sphr bench`, to the pool's address, once the pool's own process named in its state file is running, which does not prove that this process holds the address.

What the key leaves open:

- **Pages that answer without it.** On the PC alone (2026-12-16), `/health` answered without the key, and the built-in chat page opened without it and asked for the key before it would answer.
- **The traffic.** The API is plain HTTP, so anyone who can see the traffic can read the key and every prompt and answer.
- **Turning it off.** `"api_key": false` in `sphr.json` serves the pool with no key to anyone who can reach it. A key of your own in `server_args` (`--api-key` or `--api-key-file`) replaces spareheadroom's, and `sphr bench` then sends no key.
- **No rotation command.** To get a new key, stop the pool, delete the `api-key` file, and start it again; every client then needs the new key.
- **Not yet run where other machines can reach it.** It was run on one PC (2026-12-16) and on the two test machines (2026-12-20), both times reachable from the host only.

### Downloads

The installers download the program and `SHA256SUMS` from the same GitHub release and refuse a program whose fingerprint does not match. That catches a damaged or cut-off download. It does not catch a release whose files and `SHA256SUMS` were both replaced: trust rests on GitHub's HTTPS and on the account that publishes the releases. The programs are not signed. When the repository is public, the release workflow also records a GitHub build provenance attestation for each program, which `gh attestation verify` can check.

`sphr setup` downloads one pinned llama.cpp build from llama.cpp's GitHub releases and checks each file against a SHA-256 fingerprint held inside spareheadroom itself.

### What no wrapper fixes

- **`rpc-server` has no authentication of its own.** spareheadroom's checks sit in front of it. Whatever reaches its port directly, over the network in plain mode or from the same machine in any mode, is trusted fully, and a fault in `rpc-server` could let it crash that program or run code in it.
- **A lost worker ends the host's server.** llama.cpp ends `llama-server` when a worker stops answering. Anyone who can cut the link to a worker, or stop the worker, can stop the pool, with or without `-secret`.
