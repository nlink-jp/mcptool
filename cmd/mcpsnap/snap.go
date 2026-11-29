package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/nlink-jp/mcp/client"

	"github.com/nlink-jp/mcptool/internal/jsonw"
)

// Snapshot is what a server shows its clients (design §7).
type Snapshot struct {
	Instructions string     `json:"instructions"`
	Tools        []ToolSnap `json:"tools"`
	Calls        []CallSnap `json:"calls"`
}

// ToolSnap is one tool's definition as tools/list sent it, every JSON value
// with sorted keys.
type ToolSnap struct {
	Name         string          `json:"name"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	Annotations  json.RawMessage `json:"annotations,omitempty"`
}

// CallSnap is one call's answer: whether it was an error, and the error's
// code and details. Messages are left out: their wording changes.
type CallSnap struct {
	Tool     string          `json:"tool"`
	Call     string          `json:"call"`
	IsError  bool            `json:"isError"`
	Code     string          `json:"code,omitempty"`
	Details  json.RawMessage `json:"details,omitempty"`
	Answered string          `json:"answered,omitempty"` // "result" when the tool ran instead of refusing
}

// canonical re-encodes JSON with sorted keys on one line.
func canonical(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // large integers keep their digits
	var v any
	if dec.Decode(&v) != nil {
		return raw
	}
	if _, err := dec.Token(); err != io.EOF {
		return raw // more after the value: keep the bytes as they came
	}
	b, err := jsonw.Marshal(v)
	if err != nil {
		return raw
	}
	return b
}

type property struct{ types []string }

type inputSchema struct {
	props    map[string]property
	required map[string]bool
}

func readSchema(raw json.RawMessage) inputSchema {
	var s struct {
		Properties map[string]struct {
			Type json.RawMessage `json:"type"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	_ = json.Unmarshal(raw, &s)
	out := inputSchema{props: map[string]property{}, required: map[string]bool{}}
	for name, p := range s.Properties {
		var one string
		var many []string
		switch {
		case json.Unmarshal(p.Type, &one) == nil:
			out.props[name] = property{types: []string{one}}
		case json.Unmarshal(p.Type, &many) == nil:
			out.props[name] = property{types: many}
		default:
			out.props[name] = property{}
		}
	}
	for _, r := range s.Required {
		out.required[r] = true
	}
	return out
}

// firstType is the first type that is not null, or "".
func (p property) firstType() string {
	for _, t := range p.types {
		if t != "null" {
			return t
		}
	}
	return ""
}

// placeholder is a value of the right type, for the required arguments a
// wrong-type call fills in.
func placeholder(typ string) (any, bool) {
	switch typ {
	case "string":
		return "mcpsnap", true
	case "integer", "number":
		return 0, true
	case "boolean":
		return false, true
	case "array":
		return []any{}, true
	case "object":
		return map[string]any{}, true
	}
	return nil, false
}

// wrongValue is a value of none of the declared types, or false when every
// JSON type is declared: then no value can be wrong.
func wrongValue(types []string) (any, bool) {
	declared := map[string]bool{}
	for _, t := range types {
		declared[t] = true
	}
	if declared["number"] {
		declared["integer"] = true // 0 is a number too
	}
	candidates := []struct {
		typ string
		v   any
	}{{"integer", 0}, {"string", "mcpsnap"}, {"boolean", false}, {"array", []any{}}, {"object", map[string]any{}}}
	// null is never chosen: an optional argument's null reads as absent, so
	// the call would not be refused.
	for _, c := range candidates {
		if !declared[c.typ] {
			return c.v, true
		}
	}
	return nil, false
}

type probeCall struct {
	name string
	args map[string]any
}

// probeSet names the kinds of call to send (design §7): "unknown", "type",
// "empty".
type probeSet map[string]bool

var allProbes = probeSet{"unknown": true, "type": true, "empty": true}

// parseProbes reads -probes; empty means the default, an unknown name and a
// wrong type. A call without arguments is sent only when named: today's
// copies check required arguments inside handlers (migration policy §5).
func parseProbes(s string) (probeSet, error) {
	if strings.TrimSpace(s) == "" {
		return probeSet{"unknown": true, "type": true}, nil
	}
	out := probeSet{}
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if !allProbes[p] {
			return nil, fmt.Errorf("-probes: unknown probe %q (unknown, type, empty)", p)
		}
		out[p] = true
	}
	return out, nil
}

// probes are the calls a tool must refuse (design §7), of the kinds in sel.
func probes(s inputSchema, sel probeSet) []probeCall {
	var out []probeCall
	if sel["unknown"] {
		out = append(out, probeCall{name: "unknown argument", args: map[string]any{"mcpsnap_unknown": 0}})
	}
	names := make([]string, 0, len(s.props))
	for n := range s.props {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !sel["type"] {
			break
		}
		if s.props[n].firstType() == "" {
			continue // no type: any value may be valid
		}
		wrong, ok := wrongValue(s.props[n].types)
		if !ok {
			continue // every type is declared: no value is wrong
		}
		args := map[string]any{n: wrong}
		ok = true
		for r := range s.required {
			if r == n {
				continue
			}
			v, has := placeholder(s.props[r].firstType())
			if !has {
				ok = false
				break
			}
			args[r] = v
		}
		if ok {
			out = append(out, probeCall{name: "wrong type for " + n, args: args})
		}
	}
	if sel["empty"] && len(s.required) > 0 {
		out = append(out, probeCall{name: "no arguments", args: map[string]any{}})
	}
	return out
}

