//go:build !unix

package serve

import "os"

// GuardStdout does nothing outside unix and returns os.Stdout (design §4;
// gem-scribe's windows build did the same).
func GuardStdout() (*os.File, error) { return os.Stdout, nil }
