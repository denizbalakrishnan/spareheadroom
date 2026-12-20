# Contributing

Reports of failed runs and new measurements help the most, because spareheadroom has been tested on one pair of machines. Code is welcome too, within the rules below.

## Reporting a failed run

Open an issue with the "It did not work" template. It asks for your systems, the output of `sphr version`, the command and what it printed. Before you paste anything, remove secrets (any `"secret"` value, any `--api-key`) and your network addresses.

A security problem goes through [SECURITY.md](SECURITY.md) instead, not a public issue.

## Reporting a measurement

Open an issue with the "A measurement" template: the machines, the model file and where it came from, the link between the machines, the command, the numbers and how many runs they come from. A number from one run is still useful if it says so.

## Changing the code

- **Go's standard library only.** No third-party modules: `go.mod` has no `require` lines, and it stays that way.
- Before you send a change, run:

  ```
  gofmt -l .
  go vet ./...
  GOOS=darwin GOARCH=arm64 go vet ./...
  GOOS=linux GOARCH=amd64 go vet ./...
  go test ./...
  ```

  `gofmt -l .` should print nothing. The two extra `go vet` lines check the Mac and Linux code from any machine; on Windows PowerShell, set `$env:GOOS` and `$env:GOARCH` instead. CI runs the tests on Windows, macOS and Linux. On Linux it runs them a second time under Go's race detector (`go test -race ./...`), which needs a C compiler.
- Comments say why, not what.
- Keep the README's voice: plain words, short sentences, no claims a test has not shown.

## Numbers in the documentation

Every number in the README, INSTALL.md or the visual guide must have a row or note in [BASELINES.md](BASELINES.md) with its date, the method (the command or test, the model file, the machines, the link) and the range across runs, not just the best one. A change that adds a number to the documentation adds its BASELINES.md entry in the same change.

## What the project will not take

- Bundling llama.cpp or its libraries in spareheadroom's release files. `sphr setup` downloads a pinned build and checks it.
- Dependencies outside Go's standard library.
- Numbers without a method: a speed or memory figure with no date, setup and run count behind it.