// record reads the server's tools and the answers of the named tools to
// calls they must refuse.
func record(ctx context.Context, c *client.Client, call []string, sel probeSet) (*Snapshot, error) {
	list, err := c.ListTools(ctx)
	if err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	snap := &Snapshot{Instructions: c.Instructions(), Tools: []ToolSnap{}, Calls: []CallSnap{}}
	schemas := map[string]json.RawMessage{}
	for _, t := range list.Tools {
		snap.Tools = append(snap.Tools, toolSnap(t))
		schemas[t.Name] = t.InputSchema
	}
	sort.Slice(snap.Tools, func(i, j int) bool { return snap.Tools[i].Name < snap.Tools[j].Name })
	for _, name := range call {
		raw, ok := schemas[name]
		if !ok {
			return nil, fmt.Errorf("-call %s: the server has no such tool", name)
		}
		for _, p := range probes(readSchema(raw), sel) {
			r, err := c.CallTool(ctx, name, p.args, nil)
			if err != nil {
				return nil, fmt.Errorf("call %s (%s): %w", name, p.name, err)
			}
			snap.Calls = append(snap.Calls, answer(name, p.name, r))
		}
	}
	return snap, nil
}

func answer(tool, call string, r *client.ToolResult) CallSnap {
	out := CallSnap{Tool: tool, Call: call, IsError: r.IsError}
	if !r.IsError {
		out.Answered = "result"
		return out
	}
	if len(r.Content) == 1 {
		var b struct{ Text string }
		_ = json.Unmarshal(r.Content[0], &b)
		var e struct {
			Code    string          `json:"code"`
			Details json.RawMessage `json:"details"`
		}
		if json.Unmarshal([]byte(b.Text), &e) == nil {
			out.Code, out.Details = e.Code, canonical(e.Details)
			return out
		}
	}
	out.Code = "(not structured)"
	return out
}

// diff lists the differences between two snapshots, one line each.
func diff(before, after *Snapshot) []string {
	var out []string
	if before.Instructions != after.Instructions {
		out = append(out, "instructions differ")
	}
	tb, ta := map[string]ToolSnap{}, map[string]ToolSnap{}
	for _, t := range before.Tools {
		tb[t.Name] = t
	}
	for _, t := range after.Tools {
		ta[t.Name] = t
	}
	for _, name := range union(keys(tb), keys(ta)) {
		b, inB := tb[name]
		a, inA := ta[name]
		switch {
		case !inA:
			out = append(out, "tool "+name+": removed")
		case !inB:
			out = append(out, "tool "+name+": added")
		default:
			if b.Description != a.Description {
				out = append(out, "tool "+name+": description differs")
			}
			if b.Title != a.Title {
				out = append(out, fmt.Sprintf("tool %s: title %q -> %q", name, b.Title, a.Title))
			}
			if string(b.InputSchema) != string(a.InputSchema) {
				out = append(out, fmt.Sprintf("tool %s: inputSchema %s -> %s", name, b.InputSchema, a.InputSchema))
			}
			if string(b.OutputSchema) != string(a.OutputSchema) {
				out = append(out, fmt.Sprintf("tool %s: outputSchema %s -> %s", name, orNone(b.OutputSchema), orNone(a.OutputSchema)))
			}
			if string(b.Annotations) != string(a.Annotations) {
				out = append(out, fmt.Sprintf("tool %s: annotations %s -> %s", name, orNone(b.Annotations), orNone(a.Annotations)))
			}
		}
	}
	cb, ca := map[string]CallSnap{}, map[string]CallSnap{}
	for _, c := range before.Calls {
		cb[c.Tool+" / "+c.Call] = c
	}
	for _, c := range after.Calls {
		ca[c.Tool+" / "+c.Call] = c
	}
	for _, k := range union(keys(cb), keys(ca)) {
		b, inB := cb[k]
		a, inA := ca[k]
		switch {
		case !inA:
			out = append(out, "call "+k+": not made after")
		case !inB:
			out = append(out, "call "+k+": not made before")
		case b.IsError != a.IsError || b.Code != a.Code || string(b.Details) != string(a.Details) || b.Answered != a.Answered:
			out = append(out, fmt.Sprintf("call %s: %s -> %s", k, describe(b), describe(a)))
		}
	}
	return out
}

func describe(c CallSnap) string {
	if !c.IsError {
		return "answered with a result"
	}
	s := c.Code
	if len(c.Details) > 0 {
		s += " " + string(c.Details)
	}
	return s
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(a, b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func splitCalls(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// orNone writes an absent JSON value as "(none)" in a difference.
func orNone(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "(none)"
	}
	return string(raw)
}

// toolSnap is one tools/list entry as recorded: every field the entry has,
// each JSON value with sorted keys, absent ones left out.
func toolSnap(t client.Tool) ToolSnap {
	var rest struct {
		OutputSchema json.RawMessage `json:"outputSchema"`
		Annotations  json.RawMessage `json:"annotations"`
	}
	_ = json.Unmarshal(t.Raw, &rest) // the client has read t.Raw as an object already
	return ToolSnap{Name: t.Name, Title: t.Title, Description: t.Description,
		InputSchema: canonical(t.InputSchema), OutputSchema: canonical(rest.OutputSchema), Annotations: canonical(rest.Annotations)}
}
