# mcptool Reference Manual

> Version: 0.1.0

The Japanese version (`docs/ja/reference.ja.md`) mirrors this one; the
[detailed design](design.md) holds the rules behind every name.

## Overview

`github.com/nlink-jp/mcptool` is the nlink-jp MCP servers' tool conventions
(organization ADR-031) on top of `github.com/nlink-jp/mcp`'s
`server.ToolServer`, with `github.com/nlink-jp/pathguard` for the work
directory. `go 1.23`; the standard library and those two only.

```
go get github.com/nlink-jp/mcptool
```

## Package `github.com/nlink-jp/mcptool`

### `type Info`

`Name`, `Version` and `Instructions` (omitted when empty).

### `type Options`

`Workers` (1), `QueueDepth` (256), `ShutdownGrace` (5s; at least a cleanup's
own bound where it has one), `Logger` (nil: Warn and above to stderr),
`LogCalls` (per call, Debug with the tool's name, the time and the result's
size — never content).

### `type Server`

An MCP tool server: nlink-jp/mcp's `ToolServer` with the conventions on top.

### `New(info Info, opts Options) (*Server, error)`

Builds the server.

### `(*Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error`

Answers until `in` ends, `ctx` is cancelled or a write fails. A server is
served once. A program usually calls `serve.Run` instead.

### `(*Server) Tools() []Tool`

The registered tools, in registration order.

### `type Tool`

`Name`, `Description` and `InputSchema`, written by hand, and an optional
`Annotations` (from v0.1.6): a JSON object that becomes `tools/list`'s
`annotations` as it is (`readOnlyHint` and the rest; its content is not
checked).

### `Add[A any](s *Server, t Tool, h func(ctx context.Context, args A) (any, error)) error`

Registers a tool whose arguments are decoded into the struct `A` before `h`
runs. Registration refuses a schema that is not an object with
`type: "object"` and `additionalProperties: false`, a `required` name that is
not a property, a property without a field, a field without a property, a
field without a json name, two fields with one name — in `A` and in every
struct type its arguments can hold. Untagged embedded structs are promoted.

At a call, in this order, the first problem is the answer:

