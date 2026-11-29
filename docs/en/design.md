# Detailed design: mcptool

> Date: 2026-11-28
> Status: Approved (2026-11-28)
> Parent documents: [architecture.md](architecture.md), [mcptool-rfp.md](mcptool-rfp.md), organization ADR-031
> Depends on: nlink-jp/mcp v0.4.0 or later (`server`, `client`, `probe`), nlink-jp/pathguard v0.3.1 or later (`workdir`)

The Japanese version (`docs/ja/design.ja.md`) is the source; this is its translation. Names are design names: a change in the implementation changes this document first (ADR-029 §3). `go 1.23`; the standard library and the two modules above only.

## 1. Common rules

- **Output**: JSON is written on one line without escaping HTML characters (`<`, `>`, `&`), as in nlink-jp/mcp's design §1, through one internal encoder, `internal/jsonw`. An architecture test refuses any other way of writing it, from the syntax tree.
- **Peer values in messages**: only argument names (nested field names included) go into a message — at most 64 bytes, never cut inside a character, control characters replaced by `?` — and into `details.argument` and `details.one_of`'s names in the same form. Argument values never do.
- **Logs**: never the content of arguments or results; only the tool's name, the time taken, sizes and error codes.
- **Panics**: no input makes the module panic. A handler's panic is answered -32603 by nlink-jp/mcp; a job's panic is caught in §5.

## 2. The root package `mcptool`

### 2.1 The server

```go
type Info struct {
    Name, Version string
    Instructions  string // omitted when empty
}
type Options struct {
    Workers       int           // default 1 (as in nlink-jp/mcp)
    QueueDepth    int           // default 256
    ShutdownGrace time.Duration // default 5s; a server whose cleanup has a bound sets at least that
    Logger        *slog.Logger  // nil: Warn and above to stderr
    LogCalls      bool          // per call, Debug with the name, time and size (the ask-* servers)
}
func New(info Info, opts Options) (*Server, error)
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error // nlink-jp/mcp's ToolServer.Serve
func (s *Server) Tools() []Tool                                                  // a copy, in registration order
```

`New` builds and holds `server.New(server.Info{…}, server.Options{…})`; `Serve` passes through to it.

### 2.2 Registering tools

```go
type Tool struct {
    Name, Description string
    InputSchema       json.RawMessage // hand-written by each repository
    Annotations       json.RawMessage // optional; handed to nlink-jp/mcp as is (v0.1.6)
}
func Add[A any](s *Server, t Tool, h func(ctx context.Context, args A) (any, error)) error
func AddNoArgs(s *Server, t Tool, h func(ctx context.Context) (any, error)) error
func AddRaw(s *Server, t Tool, h func(ctx context.Context, args json.RawMessage) (any, error)) error
```

**Registration checks.** Any of these returns an error and registers nothing; so does a call after `Serve`.

1. `InputSchema` is a JSON object with `type` `"object"` and `additionalProperties` `false`.
2. `required`, when present, is an array of strings, each in `properties`.
3. `Add`'s `A` is a struct type whose set of json field names equals the set of `properties`.
   - RFP (a) asks to refuse "a name in the Go type that the schema does not declare". This refuses the converse too: a name the schema declares and the Go type lacks is an argument accepted and silently dropped (knowledge: "do not declare an argument that is ignored").
   - Field rules:
     - an exported field states its json name (`json:"name"` or `json:"name,omitempty"`); a field without one is an error;
     - a `json:"-"` field is not counted;
     - an untagged embedded struct has its fields promoted (the asn, cert and vpn copies dropped them); an embedded pointer to an unexported struct cannot be set (encoding/json refuses it too) and is an error.
   - Two fields with the same name are an error.
   - These field rules also apply, at registration, to every nested struct type the arguments can hold (elements of arrays and slices, map values, pointer targets). A type that contains itself (`[]Node`) is remembered once seen, so the walk ends; one that points to itself through pointers only (`type P *P`) is an error, while one that recurs through a slice, an array or a map (`type S []S`) is accepted — the data ends it. A type that decodes itself (other than `json.RawMessage` and `any`) counts as possibly holding a map.
