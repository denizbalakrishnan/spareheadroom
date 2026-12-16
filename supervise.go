package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// With "supervise": true, `llmpool start` leaves `llmpool supervise` running.
// When a worker's rpc-server dies, llama.cpp ends llama-server within about 3 s
// and has no way to reconnect (b12774). The supervisor waits until the worker
// answers again and loads the pool once more, through the same memory checks
// as start.

const (
	maxRestarts = 3 // in any hour; a worker that keeps dropping needs a person
	stampLayout = "2006-01-02 15:04:05"
)

// How long to wait between two loads; tests shorten them. A Mac froze once when
// a pool was loaded again 3 s after a stop, with its memory nearly full.
var (
	macPause    = 60 * time.Second
	workerPause = 10 * time.Second
)

// How often llama-server and the workers are checked, and how long a worker
// has to take a connection and answer it; tests shorten the last two.
var (
	supervisePoll = 2 * time.Second
	workerPoll    = 5 * time.Second
	helloWait     = 5 * time.Second
)

var errStopping = errors.New("the pool is being stopped")

// stoppingPath is the marker stop leaves while it ends the pool.
func stoppingPath() string { return filepath.Join(stateDir(), "stopping") }

func beingStopped() bool {
	_, err := os.Stat(stoppingPath())
	return err == nil
}

// say writes one line of the supervisor's log. status shows the last one
// while llama-server is down.
func say(format string, args ...any) {
	fmt.Println(time.Now().Format(stampLayout), fmt.Sprintf(format, args...))
}

type step int

const (
	watch    step = iota // llama-server is running
	leave                // the pool is being stopped
	otherEnd             // llama-server ended, and not because a worker went away
	tooMany              // it was started again maxRestarts times in the past hour
	restart
)

// nextStep decides what the supervisor does about llama-server.
func nextStep(stopping, hostAlive, workerLost bool, restarts []time.Time, now time.Time) step {
	switch {
	case stopping:
		return leave
	case hostAlive:
		return watch
	case !workerLost:
		return otherEnd
	case recentCount(restarts, now) >= maxRestarts:
		return tooMany
	}
	return restart
}

// recentCount is how many of times fall in the hour before now.
func recentCount(times []time.Time, now time.Time) int {
	n := 0
	for _, t := range times {
		if now.Sub(t) < time.Hour {
			n++
		}
	}
	return n
}

// reloadAt is when the model may be loaded again, given when llama-server
// failed and when every worker answered again. A Mac gets at least macPause
// from the failure to take back its memory.
func reloadAt(failed, back time.Time, mac bool) time.Time {
	at := back.Add(workerPause)
	if mac && at.Before(failed.Add(macPause)) {
		at = failed.Add(macPause)
	}
	return at
}

// hasMac reports whether any machine in the pool is a Mac.
func hasMac(cfg *Config) bool {
	if runtime.GOOS == "darwin" {
		return true
	}
	for _, w := range cfg.Workers {
		if slices.ContainsFunc(w.Devices, func(d string) bool { return strings.HasPrefix(d, "MTL") }) {
			return true
		}
	}
	return false
}

func cmdSupervise(path string) error {
	cfg, err := loadConfig(path)
	if err != nil {
		return err
	}
	cfg.deviceWait = time.Minute
	var restarts []time.Time
	watched, misses := 0, 0
	for {
		st, err := loadState()
		// Another program, such as a virus scanner, can hold the file for a moment.
		if err != nil && misses < 5 {
			misses++
			time.Sleep(supervisePoll)
			continue
		}
		if err != nil || st == nil {
			return err // no state: the pool was stopped
		}
		misses = 0
		h := st.find("host")
		if h < 0 {
			return errors.New("state.json lists no llama-server to watch")
		}
		host := st.Procs[h]
		up := alive(host)
		if up && host.PID != watched {
			say("watching llama-server (pid %d)", host.PID)
			watched = host.PID
		}
		lost := !up && logTailHas(host.Log, rpcGaveUp)
		switch nextStep(beingStopped(), up, lost, restarts, time.Now()) {
		case watch:
			time.Sleep(supervisePoll)
		case leave:
			return nil
		case otherEnd:
			say("llama-server ended for another reason; not restarting. See %s", host.Log)
			return nil
		case tooMany:
			say("giving up: a worker was lost %d times within an hour. Check the workers, then run `llmpool stop` and `llmpool start`", maxRestarts)
			return nil
		case restart:
			restarts = append(restarts, time.Now())
			err := recoverPool(cfg, st, h)
			if errors.Is(err, errStopping) {
				return nil
			}
			if err != nil {
				say("restart failed: %v", err)
			}
		}
	}
}

