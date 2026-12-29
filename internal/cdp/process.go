package cdp

import (
	"os"
	"os/exec"
	"sync"
	"time"

	"geblang/internal/limits"
	"geblang/internal/sigexit"
)

// process is a running Chrome and its profile directory.
type process struct {
	cmd     *exec.Cmd
	profile string
	once    sync.Once
}

// live holds every Chrome that has started and not ended.
var live = struct {
	sync.Mutex
	set map[*process]struct{}
}{set: map[*process]struct{}{}}

var watchExit = sync.OnceFunc(func() {
	sigexit.OnExit(endLive)
	limits.OnExit(endLive)
})

// startChrome runs exe on a new profile. The lock keeps a Chrome from starting unseen while the program is ending.
func startChrome(exe string, args []string) (*process, *link, error) {
	watchExit()
	live.Lock()
	defer live.Unlock()
	profile, err := os.MkdirTemp("", "geblang-chrome-")
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command(exe)
	setProcessGroup(cmd)
	l, err := newLink(cmd)
	if err != nil {
		os.RemoveAll(profile)
		return nil, nil, err
	}
	defer l.release()
	cmd.Args = append(append(append(cmd.Args, l.args...), "--user-data-dir="+profile), args...)
	if err := cmd.Start(); err != nil {
		os.RemoveAll(profile)
		return nil, nil, err
	}
	p := &process{cmd: cmd, profile: profile}
	live.set[p] = struct{}{}
	return p, l, nil
}

// stop kills Chrome and removes its profile; a second call waits for the first.
func (p *process) stop() {
	p.once.Do(p.end)
	live.Lock()
	delete(live.set, p)
	live.Unlock()
}

func (p *process) end() {
	killProcessGroup(p.cmd)
	_ = p.cmd.Wait()
	// Chrome's child processes may still be writing for a moment after the kill.
	for deadline := time.Now().Add(time.Second); os.RemoveAll(p.profile) != nil && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
}

// endLive stops every Chrome as the program ends, and keeps the lock so that no other starts.
func endLive() {
	live.Lock()
	var running sync.WaitGroup
	for p := range live.set {
		running.Go(func() { p.once.Do(p.end) })
	}
	running.Wait()
}
