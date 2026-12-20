package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// `sphr worker -close NAMES` asks the programs named to close before the
// worker lends, so the host's plan counts the memory they give back. It only
// asks: nothing is forced, and nothing that was not named is touched.

// How long a program asked to close is waited for, how often it is looked
// for, and how long its memory takes to come back; tests shorten them.
var (
	closeWait   = 8 * time.Second
	closePoll   = 500 * time.Millisecond
	closeSettle = time.Second
)

// closeNames reads the -close list. It returns the programs to ask and a line
// for each name it will not act on.
func closeNames(list string, mac bool) (names, refused []string) {
	system, parts := "Windows", windowsParts
	if mac {
		system, parts = "macOS", macParts
	}
	seen := map[string]bool{}
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		key := programKey(name)
		switch {
		case key == "" || seen[key]:
		// taskkill reads * and ? as "every program that matches", and a leading
		// - or / as an option; the quote would end the name in the Mac's script.
		case strings.ContainsAny(name, `*?"\/:<>|`) || strings.HasPrefix(name, "-") || cleanName(name) != name:
			refused = append(refused, fmt.Sprintf("Not asked: %q is not one program's name. Name each program as Task Manager or Activity Monitor shows it, without a folder.", name))
		case parts[key]:
			refused = append(refused, fmt.Sprintf("Not asked: %s is part of %s, and spareheadroom leaves %s alone.", name, system, system))
		case ownProgram(key):
			refused = append(refused, fmt.Sprintf("Not asked: %s is spareheadroom's own or llama.cpp's. `sphr stop` stops a pool.", name))
		case runsThis(key):
			refused = append(refused, fmt.Sprintf("Not asked: this worker runs inside %s, and closing it would end the worker too.", name))
		default:
			names = append(names, name)
		}
		seen[key] = true
	}
	return names, refused
}

// closeRefused checks once more, just before a program is asked, that its
// name is one closeNames accepts as it stands.
func closeRefused(name string, mac bool) error {
	if names, refused := closeNames(name, mac); len(refused) > 0 || len(names) != 1 || names[0] != name {
		return errors.New("not a name spareheadroom asks to close")
	}
	return nil
}

// closeCommand is how a Mac application is asked to quit. Told to quit, an
// application that is not running would first be started, so the script
// checks. name has passed closeRefused, so it holds no quote.
func closeCommand(name string) []string {
	app := strings.TrimSuffix(name, ".app")
	return []string{"osascript", "-e", `if application "` + app + `" is running then tell application "` + app + `" to quit`}
}

// closeAsked asks each of names that is running to close, waits up to
// closeWait for them to go, and returns a line about each with how many
// closed. before is what each program held.
func closeAsked(names []string, before []Held, mac bool) (lines []string, closed int) {
	up := func() map[string]bool {
		keys := map[string]bool{}
		for _, name := range runningPrograms() {
			keys[programKey(name)] = true
		}
		return keys
	}
	now := up()
	if len(now) == 0 {
		return []string{"spareheadroom could not list the programs running here, so it asked none to close."}, 0
	}
	var asked []string
	for _, name := range names {
		if !now[programKey(name)] {
			lines = append(lines, name+" is not running.")
			continue
		}
		// The request can fail, as it does for a program with no window. Whether
		// the program went is what counts, and that is checked below.
		askClose(name)
		asked = append(asked, name)
	}
	for deadline := time.Now().Add(closeWait); len(asked) > 0; time.Sleep(closePoll) {
		now = up()
		if time.Now().After(deadline) || !slices.ContainsFunc(asked, func(name string) bool { return now[programKey(name)] }) {
			break
		}
	}
	kind := "graphics memory"
	if mac {
		kind = "memory"
	}
	for _, name := range asked {
		if now[programKey(name)] {
			lines = append(lines, name+" is still running and was left so. Either it is asking whether to save your work, or it keeps running in the background. spareheadroom forces nothing: close it yourself if you want its memory.")
			continue
		}
		closed++
		line := name + " closed."
		if i := slices.IndexFunc(before, func(h Held) bool { return programKey(h.Name) == programKey(name) }); i >= 0 && before[i].MiB > 0 {
			line += fmt.Sprintf(" It held up to %.1f GB of %s.", float64(before[i].MiB)/1024, kind)
		}
		lines = append(lines, line)
	}
	return lines, closed
}

// fastMemory is the reading a closed program should move: graphics memory in
// use on the adapter that was read on a Windows PC, memory really free on a Mac.
func fastMemory(mac bool, adapter string) (int, bool) {
	if mac {
		mem, ok := macMemory()
		return mem.AvailMiB, ok
	}
	return gpuInUse(adapter)
}

// gainLine says what the machine gained, from fastMemory before and after.
func gainLine(was, now int, mac bool) string {
	line, gained := fmt.Sprintf("Graphics memory in use: %.1f GB before, %.1f GB now", float64(was)/1024, float64(now)/1024), was-now
	if mac {
		line, gained = fmt.Sprintf("Memory really free: %.1f GB before, %.1f GB now", float64(was)/1024, float64(now)/1024), now-was
	}
	if gained < 52 { // under 0.1 GB
		return line + "."
	}
	return line + fmt.Sprintf(": %.1f GB freed.", float64(gained)/1024)
}

// closePrograms carries out -close on a machine running goos and writes how it went.
func closePrograms(w io.Writer, list, goos string) {
	mac := goos == "darwin"
	names, refused := closeNames(list, mac)
	for _, line := range refused {
		fmt.Fprintln(w, line)
	}
	if len(names) == 0 {
		return
	}
	if goos != "windows" && !mac {
		fmt.Fprintln(w, "-close works on Windows and on a Mac. Nothing was asked to close.")
		return
	}
	before, adapter, _ := machineHeld(mac)
	was, read := fastMemory(mac, adapter)
	fmt.Fprintf(w, "Asking %s to close...\n", strings.Join(names, ", "))
	lines, closed := closeAsked(names, before, mac)
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
	if closed == 0 || !read {
		return
	}
	// A program's memory comes back a moment after it ends.
	time.Sleep(closeSettle)
	if now, ok := fastMemory(mac, adapter); ok {
		fmt.Fprintln(w, gainLine(was, now, mac))
	}
}
