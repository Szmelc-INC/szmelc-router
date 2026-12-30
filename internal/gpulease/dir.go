package gpulease

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Szmelc-INC/szmelc-router/internal/flock"
	"github.com/Szmelc-INC/szmelc-router/internal/gpugate"
)

// Env names the lease a command started by `agentic gpu-gate run` works under.
const Env = "GPU_LEASE"

// Dir is where the leases live, next to the gate file ("": no runtime dir,
// nobody to share with).
func Dir() string {
	gate := gpugate.Path()
	if gate == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(gate), "gpu-lease")
}

// Outer returns the held lease this process works under (Env), if any.
func Outer(dir string) (Entry, bool) {
	id := os.Getenv(Env)
	if id == "" {
		return Entry{}, false
	}
	for _, l := range List(dir) {
		if l.ID == id && l.Holding {
			return l, true
		}
	}
	return Entry{}, false
}

func lock(f *os.File) error { return flock.Exclusive(f) }

func tryLock(f *os.File) (bool, error) {
	err := flock.TryExclusive(f)
	if errors.Is(err, flock.ErrLocked) {
		return false, nil
	}
	return err == nil, err
}
