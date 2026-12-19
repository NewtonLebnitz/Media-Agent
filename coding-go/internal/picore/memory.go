package picore

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Keep a reserve for Windows in addition to the process-tree limit.
const (
	minRAM    = 410
	minCommit = 1200
)

var errPressure = errors.New("insufficient memory for native Go checks")

var runGo = memoryPhase{minRAM + 512, minCommit + 512, 10}

type memoryPhase struct {
	ram, commit uint64
	polls       int
}

func unsafePressure(ram, commit uint64) bool { return ram < minRAM || commit < minCommit }

func (p memoryPhase) wait(ctx context.Context, sample func() (uint64, uint64), interval time.Duration) error {
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		ram, commit := sample()
		if ram >= p.ram && commit >= p.commit {
			return ctx.Err()
		}
		if unsafePressure(ram, commit) || i >= p.polls {
			return fmt.Errorf("%w (available/required: RAM %d/%d MiB, commit %d/%d MiB)", errPressure, ram, p.ram, commit, p.commit)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
