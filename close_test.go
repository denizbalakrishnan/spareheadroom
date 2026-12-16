package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCloseNames(t *testing.T) {
	names, refused := closeNames(` editor.exe, browser ,BROWSER,, dwm, Explorer.EXE,svchost,System,csrss,winlogon,services,lsass, llama-server, llmpool.exe, ggml-rpc-server, *, note*, "quoted", C:\Windows\notes.exe, Notes++ , Game.net, -F, /T`, false)
	if want := []string{"editor.exe", "browser", "Notes++", "Game.net"}; !reflect.DeepEqual(names, want) {
		t.Errorf("closeNames asks %q; want %q", names, want)
	}
	if len(refused) != 17 {
		t.Errorf("closeNames refused %d names; want 17:\n%s", len(refused), strings.Join(refused, "\n"))
	}
	text := strings.Join(refused, "\n")
	for _, want := range []string{
		"dwm is part of Windows", "Explorer.EXE is part of Windows", "System is part of Windows",
		"llama-server is llmpool's own or llama.cpp's", "llmpool.exe is llmpool's own",
		`"*" is not one program's name`, `"note*" is not one program's name`, `notes.exe" is not one program's name`,
		`"-F" is not one program's name`, `"/T" is not one program's name`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("refusals lack %q:\n%s", want, text)
		}
	}
	for _, line := range refused {
		if !strings.HasPrefix(line, "Not asked: ") {
			t.Errorf("refusal %q does not say that nothing was asked", line)
		}
	}

	// A Mac has its own parts, and no program there is Windows.
	names, refused = closeNames("Finder,Dock.app,Browser,dwm,escape\x1b[2K", true)
	if want := []string{"Browser", "dwm"}; !reflect.DeepEqual(names, want) || len(refused) != 3 || !strings.Contains(refused[0], "Finder is part of macOS") {
		t.Errorf("closeNames on a Mac asks %q and refuses %q", names, refused)
	}
	if names, refused := closeNames(" , ,", false); names != nil || refused != nil {
		t.Errorf("closeNames of an empty list = %q, %q; want nothing", names, refused)
	}
}

// askClose checks the name again itself, whoever calls it.
func TestCloseRefused(t *testing.T) {
	for _, mac := range []bool{false, true} {
		for _, name := range []string{"editor", "Game.exe", "Text Editor.app", "Notes++"} {
			if err := closeRefused(name, mac); err != nil {
				t.Errorf("closeRefused(%q, %v) = %v; want it allowed", name, mac, err)
			}
		}
		for _, name := range []string{"", " editor", "a,b", `a" to quit`, `a\b`, "x*", "-F", "/T", "llama-server", "Finder", "dwm", "esc\x1b[2K"} {
			if name == "dwm" && mac || name == "Finder" && !mac {
				continue
			}
			if err := closeRefused(name, mac); err == nil {
				t.Errorf("closeRefused(%q, %v) allows it", name, mac)
			}
		}
	}
}

// A program the worker runs in, such as the editor whose terminal started it,
// is never asked to close, and the worker's hint does not name it.
func TestCloseRunsIn(t *testing.T) {
	in := runsIn
	t.Cleanup(func() { runsIn = in })
	runsIn = func() []string { return []string{"llmpool.exe", "bash.exe", "Code.exe", "explorer.exe"} }
	names, refused := closeNames("code,editor,Bash.EXE", false)
	if want := []string{"editor"}; !reflect.DeepEqual(names, want) || len(refused) != 2 || !strings.Contains(refused[0], "runs inside code") {
		t.Errorf("closeNames asks %q and refuses %q; want only editor asked", names, refused)
	}
	if err := closeRefused("Code", false); err == nil {
		t.Error("closeRefused allows the program the worker runs in")
	}
	held := []Held{{Name: "Code", MiB: 3000}, {Name: "Game", MiB: 2000}, {Name: "Windows", MiB: 900, Fixed: true}}
	got := strings.Join(workerHeld(held, false, true), "\n")
	if !strings.Contains(got, `-close "Game"`) {
		t.Errorf("workerHeld hint:\n%s\nwant -close \"Game\" alone", got)
	}
	if got := strings.Join(workerHeld(held[:1], false, true), "\n"); strings.Contains(got, "-close") {
		t.Errorf("workerHeld suggests closing what the worker runs in:\n%s", got)
	}

	runsIn = func() []string { return []string{"llmpool", "zsh", "Visual Studio Code.app"} }
	if names, refused := closeNames("Visual Studio Code", true); names != nil || len(refused) != 1 {
		t.Errorf("closeNames on a Mac asks %q and refuses %q; want it refused", names, refused)
	}
}

