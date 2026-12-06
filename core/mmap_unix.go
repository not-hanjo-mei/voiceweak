//go:build unix

package syllafmt

import (
	"os"
	"runtime"
	"syscall"
)

// readFileReadOnly maps path read-only via mmap on Unix/Linux/Android so large
// immutable dictionary tables (sys.dic ~84 MB, SVDS matrix ~25 MB) live off the
// Go heap and are demand-paged by the OS kernel. The mapping is unmapped via
// runtime.AddCleanup once holder is garbage-collected.
func readFileReadOnly[T any](path string, holder *T) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	sz := fi.Size()
	if sz == 0 {
		return nil, nil
	}
	if sz > int64(int(^uint(0)>>1)) {
		return os.ReadFile(path)
	}
	b, err := syscall.Mmap(int(f.Fd()), 0, int(sz), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return os.ReadFile(path)
	}
	runtime.AddCleanup(holder, func(mapped []byte) {
		_ = syscall.Munmap(mapped)
	}, b)
	return b, nil
}