4. `AddNoArgs`'s schema has no `properties`, or empty ones.
5. Tool names (characters, length, duplicates) are checked by nlink-jp/mcp's `AddTool`.
6. *(Added 2026-11-29: a wrong premise in the RFP, found migrating web-fetch. v0.1.6)* `Annotations`, when present, is handed to nlink-jp/mcp's `AddTool` as is and becomes `tools/list`'s `annotations` (content and key order as registered; whitespace is compacted, as for `InputSchema`). `AddTool` checks that it is a JSON object (otherwise registration fails). Neither this module nor nlink-jp/mcp checks its content (the names and values such as `readOnlyHint`): the specification makes them optional hints, and each repository pins their correctness in its tests. `Tools()` returns `Annotations` as registered.

### 2.3 Decoding the arguments (`Add`)

The `req.Arguments` nlink-jp/mcp delivers is always a JSON object (`{}` when there were none). It is read in this order; the first problem found is the refusal, and names are visited in lexical order.

1. The object is read into `map[string]json.RawMessage`. With duplicate keys the last one stays (an accepted residual, as in nlink-jp/mcp's design §5.5).
2. **Unknown names**: a name not in `properties` is refused; however many there are, only the first (lexically) is named.
   - `invalid_arguments`, message `unknown argument "<name>"`, `details.argument` the name.
   - A name in another case is unknown: names match byte for byte.
3. **Missing required**: a `required` name that is absent is refused, and so is one whose value is `null`.
   - `missing_argument`, message `missing required argument "<name>"`, `details.argument` the name.
   - *(added 2026-11-28; a hole found by data-toolbox's migration; revised in v0.1.5)* **`work_dir` is the one exception: a call without it (or with it `null`) is not refused here.** This keeps organization ADR-021's contract: §2's order is the argument, then `_meta`, and with neither §4's `work_dir_required` (with the server's sentence). `work_dir` stays required in the schema (§3, for clients that check schemas). The field is passed as its zero value; `workdir.Resolve` reads `_meta`, and without it returns `work_dir_required`.
     - v0.1.4 made the exception only when `_meta` carried the key, and refused a call with neither as `missing_argument` instead of `work_dir_required` (found by data-toolbox's e2e).
4. **Types**: each name is decoded into its field with a `json.Decoder` (`DisallowUnknownFields`).
   - The type is checked by the Go type. Values are not checked against the schema (a JSON Schema validator): that is new to the copies.
   - **Nested names match byte for byte too.** encoding/json matches nested struct fields case-insensitively, so before decoding the value is walked as a JSON tree and the keys of each object that lands on a struct are matched against that type's json names.
     - Elements of arrays and slices and the values of maps are followed; pointers are dereferenced, however many levels.
     - Map keys are free names and are not matched; nor do they go into a message's path, where they are written `*` (§1; fixed by the 2026-11-28 pre-release pass).
     - The walk stops, leaving what lies below to the type, at: a type implementing `json.Unmarshaler` or `encoding.TextUnmarshaler` (or whose pointer does; `json.RawMessage` is one), and an `interface{}` (`any`) field.
     - A mismatch is `invalid_arguments`, message `argument "<name>": unknown field "<path>"`.
   - A path joins the names and array indices inside the argument with `.` (`1.label` inside the argument `items`); a map key is `*`. A type error's path is the one encoding/json gives, so depending on the toolchain it may lack indices (Go 1.27's default, built on jsonv2, includes them) — except for an argument that can hold a map, where that path could carry keys: it is left out, and the message is `argument "<name>": a nested value must be <type>`.
   - Depth is left to encoding/json's limit (10000); a line is bounded by nlink-jp/mcp's 16 MiB.
   - An optional argument whose value is `null` is not decoded; its field stays zero.
   - Errors are `invalid_arguments` with the name in `details.argument`, worded:

| encoding/json error | Message |
|---|---|
| `*json.UnmarshalTypeError` | `argument "<name>" must be <type>`; nested, `argument "<name>": <path>.<field> must be <type>` |
| unknown field (nested struct) | `argument "<name>": unknown field "<path>"` |
| anything else | `argument "<name>" is not valid JSON for its type` |

`<type>` comes from the argument's schema `type`:
- `string` → `a string`, `integer` → `an integer`, `number` → `a number`, `boolean` → `a boolean`, `array` → `an array`, `object` → `an object`;
- an array of types: `one of …`;
- no `type`: `a valid value`;
- at the end of a nested path, the target's Go kind in the same words.

No Go type names appear.

**What stays in the handlers**: "required" means absent or null only. Empty strings, ranges and formats (splunk's empty `spl`, whois's empty `query`, for instance) stay checked by each repository's handler; a migration does not remove them.

`AddNoArgs` refuses any argument name by rule 2. `AddRaw` passes the arguments undecoded but is registered under the same checks (§2.2, 1 and 2).

### 2.4 Errors

```go
type Error struct {
    Code      string         `json:"code"`
    Message   string         `json:"message"`
    Details   map[string]any `json:"details,omitempty"`
    Retryable bool           `json:"retryable,omitempty"`
}
const (
    CodeInvalidArguments = "invalid_arguments"
    CodeMissingArgument  = "missing_argument"
    CodeInternal         = "internal_error"
)
func NewError(code, message string) *Error
func Errorf(code, format string, args ...any) *Error
func (e *Error) Error() string                     // "code: message"
func (e *Error) Is(target error) bool              // true for an *Error with the same Code
func (e *Error) With(key string, value any) *Error // a copy with the detail added
func (e *Error) WithDetails(d map[string]any) *Error
func (e *Error) AsRetryable() *Error
```

When a handler returns an error:
- if the chain holds an `*Error` (`errors.As`), its JSON is one text block with `isError: true`;
- any other error becomes `{"code":"internal_error","message":<err.Error()>}`.

### 2.5 Results

`Text`, `Blocks` and `Image` return `Content`, a type holding the blocks.

| The handler returns | Result |
|---|---|
| `Text(s)` | one text block (`get_usage`'s manual comes back this way) |
| `Blocks(b ...Block)` | as given; `Block{Type, Text, Data, MimeType}` |
| `Image(data []byte, mime string)` | one image block (base64) |
| anything else (nil included) | the value as JSON in one text block, on one line, not indented |

- A failure to encode is an `isError` result with `internal_error` (message `the result could not be encoded`).
- **A visible change**: the 17 servers of families A/B indent values today (`MarshalIndent`); they become one line. The value is the same; each repository's migration ADR records it.

### 2.6 The call's context

```go
func Meta(ctx context.Context) map[string]json.RawMessage // the call's _meta; nil when none
```

It rides on the handler's ctx. With `LogCalls`, the name, the time and the result's size are logged at Debug when the handler returns (the behaviour of the two ask-* copies). There is no API for the call's era: no server uses one.

## 3. `mcptool/workdir`

```go
const MetaKey = pgwd.MetaKey // "jp.nlink/work_dir"
type Resolver struct{ /* pgwd.Resolver */ }
func New(o pgwd.Options) Resolver
func (r Resolver) Resolve(ctx context.Context, arg string) (string, error) // uses mcptool.Meta(ctx)
func (r Resolver) Validate(dir string) (string, error)
func (r Resolver) CheckBeneath(dir string) error
func (r Resolver) LocalPath(raw, resolved string) (reason, why string)    // as pathguard; empty means allowed
func (r Resolver) OutboundPath(raw, resolved string) (reason, why string)
func Where(p string) string                        // the end of pathguard.Where: where p is, links followed; p when unknown
func Sensitive(paths ...string) string              // pgwd.Sensitive: why it may not be read or written, or ""
```

*(Added 2026-11-28, migration policy §8.)* `Where` and `Sensitive` are the pass-throughs data-toolbox, pcap, gem-scribe and voice-scribe copied (`SensitiveOutbound`, which no copy has, is not held); the judgement itself stays pathguard's.

- pathguard's `*workdir.Error` becomes an `*mcptool.Error` with the same `Code`, `Message` and `Details`.
- Any other error is returned as it is.
- The nine copies' `toolErr` and `NewResolver(serverDirs…)` give way to passing `pgwd.Options`.
- *(added 2026-11-28; v0.1.5)* In a tool that requires `work_dir`, a `work_dir` left out reaches `Resolve` as an empty argument (§2.3 rule 3's exception): `Resolve` reads the `_meta` value, and without one returns `work_dir_required`.
  - **So a handler taking `work_dir` always gets the work directory from `Resolve(ctx, a.WorkDir)`.** Used directly, the field may be empty and the tool run from the server's current directory. mcptool cannot watch for this (it would have to call the tool, and a generic test calling tools could start their work); each server tests, tool by tool, that a call with neither `work_dir` nor `_meta` is `work_dir_required` (migration policy §2.4).

## 4. `mcptool/serve`

```go
type Background interface {
    Stop()                           // cancel; may be called more than once
    Wait(timeout time.Duration) bool // wait until stopped; true if in time
}
type Options struct {
    Stdin        io.Reader // nil: os.Stdin
    Stdout       io.Writer // nil: os.Stdout; pass what GuardStdout returned
    Background   []Background
    DrainTimeout time.Duration      // default 30s, for all of them together
    AfterDrain   func(drained bool) // called once after the wait (close an engine, say)
    Logger       *slog.Logger
}
func Run(ctx context.Context, s *mcptool.Server, o Options) error
func GuardStdout() (*os.File, error)
var NotifyContext = signal.NotifyContext // the seam for tests
```

**`Run`**:
1. Makes the server's ctx with `NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`.
2. Calls `s.Serve(ctx, Stdin, Stdout)`, which returns on EOF, a signal or a failed write, and releases the signals at once: a second Ctrl+C during the drain ends the process as it normally would.
3. `Stop`s every `Background`, in order.
4. `Wait`s for them in order, all within `DrainTimeout`.
5. Calls `AfterDrain(whether all stopped)`, logging at Warn the index of any that did not.
6. Returns step 2's result.

**`GuardStdout`** (unix):
- Duplicates fd 1 and returns it as an `*os.File`, then points fd 1 at fd 2: from then on, whatever a linked C library writes to stdout goes to stderr.
- The duplicate is close-on-exec, so no child inherits the MCP stream (as report-studio's copy does); `syscall.ForkLock` is held between the duplicate and close-on-exec, so a concurrent exec cannot take it.
- It is called once: a second call would duplicate stderr.
- `Dup3` on linux, `Dup2` on the other unixes (linux/arm64 has no `Dup2`).
- Outside unix (windows) it does nothing and returns `os.Stdout` (as gem-scribe's copy does).
- Four servers use it (report-studio, gem-scribe, voice-scribe, image-forge); the RFP §1 table's "three" missed report-studio.
- It is called before the linked library first writes.

## 5. `mcptool/job`

```go
type State string // "queued" "running" "done" "failed" "cancelled"
type Options struct {
    Runners      int  // how many run at once; default 1
    Unbounded    bool // no queue: a submitted job runs at once
    MaxLive      int  // queued plus running; default 128; beyond it ErrTooMany
    KeepFinished int  // finished jobs kept; default 32; the oldest go first
    Logger       *slog.Logger // where a panic's stack goes; nil: Warn and above to stderr
}
type Work[P any] func(ctx context.Context, report func(P)) (any, error)
type Snapshot[P any] struct {
    ID, Label            string
    State                State
    Progress             P
    Result               any
    Err                  error // when failed; the reason when cancelled
    CancelledBeforeStart bool
    QueuedAt, StartedAt, FinishedAt time.Time
}
var ErrTooMany, ErrStopped error
func New[P any](o Options) *Manager[P]
func (m *Manager[P]) Submit(label string, initial P, w Work[P]) (string, error)
func (m *Manager[P]) Get(id string) (Snapshot[P], bool)
func (m *Manager[P]) Stop()
func (m *Manager[P]) Wait(timeout time.Duration) bool // satisfies serve.Background
```

**Behaviour**:
- **Ids**: `job_` followed by 16 hex digits from `crypto/rand`.
- **Order**: the queue is first in, first out, taken in turn by `Runners` runners. `Unbounded` uses no runners and ignores `Runners`; `MaxLive` still applies.
- **Right after taking a job**, the context is checked; if cancelled, the job does not run and is `cancelled` with `CancelledBeforeStart: true`. An unexported test seam between taking and checking makes a cancellation there reproducible.
- **How a job ends**:
  - `Work` returns an error and the context was cancelled: `cancelled`, reason "the server shut down while it ran";
  - any other error: `failed`;
  - nil: `done` — even after a cancellation, nil means the work finished.
  - **A `Work` that saw the cancellation returns an error** (`ctx.Err()` or one wrapping it). voice-studio today returns nil after a cancellation and marks the failure itself; its migration changes that to returning the error.
- **`report`** may be called concurrently (it locks inside). A `P` passed to it is not changed afterwards. `Get` returns the last one passed.
- **`KeepFinished`**: each time a job ends, if more finished jobs are kept than the bound, the earliest finished go first. Queued and running jobs are never dropped.
- **`Err`**: a panic gives an error worded `panic: <value>`, a cancellation an error wrapping `context.Canceled`; neither is an `*mcptool.Error`. Each repository builds its `check_job` form.
- **Panics**: a panic in `Work` is caught and the job is `failed`. The value is at most 128 bytes, never cut inside a character, control characters replaced by `?`; the stack goes to the log at Warn.
- **`Stop`**:
  - cancels the manager's context;
  - settles every queued job as `cancelled` with `CancelledBeforeStart: true`;
  - makes every later `Submit` return `ErrStopped` — no caller is left waiting.
- **`MaxLive`**: when queued plus running reach the bound, `Submit` returns `ErrTooMany`, never making the caller wait.
- **`Get`** returns a copy, with the last progress reported.

**Fitted against the six real managers**:

| Repository | Options | What stays outside |
|---|---|---|
| gem-scribe, voice-scribe, image-forge | `Runners 1` | nothing; each builds its `check_job` form |
| pcap-analyzer-mcp | `Runners <config>`, `MaxLive 64` | moving the returned row count into the progress is a `report` at the end of `Work` |
| video-studio-mcp | `Unbounded`, the default bound of 128 (it has none today; this fixes it) | nothing |
| voice-studio-mcp | `Unbounded`; the parallelism of lines is the repository's semaphore inside `Work` | per-line failures accumulate through `report`; the flat response is the repository's |

### 5.1 Changes clients will see after the migration (each recorded in the repository's migration ADR)

| Change | Repositories |
|---|---|
| A value's JSON is one line (no indentation) | the 17 of families A/B |
| `<`, `>` and `&` arrive unescaped | every one that wrote with `json.Marshal` |
| Unknown name, wrong type and a handler's own argument checks become `invalid_arguments` | the 18 with another code or none (`invalid_input` 7, `invalid_argument` 6, no code 5) |
| A missing required argument becomes `missing_argument` | those 18, and the 4 that answered it `invalid_arguments` (bigquery, ask-gemini, ask-llm, brave-search) |
| A missing "one of" argument becomes `missing_argument` with `details.one_of` (an array of names) | those with such arguments (asn's `ip`/`ips`, say) |
| Refusals are worded `unknown argument "<name>"` and the like | all; splunk's `get_usage` quotes today's wording as an example and is corrected |
| A name in another case is refused | the 8 of family C (report-studio, chrome-pilot, video-studio, voice-studio, gem-scribe, voice-scribe, image-forge, pcap) |
| A handler that reads no arguments refuses unknown names | report-studio (`get_usage`), chrome-pilot (`list_pages`), pcap (`get_usage`, `describe_runtime`) |
| A failure to encode the result becomes `internal_error` | the 5 that said `network_error` (doh, malware, rdns, urlscan, whois) and the 2 that said `invalid_argument` (gti, otx) |
| With several problems in one call, the first one reported may change (unknown → missing → type) | all |
| A plain-text error without a code becomes `internal_error` JSON | 5 |
| A retired work-directory spelling becomes `invalid_arguments` | 4 |
| `get_usage` is plain text | report-studio, pcap |
| Schemas are closed and unknown names refused | chrome-pilot |
| A job's failure state is `failed` | gem-scribe, voice-scribe, image-forge |
| A cancellation is `cancelled`, not `failed` | pcap, voice-studio, video-studio |
| More than 128 live jobs are refused (today they wait, or have no bound) | the trio (the 129th waited), video-studio and voice-studio (no bound) |
| bigquery's `retryable` `false` is no longer written | bigquery |

## 6. `mcptool/tooltest`

```go
type NewServer func(t testing.TB) *mcptool.Server // builds a fresh one each call (a server is served once)
func Open(t testing.TB, newServer NewServer) *client.Client // over io.Pipe; closed by Cleanup
func OpenWith(t testing.TB, newServer NewServer, opts client.Options) *client.Client // with the client's options (CancelNotice for a cancellation test, say)
func Call(t testing.TB, c *client.Client, name, args string) *client.ToolResult
func ToolError(r *client.ToolResult) (*mcptool.Error, bool) // reads an isError text block
func ProbeMatrix(t *testing.T, newServer NewServer)        // the three probes: Expect, and no Violations or Warnings
func SchemaContract(t testing.TB, s *mcptool.Server, c Contract)
type Contract struct {
    PathTools []string // tools that return a path (work_dir is required)
    Retired   []string // spellings no schema or description may hold (default workspace_root, workspaceRoot, workspace_dir)
}
```

*(Added 2026-11-28: a hole in the policy found by asn-lookup's migration.)* `OpenWith` opens with the client's options: a cancellation test needs `CancelNotice` for `notifications/cancelled` to be sent, and 25 servers' tests use it.

Closed schemas are checked at registration (§2.2), so `SchemaContract` checks only that:
- each path tool has `work_dir` in `required`;
- no retired spelling appears.

## 7. `cmd/mcpsnap`

```
go run github.com/nlink-jp/mcptool/cmd/mcpsnap record [-call t1,t2] [-probes unknown,type,empty] -- <command> [args] > snap.json
go run github.com/nlink-jp/mcptool/cmd/mcpsnap diff before.json after.json   # exit 1 on a difference
```

- **`record`**:
  0. *(Changed 2026-11-28, migration policy §5, §8.)* `-probes` chooses the calls; the default is `unknown,type` (an unknown name and a wrong type). No arguments (`empty`) is sent only when named: families A/B check required arguments inside the handler today, with no guarantee that a call without them starts no work.
  1. Opens the command with the dual-era client (nlink-jp/mcp's).
  2. Records:
     - `instructions` and the whole `tools/list`, sorted by name, each schema with sorted keys on one line;
       - *(Changed 2026-11-29, v0.1.6.)* "Whole" is each tool's `name`, `title`, `description`, `inputSchema`, `outputSchema` and `annotations`. Up to v0.1.5 only `name`, `description` and `inputSchema` were recorded, so annotations lost in web-fetch's migration would not have shown in the comparison. An absent field is left out of the record; every JSON value has sorted keys. A record taken with v0.1.5 compared with one from v0.1.6 shows every tool with annotations (or the like) as a difference, so take the before-migration record again with v0.1.6;
     - for each tool named with `-call`, the answers to:
       - an unknown name, `{"mcpsnap_unknown":0}`;
       - a wrong type for each declared argument — a value of none of the declared types (`0`, `"mcpsnap"`, `false`, `[]`, `{}`, in that order; `number` covers `0`; never `null`, which an optional argument reads as absent), and none when every candidate is declared — with every other required argument given a placeholder of the right type (`"mcpsnap"` for a string, `0` for a number, `false` for a boolean, `[]` for an array, `{}` for an object), so that a missing required argument is not refused first and the type check goes unrecorded. When `type` is an array, the first non-`null` type is used; with no `type` no placeholder can be chosen, and that argument's wrong-type call is not sent;
       - `{}`, when the tool has `required`.
  3. An answer is recorded as `isError` and the error's `code` and `details` only; messages change their wording and are left out.
  4. Version and name are left out; a migration changes both.
- **`diff`** writes one line per difference, by tool and call.
- **Safety**: it builds only calls that must be refused, and sends them only to tools the operator names.
- **Accepted residual**: where the Go type is wider than the schema (`any`, say), a value of an undeclared type is accepted and the tool really runs; leave such tools out of `-call`. A record shows them as `answered: result`.

## 8. The starting point

`example_test.go` (an `Example`) and the README hold a server with:
- one tool (`echo`, with a required argument `text`);
- started with `serve.Run`;
- tested with `tooltest.Open`, `Call` and `ProbeMatrix` (given the function that builds it).

## 9. Test design

Each test fails before the fix, shown on a real copy's defect; each survey finding is one row.

| Finding (RFP §1) | Test |
|---|---|
| A name in another case passes | `{"Text":…}` to a tool with `text`: `invalid_arguments`, `details.argument = "Text"`; the same for nested struct fields (inside array elements and map values); not matched inside `json.RawMessage`, `any` or an Unmarshaler field |
| A handler that reads no arguments lets unknown names pass | `{"x":1}` to an `AddNoArgs` tool is refused |
| Type errors show Go type names | the message has no `Go struct`, package or type name, and has `must be a number` |
| Embedded struct fields are dropped | a type with an embedded struct registers and accepts its fields |
| A schema that is not closed | registration returns an error |
| A plain-text error without a code | a plain error becomes `internal_error` JSON |
| The code for a failure to encode | returning an unencodable value (`chan`) gives `internal_error` |
| A panic ends the process | a panic in `Work` is `failed`, and the next job runs |
| Queued jobs stay queued after a cancellation | after `Stop`, a queued job is `cancelled` (`CancelledBeforeStart`) |
| Submit after stopping never returns | `Submit` after `Stop` returns `ErrStopped` at once |
| "While it ran" for a job that never ran | a cancellation right after taking it gives `CancelledBeforeStart` |
| A cancellation recorded as a failure | a cancellation while running is `cancelled` |
| No bound | a `Submit` beyond `MaxLive` returns `ErrTooMany` at once |
| Moving stdout aside | a child process calls `GuardStdout`: writes to fd 1 reach stderr, and the returned file is close-on-exec (run on darwin and linux); outside unix `os.Stdout` comes back (type-checked in a windows build) |
| Work that returns nil after a cancellation | `done`; returning an error gives `cancelled` |
| Concurrent progress reports | concurrent `report` calls pass `-race`, and `Get` returns the last value |
| pathguard's reason dropped | `LocalPath` returns pathguard's `reason` |
| *(v0.1.5)* a missing required `work_dir` is refused before `_meta` and `work_dir_required` | a tool requiring `work_dir`, called without it and with `_meta`, runs, and `Resolve` returns the `_meta` value; without `_meta`, or with it `null`, `work_dir_required` (with the server's sentence); any other required name is `missing_argument` even with `_meta` |

Also:
- `Run`'s signals (their registration through the seam) and the order after `Serve`: stop → wait → `AfterDrain(true/false)`.
- `tooltest.ProbeMatrix` passes all three probes on the example server itself.
- `mcpsnap` reports no difference between two records of the same binary, and a difference for a stand-in with one code changed.
- `-race`, `go vet`, and only two dependencies (a `go.mod` test).