// The chain of parents ends at a loop, at a parent that is not listed, and at
// one whose id was given again to a newer process.
func TestChainFrom(t *testing.T) {
	procs := map[int]procNode{
		10: {20, "llmpool.exe"}, 20: {30, "bash.exe"}, 30: {40, "Code.exe"}, 40: {99, "explorer.exe"},
		50: {60, "a"}, 60: {50, "b"},
	}
	for _, c := range []struct {
		pid    int
		reused func(parent, child int) bool
		want   []string
	}{
		{10, nil, []string{"llmpool.exe", "bash.exe", "Code.exe", "explorer.exe"}},
		{50, nil, []string{"a", "b"}},
		{10, func(parent, child int) bool { return parent == 30 }, []string{"llmpool.exe", "bash.exe"}},
		{7, nil, nil},
	} {
		if got := chainFrom(c.pid, procs, c.reused); !reflect.DeepEqual(got, c.want) {
			t.Errorf("chainFrom(%d) = %q; want %q", c.pid, got, c.want)
		}
	}
}

func TestParsePS(t *testing.T) {
	out := `    1     0 /sbin/launchd
  500     1 /Applications/Visual Studio Code.app/Contents/MacOS/Electron
  510   500 /Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper
  520   510 /bin/zsh
  530   520 llmpool
  bad line
`
	got := chainFrom(530, parsePS(out), nil)
	if want := []string{"llmpool", "zsh", "Visual Studio Code", "Visual Studio Code", "launchd"}; !reflect.DeepEqual(got, want) {
		t.Errorf("chain from ps = %q; want %q", got, want)
	}
}

// Told to quit, an application that is not running would be started first.
func TestCloseCommand(t *testing.T) {
	for name, want := range map[string][]string{
		"Text Editor": {"osascript", "-e", `if application "Text Editor" is running then tell application "Text Editor" to quit`},
		"Game.app":    {"osascript", "-e", `if application "Game" is running then tell application "Game" to quit`},
	} {
		if got := closeCommand(name); !reflect.DeepEqual(got, want) {
			t.Errorf("closeCommand(%q) = %q; want %q", name, got, want)
		}
	}
}

func TestProgramKey(t *testing.T) {
	for name, want := range map[string]string{
		"editor": "editor", "Editor.EXE": "editor", " Game.exe ": "game",
		"Text Editor.app": "text editor", "Game.net": "game.net", "": "",
	} {
		if got := programKey(name); got != want {
			t.Errorf("programKey(%q) = %q; want %q", name, got, want)
		}
	}
}

// standIn replaces what touches the machine for one test, and the waits.
func standIn(t *testing.T) {
	t.Helper()
	held, inUse, mh, mm, running, ask, in := gpuHeld, gpuInUse, macHeld, macMemory, runningPrograms, askClose, runsIn
	wait, poll, settle := closeWait, closePoll, closeSettle
	t.Cleanup(func() {
		gpuHeld, gpuInUse, macHeld, macMemory, runningPrograms, askClose, runsIn = held, inUse, mh, mm, running, ask, in
		closeWait, closePoll, closeSettle = wait, poll, settle
	})
	runsIn = func() []string { return nil }
	closeWait, closePoll, closeSettle = 50*time.Millisecond, time.Millisecond, 0
	gpuHeld = func() ([]Held, string, bool) { t.Error("gpuHeld was not stood in for"); return nil, "", false }
	gpuInUse = func(string) (int, bool) { t.Error("gpuInUse was not stood in for"); return 0, false }
	macHeld = func() ([]Held, bool) { t.Error("macHeld was not stood in for"); return nil, false }
	macMemory = func() (Memory, bool) { t.Error("macMemory was not stood in for"); return Memory{}, false }
	runningPrograms = func() []string { t.Error("runningPrograms was not stood in for"); return nil }
	askClose = func(string) error { t.Error("askClose was not stood in for"); return errors.New("no") }
}

