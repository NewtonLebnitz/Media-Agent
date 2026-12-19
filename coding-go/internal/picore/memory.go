package picore

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// MiB. Keep the emergency reserve throughout the job. Only a new WSL
// process pays the estimated boot cost. A live, acknowledged worker uses
// the remaining budget for the toolchain or for another isolated check.
const (
	minRAM    = 410
	minCommit = 1200
	// Early peak drops across ten local traces, rounded up in 256 MiB
	// steps. Heuristics for admission, not hard limits on a guest.
	bootRAM    = 1792
	bootCommit = 2048
)

var errPressure = errors.New("insufficient memory for isolated Go checks")

type memoryPhase struct {
	name          string
	ram, commit   uint64
	polls, needed int
}

var (
	launchWSL = memoryPhase{"WSL launch", minRAM + bootRAM, minCommit + bootCommit, 10, 3}
	prepareGo = memoryPhase{"Go setup", 820, 1670, 40, 3}
	runGo     = memoryPhase{"Go command", 820, 1670, 10, 1}
)

func unsafePressure(ram, commit uint64) bool { return ram < minRAM || commit < minCommit }

// Sample again on brief dips. Require three consecutive good readings
// before boot and before unpacking the SDK. The driver's BOOT handshake
// expires in 20 s. Never wait through a critical reading or cancellation.
func (p memoryPhase) wait(ctx context.Context, sample func() (uint64, uint64), interval time.Duration) error {
	stable := 0
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		ram, commit := sample()
		if ram >= p.ram && commit >= p.commit {
			stable++
			if stable >= p.needed {
				return ctx.Err()
			}
		} else {
			stable = 0
		}
		if unsafePressure(ram, commit) || i >= p.polls {
			return fmt.Errorf("%w: %s deferred (available/required: RAM %d/%d MiB, commit %d/%d MiB, stable samples %d/%d)", errPressure, p.name, ram, p.ram, commit, p.commit, stable, p.needed)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
