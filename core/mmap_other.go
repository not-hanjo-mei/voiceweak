//go:build !unix

package syllafmt

import "os"

func readFileReadOnly[T any](path string, _ *T) ([]byte, error) {
	return os.ReadFile(path)
}
