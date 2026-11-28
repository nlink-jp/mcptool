// Package workdir resolves a tool's work directory with nlink-jp/pathguard's
// judgement and the call's _meta, and returns its refusals as mcptool.Error
// (design §3; organization ADR-021 §2, §4, §9; ADR-022).
package workdir

import (
	"context"
	"errors"

	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/mcptool"
)

// MetaKey is the _meta key a runtime names the session work directory with.
const MetaKey = pgwd.MetaKey

// The refusal codes, as pathguard gives them.
const (
	CodeRequired    = pgwd.CodeRequired
	CodeInvalid     = pgwd.CodeInvalid
	CodeNotFound    = pgwd.CodeNotFound
	CodeNotWritable = pgwd.CodeNotWritable
	CodeDenied      = pgwd.CodeDenied
)

// Resolver is pathguard's Resolver with the call's _meta and mcptool errors.
type Resolver struct{ r pgwd.Resolver }

// New returns a Resolver with pathguard's options (the server's protected
// directories, its one-sentence hint).
func New(o pgwd.Options) Resolver { return Resolver{r: pgwd.NewResolver(o)} }

// Resolve returns the validated work directory for one call: the tool's
// work_dir argument, else the runtime's _meta hint.
func (r Resolver) Resolve(ctx context.Context, arg string) (string, error) {
	dir, err := r.r.Resolve(arg, mcptool.Meta(ctx))
	return dir, toolError(err)
}

// Validate applies pathguard's closed list of checks to dir.
func (r Resolver) Validate(dir string) (string, error) {
	resolved, err := r.r.Validate(dir)
	return resolved, toolError(err)
}

// CheckBeneath reports why dir, beneath a validated work directory, may not
// be used.
func (r Resolver) CheckBeneath(dir string) error { return toolError(r.r.CheckBeneath(dir)) }

// LocalPath reports why a file may not be read or written here, or two empty
// strings (pathguard's reason and explanation).
func (r Resolver) LocalPath(raw, resolved string) (reason, why string) {
	return r.r.LocalPath(raw, resolved)
}

// OutboundPath reports why a file may not be sent off the machine, or two
// empty strings.
func (r Resolver) OutboundPath(raw, resolved string) (reason, why string) {
	return r.r.OutboundPath(raw, resolved)
}

// toolError carries pathguard's refusal over as an mcptool.Error with the
// same code, message and details; any other error is returned as it is.
func toolError(err error) error {
	if err == nil {
		return nil
	}
	var e *pgwd.Error
	if !errors.As(err, &e) {
		return err
	}
	te := mcptool.NewError(e.Code, e.Message)
	if e.Details != nil {
		te = te.WithDetails(e.Details)
	}
	return te
}
