package mcptool

import (
	"os"
	"strings"
	"testing"
)

// ADR-031 §1: the conventions module depends on the standard library,
// nlink-jp/mcp and nlink-jp/pathguard only.
func TestTheModuleRequiresOnlyMCPAndPathguard(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"github.com/nlink-jp/mcp": true, "github.com/nlink-jp/pathguard": true}
	inBlock := false
	for _, line := range strings.Split(string(b), "\n") {
		l := strings.TrimSpace(line)
		switch {
		case l == "require (":
			inBlock = true
			continue
		case inBlock && l == ")":
			inBlock = false
			continue
		case strings.HasPrefix(l, "require "):
			l = strings.TrimSpace(strings.TrimPrefix(l, "require "))
		case !inBlock:
			continue
		}
		if l == "" || strings.HasPrefix(l, "//") {
			continue
		}
		if mod := strings.Fields(l)[0]; !allowed[mod] {
			t.Errorf("go.mod requires %s", mod)
		}
	}
}
