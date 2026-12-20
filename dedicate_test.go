package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func dedicateFlags(t *testing.T, args ...string) *flag.FlagSet {
	t.Helper()
	fs := flag.NewFlagSet("sphr dedicate", flag.ContinueOnError)
	workerFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return fs
}

var someone = dedication{
	Program: `C:\Users\some one\AppData\Local\spareheadroom\bin\sphr.exe`,
	Args:    []string{"worker", "-listen=0.0.0.0:50052", "-secret", `-llama=D:\tools <new> & co\llama dir\`},
	User:    `EXAMPLE-PC\someone`,
	SID:     "S-1-5-21-1111111111-2222222222-3333333333-1001",
	Home:    `C:\Users\some one`,
}

func TestQuoteArg(t *testing.T) {
	for arg, want := range map[string]string{
		`worker`:                    `worker`,
		`-listen=0.0.0.0:50052`:     `-listen=0.0.0.0:50052`,
		`C:\plain\path\`:            `C:\plain\path\`,
		``:                          `""`,
		`-allow=10.0.0.1, 10.0.0.2`: `"-allow=10.0.0.1, 10.0.0.2"`,
		// A backslash before the closing quote would otherwise swallow it.
		`-llama=C:\Program Files\llama\`: `"-llama=C:\Program Files\llama\\"`,
		`say "hi"`:                       `"say \"hi\""`,
		`a\"b`:                           `"a\\\"b"`,
		`a\\b c`:                         `"a\\b c"`,
	} {
		if got := quoteArg(arg); got != want {
			t.Errorf("quoteArg(%q) = %s; want %s", arg, got, want)
		}
	}
	if got := quoteArgs([]string{"worker", "-cache", `-llama=D:\my tools\llama`}); got != `worker -cache "-llama=D:\my tools\llama"` {
		t.Errorf("quoteArgs = %s", got)
	}
}

func TestWorkerArgs(t *testing.T) {
	fs := dedicateFlags(t, "-secret", "-listen", "0.0.0.0:50052", "-cache=false", "-allow", "192.168.1.10, 192.168.1.11", "-threads", "6")
	want := []string{"worker", "-allow=192.168.1.10, 192.168.1.11", "-listen=0.0.0.0:50052", "-secret", "-threads=6"}
	if got := workerArgs(fs); !reflect.DeepEqual(got, want) {
		t.Errorf("workerArgs = %q; want %q", got, want)
	}
	if got := workerArgs(dedicateFlags(t)); !reflect.DeepEqual(got, []string{"worker"}) {
		t.Errorf("workerArgs with no options = %q", got)
	}
	// At startup the working folder is another, so a relative -llama is made whole.
	abs, err := filepath.Abs(filepath.Join("tools", "llama"))
	if err != nil {
		t.Fatal(err)
	}
	if got := workerArgs(dedicateFlags(t, "-llama", filepath.Join("tools", "llama"))); !reflect.DeepEqual(got, []string{"worker", "-llama=" + abs}) {
		t.Errorf("workerArgs with a relative -llama = %q; want it as %s", got, abs)
	}
}

// A worker open to anyone says so when it is dedicated, as it would say at
// each start to nobody; with -allow or -secret it does not.
func TestDedicateOpenWarning(t *testing.T) {
	useStateDir(t)
	if err := os.WriteFile(filepath.Join(stateDir(), "worker-secret"), []byte("00112233445566778899aabbccddeeff"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		warn bool
	}{
		{[]string{"-listen", "0.0.0.0:50052"}, true},
		{[]string{"-listen", "0.0.0.0:50052", "-allow", "192.168.1.10"}, false},
		{[]string{"-listen", "0.0.0.0:50052", "-secret"}, false},
	} {
		var out bytes.Buffer
		if err := cmdDedicate(dedicateFlags(t, c.args...), &out); err != nil {
			t.Fatalf("cmdDedicate(%q) = %v", c.args, err)
		}
		if got := strings.Contains(out.String(), openWarning("0.0.0.0:50052")); got != c.warn {
			t.Errorf("cmdDedicate(%q) warned: %v; want %v\n%s", c.args, got, c.warn, out.String())
		}
	}
}

func TestDedicateRefused(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "lend to nobody"},
		{[]string{"-listen", "localhost:50052"}, "lend to nobody"},
		{[]string{"-listen", "50052"}, "-listen"},
		{[]string{"-listen", "0.0.0.0:50052", "-allow", "my-pc"}, "-allow"},
		{[]string{"-listen", "0.0.0.0:50052", "-close", "editor"}, "-close"},
		{[]string{"-listen", "0.0.0.0:50052", "-secret", "-show-secret"}, "-show-secret"},
		{[]string{"-listen", "0.0.0.0:50052", "-show-secret"}, "-show-secret"},
		{[]string{"-listen", "0.0.0.0:50052", "-new-secret"}, "-new-secret"},
		{[]string{"-listen", "0.0.0.0:50052", "-secret"}, "no worker secret yet"},
	} {
		err := dedicateRefused(dedicateFlags(t, c.args...), dir)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("dedicateRefused(%q) = %v; want a one-line refusal with %q", c.args, err, c.want)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "worker-secret"), []byte("00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := dedicateRefused(dedicateFlags(t, "-listen", "0.0.0.0:50052", "-secret", "-cache"), dir); err != nil {
		t.Errorf("dedicateRefused with a stored secret = %v", err)
	}
}

// readXML decodes a definition whatever encoding its first line names.
func readXML(t *testing.T, s string, v any) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(s))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
}

func TestTaskDefinition(t *testing.T) {
	var got struct {
		Delay     string `xml:"Triggers>BootTrigger>Delay"`
		User      string `xml:"Principals>Principal>UserId"`
		Logon     string `xml:"Principals>Principal>LogonType"`
		RunLevel  string `xml:"Principals>Principal>RunLevel"`
		NoBattery string `xml:"Settings>DisallowStartIfOnBatteries"`
		TimeLimit string `xml:"Settings>ExecutionTimeLimit"`
		Priority  string `xml:"Settings>Priority"`
		Command   string `xml:"Actions>Exec>Command"`
		Arguments string `xml:"Actions>Exec>Arguments"`
	}
	def := taskDefinition(someone)
	readXML(t, def, &got)
	want := got
	want.Delay, want.User, want.Logon, want.RunLevel = "PT30S", someone.SID, "S4U", "LeastPrivilege"
	want.NoBattery, want.TimeLimit, want.Priority = "false", "PT0S", "4"
	want.Command = someone.Program
	want.Arguments = `worker -listen=0.0.0.0:50052 -secret "-llama=D:\tools <new> & co\llama dir\\"`
	if got != want {
		t.Errorf("the definition reads back as %+v\nwant %+v", got, want)
	}
	if strings.Contains(def, "Password") || strings.Contains(def, "LogonTrigger") {
		t.Errorf("the task should start with the PC and store no password:\n%s", def)
	}

	data := dedicationBytes(someone, "windows")
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xFE {
		t.Fatalf("the file starts % X; want the UTF-16 BOM", data[:4])
	}
	units := make([]uint16, (len(data)-2)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[2+2*i:])
	}
	if string(utf16.Decode(units)) != def {
		t.Error("the file does not hold the definition")
	}
}

func TestUTF16File(t *testing.T) {
	if data := utf16File("A\u00e9\U0001F600"); !bytes.Equal(data, []byte{0xFF, 0xFE, 'A', 0, 0xE9, 0, 0x3D, 0xD8, 0x00, 0xDE}) {
		t.Errorf("utf16File = % X", data)
	}
}

func TestLaunchdPlist(t *testing.T) {
	d := dedication{
		Program: "/Users/someone/.local/bin/sphr",
		Args:    []string{"worker", "-listen=0.0.0.0:50052", "-llama=/Users/someone/llama <a&b>"},
		User:    "someone", Home: "/Users/someone",
	}
	var got struct {
		Keys    []string `xml:"dict>key"`
		Strings []string `xml:"dict>string"`
		Args    []string `xml:"dict>array>string"`
	}
	readXML(t, launchdPlist(d), &got)
	if want := append([]string{d.Program}, d.Args...); !reflect.DeepEqual(got.Args, want) {
		t.Errorf("ProgramArguments = %q; want %q", got.Args, want)
	}
	if !reflect.DeepEqual(got.Strings, []string{launchdLabel, "someone"}) || !strings.Contains(launchdPlist(d), "<string>/Users/someone</string>") {
		t.Errorf("label and user = %q\n%s", got.Strings, launchdPlist(d))
	}
}

func TestSystemdUnit(t *testing.T) {
	d := dedication{
		Program: "/home/someone/.local/bin/sphr",
		Args:    []string{"worker", "-listen=0.0.0.0:50052", `-llama=/home/someone/my "llama" 100%`},
		User:    "someone",
	}
	unit := systemdUnit(d)
	for _, want := range []string{
		"User=someone\n",
		`ExecStart=/home/someone/.local/bin/sphr worker -listen=0.0.0.0:50052 "-llama=/home/someone/my \"llama\" 100%%"` + "\n",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("the unit lacks %q:\n%s", want, unit)
		}
	}
	if got := systemdArg("$HOME"); got != "$$HOME" {
		t.Errorf("systemdArg($HOME) = %s", got)
	}
}

func TestDedicationText(t *testing.T) {
	for goos, wants := range map[string][]string{
		"windows": {
			`schtasks /Create /TN "sphr worker" /XML "C:\Users\someone\AppData\Local\spareheadroom\sphr-worker.xml"`,
			`schtasks /Delete /TN "sphr worker" /F`,
			"spareheadroom has not created the task, and has changed nothing else.",
			`"C:\Users\some one\AppData\Local\spareheadroom\bin\sphr.exe" worker -listen=0.0.0.0:50052 -secret`,
			`as EXAMPLE-PC\someone with no password stored`,
		},
		"darwin": {
			"sudo install -m 644 -o root -g wheel 'C:\\Users\\someone\\AppData\\Local\\spareheadroom\\sphr-worker.xml' /Library/LaunchDaemons/com.spareheadroom.worker.plist",
			"sudo launchctl bootstrap system /Library/LaunchDaemons/com.spareheadroom.worker.plist",
			"sudo launchctl bootout system/com.spareheadroom.worker",
			"spareheadroom has not installed it", "<key>ProgramArguments</key>", "never been tried on a Mac",
		},
		"linux": {
			"sudo systemctl enable sphr-worker.service",
			"sudo systemctl disable --now sphr-worker.service",
			"sudo rm /etc/systemd/system/sphr-worker.service",
			"spareheadroom has not installed it", "ExecStart=", "never been tried on Linux",
		},
	} {
		text := strings.Join(dedicationText(someone, goos, `C:\Users\someone\AppData\Local\spareheadroom\sphr-worker.xml`), "\n")
		wants = append(wants, "Untested: whether a worker started with no one logged in can use the graphics card", "sphr find", "the secret is not written into the definition")
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s: the text lacks %q:\n%s", goos, want, text)
			}
		}
	}
}

func TestWriteDedication(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spareheadroom")
	for goos, name := range map[string]string{"windows": "sphr-worker.xml", "darwin": "com.spareheadroom.worker.plist", "linux": "sphr-worker.service"} {
		path, err := writeDedication(someone, goos, dir)
		if err != nil || path != filepath.Join(dir, name) {
			t.Fatalf("writeDedication(%s) = %s, %v", goos, path, err)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, dedicationBytes(someone, goos)) {
			t.Errorf("%s: the file does not hold the definition: %v", goos, err)
		}
	}
}
