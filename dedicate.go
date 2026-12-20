package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
)

// A logged-in desktop holds part of a small graphics card. `sphr dedicate`
// writes a definition that would start the worker when the machine starts,
// before anyone logs in, and prints how to install it. It installs nothing:
// creating a boot-time task needs administrator rights, and that step stays
// with the person at the machine.

const (
	taskName     = "sphr worker"
	launchdLabel = "com.spareheadroom.worker"
	systemdName  = "sphr-worker.service"
)

// dedication is what the written definition starts.
type dedication struct {
	Program string   // spareheadroom itself
	Args    []string // "worker" and the options given
	User    string   // the account it runs as, by name
	SID     string   // Windows only: the same account as Task Scheduler stores it
	Home    string   // the account's home folder, where its spareheadroom folder is found
}

// The definition is written out because schtasks' own options leave four
// defaults a worker cannot live with: ended after 72 hours, not started on
// battery, stopped when the PC goes onto battery, and below-normal priority.
// S4U runs the task as the user with no password stored. The 30 seconds
// leave the network and the graphics driver time to come up.
const taskTemplate = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Lends this PC to a spareheadroom host from the moment it starts. Written by sphr dedicate.</Description>
  </RegistrationInfo>
  <Triggers>
    <BootTrigger>
      <Enabled>true</Enabled>
      <Delay>PT30S</Delay>
    </BootTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>%s</UserId>
      <LogonType>S4U</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>4</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>%s</Arguments>
    </Exec>
  </Actions>
</Task>
`

func xmlText(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func taskDefinition(d dedication) string {
	return fmt.Sprintf(taskTemplate, xmlText(d.SID), xmlText(d.Program), xmlText(quoteArgs(d.Args)))
}

// launchdPlist is a LaunchDaemon: a LaunchAgent would wait for a login.
// launchd gives a daemon no HOME, and the worker finds its spareheadroom folder
// through it.
func launchdPlist(d dedication) string {
	var args strings.Builder
	for _, a := range append([]string{d.Program}, d.Args...) {
		fmt.Fprintf(&args, "    <string>%s</string>\n", xmlText(a))
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + launchdLabel + `</string>
  <key>UserName</key>
  <string>` + xmlText(d.User) + `</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>HOME</key>
    <string>` + xmlText(d.Home) + `</string>
  </dict>
  <key>ProgramArguments</key>
  <array>
` + args.String() + `  </array>
  <key>RunAtLoad</key>
  <true/>
</dict>
</plist>
`
}

func systemdUnit(d dedication) string {
	quoted := make([]string, 0, len(d.Args)+1)
	for _, a := range append([]string{d.Program}, d.Args...) {
		quoted = append(quoted, systemdArg(a))
	}
	return `[Unit]
Description=sphr worker, lending this machine to a spareheadroom host
Wants=network-online.target
After=network-online.target

[Service]
User=` + d.User + `
ExecStart=` + strings.Join(quoted, " ") + `

