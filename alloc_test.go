package mcptool

import (
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

type allocNode struct {
	Name     string      `json:"name"`
	Children []allocNode `json:"children,omitempty"`
}

// Pre-release pass: the nested-name walk built a path string at every node,
// so a 4,000-level value allocated about 277 MB. Paths are now built only on
// the way back from a mismatch.
func TestTheWalkAllocatesLinearly(t *testing.T) {
	type args struct {
		Root allocNode `json:"root"`
	}
	sch, err := parseSchema(json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"root":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	d, err := newDecoder(sch, reflect.TypeOf(args{}))
	if err != nil {
		t.Fatal(err)
	}
	const depth = 4000
	var b strings.Builder
	for i := 0; i < depth; i++ {
		b.WriteString(`{"name":"n","children":[`)
	}
	b.WriteString(`{"name":"leaf"}`)
	for i := 0; i < depth; i++ {
		b.WriteString(`]}`)
	}
	raw := json.RawMessage(b.String())
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if p, bad := d.unknownIn(raw, d.fields["root"].typ); bad {
		t.Fatalf("unknown %q", p)
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 40<<20 {
		t.Errorf("a %d-byte, %d-level value allocated %d MB", len(raw), depth, n>>20)
	}
}