// recoverPool waits until every worker answers, then plans and loads the pool
// as start does, putting the new llama-server in slot h of st.
func recoverPool(base *Config, st *State, h int) error {
	failed := time.Now()
	say("llama-server stopped because a worker stopped answering")
	cfg, err := freshConfig(base, st)
	if err != nil {
		return err
	}
	if err := waitForWorkers(cfg, st, failed); err != nil {
		return err
	}
	if at := reloadAt(failed, time.Now(), hasMac(cfg)); time.Now().Before(at) {
		say("every worker answers; loading again at %s", at.Format("15:04:05"))
		time.Sleep(time.Until(at))
	}
	if beingStopped() {
		return errStopping
	}
	for _, w := range cfg.Workers {
		if w.via != "" && waitPort(context.Background(), w.via, 20*time.Second) != nil {
			return fmt.Errorf("the encrypted link to worker %q is not up; see %s", w.Name, filepath.Join(stateDir(), "tunnel-"+w.Name+".log"))
		}
	}
	say("planning the split")
	devs, plan, err := planPool(context.Background(), cfg)
	if err != nil {
		return err
	}
	printPlan(cfg, devs, plan)
	args, _ := startArgs(cfg, plan)
	say("loading the model")
	if err := cfg.waitForMemory(context.Background()); err != nil {
		return err
	}
	if beingStopped() {
		return errStopping
	}
	// llama-server reads the key file itself; a gone file is better said here.
	if _, err := st.apiKey(); err != nil {
		return err
	}
	if err := st.respawn(h, nil, exe(cfg, "llama-server"), args...); err != nil {
		return err
	}
	// The new llama-server is recorded; stop, waiting for this process to end,
	// then reads it and stops it.
	if beingStopped() {
		return errStopping
	}
	if err := waitHealthy(context.Background(), st.serverURL(), st.Procs[h], nil); err != nil {
		return err
	}
	say("pool back after %ds", int(time.Since(failed).Seconds()))
	return nil
}

// freshConfig copies the settings for one more plan, with the encrypted links
// st records. The copy starts from the margins the file sets, not those the
// last plan worked out from a Mac's memory at the time.
func freshConfig(base *Config, st *State) (*Config, error) {
	cfg := *base
	cfg.MarginMiB = maps.Clone(base.MarginMiB)
	cfg.Workers = slices.Clone(base.Workers)
	cfg.upstream = st.Upstream // the port the relay passes to
	cfg.noDraft = st.NoDraft
	for i, w := range cfg.Workers {
		if w.Secret == "" {
			continue
		}
		if cfg.Workers[i].via = st.Tunnels[w.Name]; cfg.Workers[i].via == "" {
			return nil, fmt.Errorf("state.json records no encrypted link for worker %q; run `llmpool stop` and `llmpool start`", w.Name)
		}
	}
	return &cfg, nil
}

// waitForWorkers starts again any worker or encrypted link this machine runs
// that has ended, and returns once every worker answers.
func waitForWorkers(cfg *Config, st *State, failed time.Time) error {
	shown := ""
	// Each is started again once: one that ends again at once, say because its
	// port is taken, would otherwise be restarted every round and lose its log.
	revived := map[string]bool{}
	// A stuck rpc-server queues one connection (it listens with a backlog of 1)
	// and refuses the rest, so a worker once found silent is called silent
	// until it answers.
	silentOnce := map[string]bool{}
	for {
		if beingStopped() {
			return errStopping
		}
		if err := reviveLocal(cfg, st, revived); err != nil {
			return err
		}
		if beingStopped() {
			return errStopping
		}
		i := slices.IndexFunc(cfg.Workers, func(w Worker) bool {
			r := ask(w)
			if r == silent {
				silentOnce[w.Name] = true
			}
			return r != answered
		})
		if i < 0 {
			return nil
		}
		w := cfg.Workers[i]
		if line := waitingLine(w, silentOnce[w.Name], failed); line != shown {
			say("%s", line)
			shown = line
		}
		time.Sleep(workerPoll)
	}
}