func TestCloseAsked(t *testing.T) {
	standIn(t)
	// The game goes when asked, a moment later. The updater has no window, so
	// the request fails and it stays. Mail is not running. Nothing else is
	// asked, though more is running.
	running := map[string]bool{"Game.exe": true, "updater.exe": true, "browser.exe": true, "dwm.exe": true}
	polls, gameAsked := 0, -1
	runningPrograms = func() []string {
		polls++
		if gameAsked >= 0 && polls > gameAsked+2 {
			delete(running, "Game.exe")
		}
		var names []string
		for name := range running {
			names = append(names, name)
		}
		return names
	}
	var asked []string
	askClose = func(name string) error {
		asked = append(asked, name)
		if name == "game" {
			gameAsked = polls
			return nil
		}
		return errors.New("exit status 1")
	}
	before := []Held{{Name: "Game", MiB: 205}, {Name: "browser", MiB: 900}}
	lines, closed := closeAsked([]string{"game", "Updater", "mail"}, before, false)
	if want := []string{"game", "Updater"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q to close; want only %q", asked, want)
	}
	if closed != 1 || len(lines) != 3 {
		t.Fatalf("closeAsked = %d closed, %q; want 1 closed and three lines", closed, lines)
	}
	if lines[0] != "mail is not running." ||
		lines[1] != "game closed. It held up to 0.2 GB of graphics memory." ||
		!strings.HasPrefix(lines[2], "Updater is still running and was left so. Either it is asking whether to save your work, or it keeps running in the background.") {
		t.Errorf("closeAsked lines = %q", lines)
	}
	if !running["browser.exe"] || !running["dwm.exe"] {
		t.Error("a program that was not named is gone")
	}

	// Everything named goes at once: no waiting out the limit, and no figure
	// for a program that held nothing.
	closeWait = time.Minute
	gone := false
	runningPrograms = func() []string {
		if gone {
			return []string{"Finder"}
		}
		return []string{"Finder", "Notes"}
	}
	askClose = func(string) error { gone = true; return nil }
	began := time.Now()
	lines, closed = closeAsked([]string{"Notes"}, nil, true)
	if closed != 1 || !reflect.DeepEqual(lines, []string{"Notes closed."}) || time.Since(began) > 10*time.Second {
		t.Errorf("closeAsked = %d closed, %q after %s", closed, lines, time.Since(began))
	}

	// When the running programs cannot be listed, nothing is asked.
	runningPrograms = func() []string { return nil }
	askClose = func(name string) error { t.Errorf("asked %s to close without a list of what runs", name); return nil }
	if lines, closed := closeAsked([]string{"Notes"}, nil, true); closed != 0 || len(lines) != 1 || !strings.Contains(lines[0], "asked none") {
		t.Errorf("closeAsked without a list = %d closed, %q", closed, lines)
	}
}

// -close from the list to the figure freed, with the machine stood in for.
func TestClosePrograms(t *testing.T) {
	standIn(t)
	const card = "luid_0x00000000_0x00001234"
	running := map[string]bool{"editor.exe": true, "game.exe": true, "dwm.exe": true, "browser.exe": true}
	gpuHeld = func() ([]Held, string, bool) {
		return []Held{{Name: "game", MiB: 1500}, {Name: "editor", MiB: 1024}, {Name: "dwm", MiB: 400}}, card, true
	}
	gpuInUse = func(adapter string) (int, bool) {
		if adapter != card {
			t.Errorf("gpuInUse read %q; want the adapter the programs were read on", adapter)
		}
		if running["editor.exe"] {
			return 3072, true
		}
		return 2048, true
	}
	runningPrograms = func() []string {
		var names []string
		for name := range running {
			names = append(names, name)
		}
		return names
	}
	var asked []string
	askClose = func(name string) error {
		asked = append(asked, name)
		if name == "editor" {
			delete(running, "editor.exe")
		}
		return nil // the game is asked too, and asks about saving
	}
	var out strings.Builder
	closePrograms(&out, "editor, game, notes, dwm", "windows")
	want := strings.Join([]string{
		"Not asked: dwm is part of Windows, and llmpool leaves Windows alone.",
		"Asking editor, game, notes to close...",
		"notes is not running.",
		"editor closed. It held up to 1.0 GB of graphics memory.",
		"game is still running and was left so. Either it is asking whether to save your work, or it keeps running in the background. llmpool forces nothing: close it yourself if you want its memory.",
		"Graphics memory in use: 3.0 GB before, 2.0 GB now: 1.0 GB freed.",
	}, "\n") + "\n"
	if out.String() != want {
		t.Errorf("closePrograms wrote:\n%s\nwant:\n%s", out.String(), want)
	}
	if !reflect.DeepEqual(asked, []string{"editor", "game"}) || !running["browser.exe"] || !running["dwm.exe"] {
		t.Errorf("asked %q; want only editor and game, and nothing else touched", asked)
	}

	// Where -close does not work, nothing is read or asked.
	out.Reset()
	closePrograms(&out, "editor", "linux")
	if out.String() != "-close works on Windows and on a Mac. Nothing was asked to close.\n" {
		t.Errorf("closePrograms on Linux wrote %q", out.String())
	}
}

func TestGainLine(t *testing.T) {
	for _, c := range []struct {
		was, now int
		mac      bool
		want     string
	}{
		{1946, 1024, false, "Graphics memory in use: 1.9 GB before, 1.0 GB now: 0.9 GB freed."},
		{1946, 1930, false, "Graphics memory in use: 1.9 GB before, 1.9 GB now."},
		{1946, 2100, false, "Graphics memory in use: 1.9 GB before, 2.1 GB now."},
		{6349, 8602, true, "Memory really free: 6.2 GB before, 8.4 GB now: 2.2 GB freed."},
		{6349, 6000, true, "Memory really free: 6.2 GB before, 5.9 GB now."},
	} {
		if got := gainLine(c.was, c.now, c.mac); got != c.want {
			t.Errorf("gainLine(%d, %d, %v) = %q; want %q", c.was, c.now, c.mac, got, c.want)
		}
	}
}
