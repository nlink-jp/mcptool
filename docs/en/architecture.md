# Architecture: mcptool

> Date: 2026-11-28
> Status: Approved (2026-11-28)
> Parent documents: [mcptool-rfp.md](mcptool-rfp.md) (approved 2026-11-28), organization ADR-031
> Child documents: [design.md](design.md), [development-plan.md](development-plan.md)

The Japanese version (`docs/ja/architecture.ja.md`) is the source; this is its translation.

## 1. Place and dependencies

```
each server (32)
  ├─ its tools ── schemas, handlers, error codes, response budgets
  ▼
mcptool ── the conventions layer (this module)
  ├─ nlink-jp/mcp       ── the protocol (server.ToolServer, client, probe)
  └─ nlink-jp/pathguard ── judging places (workdir.Resolver)
```

- Dependencies: the standard library, nlink-jp/mcp and nlink-jp/pathguard only (ADR-031 §1).
- nlink-jp/mcp and pathguard are required at or above their floors (ADR-031 §3).
- Relays and clients do not use this module (ADR-031 §5).

## 2. Components and the RFP items each carries

| Component (package) | RFP items | Holds |
|---|---|---|
| `mcptool` (root) | (a) (b) (c) | `Server`, tool registration (`Add`, `AddRaw`, `AddNoArgs`), argument decoding, `Error`, results (`Text`, `Blocks`, `Image`), the call's `_meta` (`Meta`) |
| `mcptool/workdir` | (d) | wraps pathguard's `workdir.Resolver`, takes `_meta` from the context, turns refusals into `mcptool.Error` |
| `mcptool/serve` | (e) | stdio, signals, the stdout guard, the default options, and the phase after `Serve` (stop the background work, wait, free resources if it stopped) |
| `mcptool/job` | (f) | the `check_job` job manager |
| `mcptool/tooltest` | (g) | a client over a pipe, the three probes, the schema-contract test, a call helper |
| `cmd/mcpsnap` | (g)'s comparison | records a real binary's `tools/list` and the error answers of named tools, and compares two records (not distributed; used with `go run`) |
| `example_test.go`, README | (h) | a minimal one-tool server |

## 3. What each component promises

### 3.1 `mcptool`

- **Registration matches the schema against the Go type.** If they disagree, registration returns an error and the tool is not added. It checks four things:
  - the schema is `type: object` with `additionalProperties: false`;
  - the Go type's field names (their json names, through embedded structs) and the schema's `properties` are the same set. RFP (a) asks to refuse "a name in the Go type that the schema does not declare"; this also refuses the converse, because a name the schema declares and the Go type lacks is an argument accepted and then silently dropped (knowledge: "do not declare an argument that is ignored");
  - every `required` name is in `properties`;
  - every field states its json name.
- **At a call, the arguments are decoded before the handler runs.**
  - Names match exactly, case included — nested struct fields too (inside arrays and map values).
  - Three refusals: an unknown name or a wrong type is `invalid_arguments`, a missing required argument `missing_argument`, with the name in `details.argument`.
  - No Go type names in messages; the expected type is said by the argument's schema `type`, and at the end of a nested path by the target's Go kind put in the same words (`a string` and so on) (design §2.3).
- **Results.** A value the handler returns becomes one JSON text block; `Text`, `Blocks` and `Image` go out as they are. `*Error` becomes the structured error, any other error `internal_error`, and so does a failure to encode.
- **The call's `_meta`** can be read from the handler's ctx (workdir uses it).
- Output is written with an encoder that keeps HTML characters (as in nlink-jp/mcp).

### 3.2 `mcptool/workdir`

- Resolves the work directory from the argument and `_meta`, in ADR-021 §2's order, with pathguard's judgement.
- A refusal's code, message and details move from pathguard's error into `mcptool.Error` unchanged; today's `work_dir_*` answers do not change.

### 3.3 `mcptool/serve`

- One `Run`:
  - serves the `Server` over stdio;
  - cancels the server's ctx on SIGINT or SIGTERM;
  - after `Serve` returns, stops the registered background work in order, waits within a bound, and tells the cleanup function whether it all stopped.
- An optional stdout guard: fd 1 is duplicated for the MCP stream alone (the duplicate close-on-exec) and fd 1 itself repointed at stderr. Outside unix (windows) it returns `os.Stdout` as it is (as gem-scribe's copy does).
- Streams, signals and the guard have seams that tests replace.

### 3.4 `mcptool/job`

- Submit, get, stop, wait.
- States `queued`, `running`, `done`, `failed`, `cancelled`; a cancellation is told apart before and while running.
- Three ways to run (serial, N runners, unbounded). Beyond the bound on live jobs, a submit is refused, never left waiting.
- A panic inside a job is that job's `failed`.
- Each repository chooses its progress type as the type parameter and builds the `check_job` JSON from a `Snapshot`.

### 3.5 `mcptool/tooltest`

- Used from tests only. Opens a `Server` with nlink-jp/mcp's client over io.Pipe.
- Runs the three probes. A server can be served only once (nlink-jp/mcp's `Serve`), so it takes a function that builds the server, and builds a fresh one for each.
- The schema-contract test in one line (a tool returning a path has `work_dir`; no retired spelling).
- Calls a tool by name with raw arguments and returns the answer.

### 3.6 `cmd/mcpsnap`

- Opens a real binary with the dual-era client.
- Writes, as JSON in a fixed order:
  - the whole `tools/list`;
  - for each named tool, the answers to calls it must refuse (an unknown name, a wrong type per argument, a call without its required arguments).
- Compares two records and lists the differences.
- **It sends only calls that must be refused,** and only to tools the operator names: a handler that reads no arguments really runs in the old code (the RFP §1 table).

## 4. Decisions

| # | Decision | Why |
|---|---|---|
| 1 | Argument decoding is closed by matching the registered Go type against the schema | If raw arguments never reach a handler, there is no place left for a copy (ADR-031 §6). Names are matched against a set checked at registration, not by a way of comparing strings |
| 2 | A closed schema is enforced at registration, not by a test | chrome-pilot shipped schemas that were not closed. A test can be forgotten; registration is passed by every server |
| 3 | The expected type is said by the argument's schema `type`, not the Go type (at the end of a nested path, the Go kind in JSON words); the check itself uses the Go type | The caller sees the schema; a Go type name is internal and means nothing to it. Checking values against the schema (a JSON Schema validator) is new to the copies and not held |
| 4 | Building the `check_job` JSON stays in each repository | Progress has four shapes, each written into its repository's manual as a contract (RFP §2 (f)) |
| 5 | The stdout guard works on unix and does nothing elsewhere | It stays within what the standard library's `syscall` can do (the dependency rule). Of the four that use it (report-studio, gem-scribe, voice-scribe, image-forge), gem-scribe also ships windows, where it uses `os.Stdout` as it is |
| 6 | The comparison is a command, not a test | What has to be compared is the binary from before the migration; a test only has the code after it |
| 7 | One package per component | The 26 servers without jobs do not import `job`; the test helpers are imported from tests only |

## 5. Out of scope

As in RFP §3, and also:
- an API that calls a tool directly by name (tests go through `tooltest`'s pipe, as in nlink-jp/mcp's server-migration §6);
- an API that reads the call's era (no server uses it).

Held because a copy has it: per-call logging (the two ask-* servers; the `LogCalls` option, design §2.6).