1. an unknown name (byte for byte) — `invalid_arguments`;
2. a required argument absent or `null` — `missing_argument`;
3. then, argument by argument in lexical order: a nested unknown name
   (structs inside arrays, slices, map values and pointers, not inside
   `json.RawMessage`, `any` or a type that decodes itself; a map key is
   written `*`), then a wrong type — both `invalid_arguments`, the type
   worded with the argument's schema `type` (`argument "n" must be a
   number`).

`details.argument` names the argument (at most 64 bytes, control characters
replaced). Names are visited in lexical order. Empty strings, ranges and
formats remain the handler's to check.

### `AddNoArgs(s *Server, t Tool, h func(ctx context.Context) (any, error)) error`

Registers a tool without arguments; its schema declares no properties, and
any argument name is refused.

### `AddRaw(s *Server, t Tool, h func(ctx context.Context, args json.RawMessage) (any, error)) error`

Registers a tool that takes its arguments undecoded; the schema is checked as
for `Add`.

### `type Error`

The structured tool error, answered as an `isError` result whose one text
block is its JSON: `code`, `message`, `details` (omitted when empty),
`retryable` (written only when true).

### `NewError(code, message string) *Error`, `Errorf(code, format string, args ...any) *Error`

Build one.

### `(*Error) Error() string`

`code: message`, or the code alone.

### `(*Error) Is(target error) bool`

True for an `*Error` with the same code.

### `(*Error) With(key string, value any) *Error`, `(*Error) WithDetails(d map[string]any) *Error`, `(*Error) AsRetryable() *Error`

Copies with a detail added, the details replaced, or marked retryable.

### `CodeInvalidArguments`, `CodeMissingArgument`, `CodeInternal`

`invalid_arguments` (an unknown name, a wrong type, or a handler's own check of
an argument), `missing_argument` (a required argument; with `details.one_of`
for a missing one-of argument), `internal_error`. A plain Go error
from a handler, or a result that cannot be encoded, is `internal_error`.

### `type Content`

What `Text`, `Blocks` and `Image` return: blocks answered as given.

### `type Block`

`Type`, `Text`, `Data`, `MimeType`.

### `Text(s string) Content`, `Blocks(b ...Block) Content`, `Image(data []byte, mime string) Content`

One text block (a `get_usage` manual), the blocks in order, one image block
(base64). Any other value a handler returns is one JSON text block on one
line, HTML characters kept.

### `Meta(ctx context.Context) map[string]json.RawMessage`

The call's `_meta`, or nil outside a call.

## Package `github.com/nlink-jp/mcptool/workdir`

### `type Resolver`

pathguard's `workdir.Resolver` with the call's `_meta` and `mcptool.Error`
refusals (same code, message and details).

### `New(o pgwd.Options) Resolver`

`pgwd` is `github.com/nlink-jp/pathguard/workdir`: the server's protected
directories, its one-sentence hint.

### `(Resolver) Resolve(ctx context.Context, arg string) (string, error)`

The validated work directory: the `work_dir` argument, else the runtime's
`_meta` hint.

### `(Resolver) Validate(dir string) (string, error)`, `(Resolver) CheckBeneath(dir string) error`

pathguard's checks, refusals as `mcptool.Error`.

### `(Resolver) LocalPath(raw, resolved string) (reason, why string)`, `(Resolver) OutboundPath(raw, resolved string) (reason, why string)`

pathguard's answers unchanged; two empty strings mean allowed.

### `Where(p string) string`

Where `p` is, or would be: every link on it followed, a dangling one by its
target, the rest appended (the end of pathguard's walk); `p` when pathguard
cannot place it.

### `Sensitive(paths ...string) string`

pathguard's judgement of whether a path may be read or written here: the
reason, or `""`. Pass every spelling (as given, and
resolved).

### `MetaKey`, `CodeRequired`, `CodeInvalid`, `CodeNotFound`, `CodeNotWritable`, `CodeDenied`

`jp.nlink/work_dir` and the `work_dir_*` codes, as pathguard spells them.

## Package `github.com/nlink-jp/mcptool/serve`

### `Run(ctx context.Context, s *mcptool.Server, o Options) error`

Serves until stdin ends, SIGINT or SIGTERM arrives, or a write fails; then
stops every `Background` in order, waits for them within `DrainTimeout`, and
calls `AfterDrain` with whether they all stopped. The signals are released
when `Serve` returns, so a second Ctrl+C during the drain ends the process.
Returns `Serve`'s result.

### `type Options`

`Stdin` (nil: os.Stdin), `Stdout` (nil: os.Stdout; pass `GuardStdout`'s file),
`Background`, `DrainTimeout` (30s, for all together), `AfterDrain`, `Logger`.

### `type Background`

`Stop()` (cancel; more than once is fine) and `Wait(timeout) bool`. A
`job.Manager` is one.

### `GuardStdout() (*os.File, error)`

On unix: duplicates fd 1 (close-on-exec), returns the duplicate for the MCP
stream, and points fd 1 at stderr, so a linked C library's writes go to
stderr. Call it once, before the library first writes. Elsewhere it
returns `os.Stdout`.

### `NotifyContext`

`signal.NotifyContext`, a variable so tests can see the signals `Run` asks
for.

## Package `github.com/nlink-jp/mcptool/job`

### `type Manager`

Runs and remembers `check_job` jobs, its progress type `P` chosen per server.

### `New[P any](o Options) *Manager[P]`

Starts the runners.

### `type Options`

`Runners` (1), `Unbounded` (no queue: run at once), `MaxLive` (128, queued
plus running), `KeepFinished` (32), `Logger` (where a panic's stack goes).

### `type Work`

`func(ctx, report func(P)) (any, error)`. A work that sees its context
cancelled returns an error; `report` may be called concurrently, and a `P`
passed to it is not changed afterwards.

### `(*Manager[P]) Submit(label string, initial P, w Work[P]) (string, error)`

Queues the job (or starts it, `Unbounded`) and returns its id (`job_` and 16
hex digits). Never waits: `ErrTooMany` beyond `MaxLive`, `ErrStopped` after
`Stop`.

### `(*Manager[P]) Get(id string) (Snapshot[P], bool)`

A copy of the record, with the last progress reported.

### `(*Manager[P]) Stop()`

Cancels the running jobs, settles every queued one as cancelled before it
started, refuses later submits.

### `(*Manager[P]) Wait(timeout time.Duration) bool`

Waits until no job is queued or running.

### `type Snapshot`

`ID`, `Label`, `State`, `Progress`, `Result`, `Err`, `CancelledBeforeStart`,
`QueuedAt`, `StartedAt`, `FinishedAt`. Each server builds its `check_job`
answer from it.

### `type State`

`Queued`, `Running`, `Done`, `Failed`, `Cancelled` — `queued`, `running`,
`done`, `failed`, `cancelled`. An error returned after the context was
cancelled is `Cancelled`; nil is `Done` even then; a panic is `Failed`.

### `ErrTooMany`, `ErrStopped`

What `Submit` returns at the bound and after `Stop`.

## Package `github.com/nlink-jp/mcptool/tooltest`

### `type NewServer`

`func(t testing.TB) *mcptool.Server`, building a fresh server each call.

### `Open(t testing.TB, newServer NewServer) *client.Client`

Serves a new server over io.Pipe and opens nlink-jp/mcp's dual-era client on
it; cleanup ends the input and waits for the server.

### `OpenWith(t testing.TB, newServer NewServer, opts client.Options) *client.Client`

`Open` with the client's options: `CancelNotice`, for a test of
cancellation, makes a call whose ctx ends send `notifications/cancelled`.

### `Call(t testing.TB, c *client.Client, name, args string) *client.ToolResult`

Calls a tool with raw JSON arguments.

### `ToolError(r *client.ToolResult) (*mcptool.Error, bool)`

Reads an `isError` result's structured error.

### `ProbeMatrix(t *testing.T, newServer NewServer)`

The three probe clients (legacy only, dual, modern only), each against a new
server: the expected era, no violation, no warning.

### `type Contract`

`PathTools` (tools that must require `work_dir`) and `Retired` (spellings no
schema or description may hold; nil: `workspace_root`, `workspaceRoot`,
`workspace_dir`).

### `SchemaContract(t testing.TB, s *mcptool.Server, c Contract)`

Checks the contract; closed schemas are checked at registration already.
