// Package guard stops ldev's services if ldev itself dies without stopping them (SIGKILL, a
// crash, a panic in any goroutine).
//
// ldev starts a copy of itself in guard mode and keeps the write end of a pipe to it. The kernel
// closes that pipe however ldev exits. ldev registers each process group it starts; on a normal
// shutdown it sends "exit" first. If the pipe closes without "exit", ldev died, and the guard
// sends SIGTERM to every registered process group, then SIGKILL after the grace period.
package guard

import (
	"fmt"
	"os"
	"sync"

	"github.com/rs/zerolog/log"
)

// EnvVar switches the ldev binary into guard mode. Its value is the grace period (e.g. "5s").
const EnvVar = "LDEV_INTERNAL_GUARD"

// pipeFD is the guard's file descriptor for the read end of the pipe (the first ExtraFiles entry).
const pipeFD = 3

const exitMessage = "exit"

// Guard is ldev's handle on the guard process. A nil *Guard is valid and does nothing.
type Guard struct {
	mu     sync.Mutex
	w      *os.File
	broken bool
}

// Register asks the guard to stop the process group led by pgid if ldev dies.
func (g *Guard) Register(pgid int) {
	g.send(fmt.Sprintf("+%d", pgid))
}

// Unregister tells the guard that the process group led by pgid has exited. Its ID may be reused
// by an unrelated process group later, which the guard must then leave alone.
func (g *Guard) Unregister(pgid int) {
	g.send(fmt.Sprintf("-%d", pgid))
}

// Release tells the guard that ldev has stopped everything itself, and lets the guard exit.
// Call it only after a successful shutdown: if ldev dies before Release, the guard cleans up.
func (g *Guard) Release() {
	if g == nil {
		return
	}
	g.send(exitMessage)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.w.Close()
}

func (g *Guard) send(message string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return
	}
	if _, err := fmt.Fprintln(g.w, message); err != nil {
		g.broken = true
		log.Warn().Err(err).Msg("the guard process is gone; services won't be stopped if ldev is killed")
	}
}