[Install]
WantedBy=multi-user.target
`
}

// systemdArg quotes one ExecStart word. systemd expands % and $ itself, so
// both are doubled to reach the worker as written.
func systemdArg(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(s)
	if s == "" || strings.ContainsAny(s, " \t\"'\\") {
		return `"` + s + `"`
	}
	return s
}

// shQuote quotes a path for the sudo lines.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// utf16File encodes a definition as schtasks /XML reads it.
func utf16File(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 2, 2+2*len(units))
	out[0], out[1] = 0xFF, 0xFE
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// quoteArgs joins arguments into a Windows command line that splits back
// into the same arguments.
func quoteArgs(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = quoteArg(a)
	}
	return strings.Join(quoted, " ")
}

func quoteArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"") {
		return s
	}
	// Backslashes count only before a quote, where each must be doubled.
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for _, r := range s {
		switch r {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes+1))
			slashes = 0
		default:
			slashes = 0
		}
		b.WriteRune(r)
	}
	b.WriteString(strings.Repeat(`\`, slashes))
	b.WriteByte('"')
	return b.String()
}

// workerArgs is the worker's command line: the options given, as given, but
// a relative -llama made absolute, as at startup the working folder is
// another. -secret is a switch; the secret itself stays in the worker's own file.
func workerArgs(fs *flag.FlagSet) []string {
	args := []string{"worker"}
	fs.Visit(func(f *flag.Flag) {
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			if f.Value.String() == "true" {
				args = append(args, "-"+f.Name)
			}
			return
		}
		value := f.Value.String()
		if f.Name == "llama" {
			if abs, err := filepath.Abs(value); err == nil {
				value = abs
			}
		}
		args = append(args, "-"+f.Name+"="+value)
	})
	return args
}

// dedicateRefused checks the worker options for a start with nobody there.
// dir is spareheadroom's data folder.
func dedicateRefused(fs *flag.FlagSet, dir string) error {
	value := func(name string) string { return fs.Lookup(name).Value.String() }
	if value("close") != "" {
		return errors.New("-close asks windows on a desktop to close, and at startup there is no desktop. Leave it out")
	}
	if value("new-secret") == "true" {
		return errors.New("-new-secret would make a new secret at every start, refusing every host each time, and print it where nobody reads it. Run `sphr worker -new-secret` once in a terminal, then dedicate with -secret")
	}
	if value("show-secret") == "true" {
		return errors.New("-show-secret prints the secret, and a worker started this way would print it where nobody reads it. Run `sphr worker -secret -show-secret` in a terminal to see it")
	}
	host, _, err := net.SplitHostPort(value("listen"))
	if err != nil {
		return fmt.Errorf("-listen: %w", err)
	}
	if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
		return fmt.Errorf("a worker on %s accepts this machine only, so it would lend to nobody. Pass -listen as for `sphr worker`, for example -listen 0.0.0.0:50052", value("listen"))
	}
	if _, err := parseAllow(value("allow")); err != nil {
		return err
	}
	// A worker that makes its secret prints it once, and this one would print it to nobody.
	if value("secret") == "true" {
		if _, err := os.Stat(filepath.Join(dir, "worker-secret")); err != nil {
			return errors.New("this machine has no worker secret yet. Run `sphr worker -secret` once in a terminal: it makes the secret and prints the line for the host's sphr.json")
		}
	}
	return nil
}

// dedicationFile is the name the definition is written under on goos.
func dedicationFile(goos string) string {
	switch goos {
	case "windows":
		return "sphr-worker.xml"
	case "darwin":
		return launchdLabel + ".plist"
	}
	return systemdName
}

// dedicationBytes is the file's content on goos.
func dedicationBytes(d dedication, goos string) []byte {
	switch goos {
	case "windows":
		return utf16File(taskDefinition(d))
	case "darwin":
		return []byte(launchdPlist(d))
	}
	return []byte(systemdUnit(d))
}

// dedicationText is what `sphr dedicate` prints after writing path.
func dedicationText(d dedication, goos, path string) []string {
	machine := "machine"
	var lines []string
	switch goos {
	case "windows":
		machine = "PC"
		lines = []string{
			"Wrote a Task Scheduler definition to " + path,
			"",
			"spareheadroom has not created the task, and has changed nothing else.",
			"To create it, run this yourself in an administrator terminal:",
			fmt.Sprintf(`  schtasks /Create /TN "%s" /XML "%s"`, taskName, path),
			"To remove it later (the first line stops a worker it started):",
			fmt.Sprintf(`  schtasks /End /TN "%s"`, taskName),
			fmt.Sprintf(`  schtasks /Delete /TN "%s" /F`, taskName),
			"",
			"The task would run, 30 seconds after the PC starts and as " + d.User + " with no password stored:",
			"  " + quoteArg(d.Program) + " " + quoteArgs(d.Args),
		}
	case "darwin":
		machine = "Mac"
		dest := "/Library/LaunchDaemons/" + launchdLabel + ".plist"
		lines = []string{
			"Wrote a launchd definition to " + path + ":",
			"",
			strings.TrimRight(launchdPlist(d), "\n"),
			"",
			"spareheadroom has not installed it, and has changed nothing else.",
			"To install it, run this yourself:",
			"  sudo install -m 644 -o root -g wheel " + shQuote(path) + " " + dest,
			"  sudo launchctl bootstrap system " + dest,
			"To remove it:",
			"  sudo launchctl bootout system/" + launchdLabel,
			"  sudo rm " + dest,
			"",
			"This has never been tried on a Mac.",
		}
	default:
		dest := "/etc/systemd/system/" + systemdName
		lines = []string{
			"Wrote a systemd unit to " + path + ":",
			"",
			strings.TrimRight(systemdUnit(d), "\n"),
			"",
			"spareheadroom has not installed it, and has changed nothing else.",
			"To install it, run this yourself:",
			"  sudo install -m 644 " + shQuote(path) + " " + dest,
			"  sudo systemctl daemon-reload",
			"  sudo systemctl enable " + systemdName,
			"To remove it:",
			"  sudo systemctl disable --now " + systemdName,
			"  sudo rm " + dest,
			"  sudo systemctl daemon-reload",
			"",
			"This has never been tried on Linux.",
		}
	}
	for _, a := range d.Args {
		if a == "-secret" {
			lines = append(lines, "The definition holds -secret only: the worker reads its secret from its own file, and the secret is not written into the definition.")
		}
	}
	return append(lines,
		"Untested: whether a worker started with no one logged in can use the graphics card. After the "+machine+" restarts, run `sphr find` or `sphr plan` on the host and check that this worker offers its card.",
		"If this "+machine+" has never run `sphr worker` with these options, run it once in a terminal first: that is where the line for the host's sphr.json is printed.",
	)
}

// writeDedication writes the definition into dir and returns its path.
func writeDedication(d dedication, goos, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, dedicationFile(goos))
	return path, os.WriteFile(path, dedicationBytes(d, goos), 0o644)
}

func cmdDedicate(fs *flag.FlagSet, out io.Writer) error {
	dir := stateDir()
	if err := dedicateRefused(fs, dir); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	me, err := user.Current()
	if err != nil {
		return err
	}
	d := dedication{Program: self, Args: workerArgs(fs), User: me.Username, SID: me.Uid, Home: me.HomeDir}
	path, err := writeDedication(d, runtime.GOOS, dir)
	if err != nil {
		return err
	}
	for _, line := range dedicationText(d, runtime.GOOS, path) {
		fmt.Fprintln(out, line)
	}
	// The worker says this at each start, where nobody reads it.
	value := func(name string) string { return fs.Lookup(name).Value.String() }
	if value("secret") != "true" && value("allow") == "" {
		fmt.Fprintln(out, openWarning(value("listen")))
	}
	return nil
}