// waitingLine is what the supervisor says, and status shows, while it waits
// for w. A silent worker is waited for like an absent one: loading the model
// again would only fail on it, and use up a restart.
func waitingLine(w Worker, quiet bool, since time.Time) string {
	line := fmt.Sprintf("waiting for worker %s at %s since %s", w.Name, w.Addr, since.Format("15:04:05"))
	switch {
	case quiet && w.Local:
		line += ": it takes connections but does not answer. Run `llmpool stop`, then `llmpool start`."
	case quiet:
		line += ": it takes connections but does not answer. Start `llmpool worker` again on that machine."
	}
	return line
}

// reviveLocal starts again, on their recorded addresses, the workers and
// encrypted links this machine started that have ended, except those in revived.
func reviveLocal(cfg *Config, st *State, revived map[string]bool) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	for i, p := range st.Procs {
		kind, name, _ := strings.Cut(p.role(), "-")
		j := slices.IndexFunc(cfg.Workers, func(w Worker) bool { return w.Name == name })
		if j < 0 || revived[p.role()] || alive(p) {
			continue
		}
		w := cfg.Workers[j]
		switch {
		case kind == "worker" && w.Local:
			err = st.respawn(i, nil, exe(cfg, "ggml-rpc-server"), localWorkerArgs(w)...)
		case kind == "tunnel" && w.via != "":
			env, args := tunnelArgs(w, w.via)
			err = st.respawn(i, env, self, args...)
		default:
			continue
		}
		if err != nil {
			return fmt.Errorf("worker %q: %w", w.Name, err)
		}
		revived[p.role()] = true
		say("started %s again", p.role())
	}
	return nil
}

// reply is what a check finds at a worker's address.
type reply int

const (
	refused  reply = iota // nothing took the connection
	silent                // something took it, but no rpc-server answered
	answered              // rpc-server answered llama.cpp's hello
)

// ask checks that w's rpc-server is serving, by sending the hello llama.cpp
// sends first; with a secret, over the encrypted link. A connection alone
// proves little: rpc-server serves one host at a time, and one still waiting
// on a host whose link died without closing keeps queueing connections it
// never answers. ask runs only while llama-server is down, and a healthy
// rpc-server takes its close as an ordinary goodbye.
func ask(w Worker) reply {
	var c net.Conn
	var err error
	if w.Secret != "" {
		key, _ := parseSecret(w.Secret)
		c, err = dialSecure(w.Addr, key)
	} else {
		c, err = net.DialTimeout("tcp", w.Addr, helloWait)
	}
	if err != nil {
		return refused
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(helloWait))
	if !rpcHello(c) {
		return silent
	}
	return answered
}

// rpcHello sends llama.cpp's hello (b12774, ggml-rpc.cpp and transport.h):
// command 14, the request's size in 8 bytes, then 24 bytes of transport
// capabilities, all zero for plain TCP. rpc-server answers with a size of 28,
// then its version, flags and capabilities. Sizes go in the sender's byte
// order, which is little-endian on every machine llmpool runs on.
func rpcHello(c net.Conn) bool {
	const cmdHello, capsSize, replySize = 14, 24, 4 + 24
	req := make([]byte, 1+8+capsSize)
	req[0] = cmdHello
	binary.LittleEndian.PutUint64(req[1:], capsSize)
	if _, err := c.Write(req); err != nil {
		return false
	}
	rsp := make([]byte, 8+replySize)
	if _, err := io.ReadFull(c, rsp); err != nil {
		return false
	}
	return binary.LittleEndian.Uint64(rsp) == replySize
}

// restarting returns the supervisor's last line while it waits to start
// llama-server again, and false when no supervisor runs or llama-server is up.
func (s *State) restarting() (string, bool) {
	sup, host := s.find("supervise"), s.find("host")
	if sup < 0 || host < 0 || alive(s.Procs[host]) || !alive(s.Procs[sup]) {
		return "", false
	}
	data, _ := os.ReadFile(s.Procs[sup].Log)
	return lastNews(string(data)), true
}

// lastNews is the last line of the supervisor's log, without its time.
func lastNews(log string) string {
	lines := strings.Split(strings.TrimSpace(log), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if len(last) > len(stampLayout) {
		if _, err := time.Parse(stampLayout, last[:len(stampLayout)]); err == nil {
			return strings.TrimSpace(last[len(stampLayout):])
		}
	}
	return last
}
