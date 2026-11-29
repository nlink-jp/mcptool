# RFP: mcptool — one place for the MCP servers' tool conventions

> Generated: 2026-11-28
> Status: Approved (2026-11-28)
> Basis: organization ADR-031 (the MCP tool conventions live in one module; the servers stop transplanting them)
> Name: mcptool (the owner's decision, 2026-11-28)

The Japanese version (`docs/ja/mcptool-rfp.ja.md`) is the source; this is its translation.

## 1. Problem Statement

The organization's 32 MCP servers moved their protocol layer onto nlink-jp/mcp (ADR-030, finished 2026-11-28). The "tool conventions" on top of it are still copied into each repository:
- decoding only the declared arguments (ADR-021 §4)
- structured tool errors
- building results
- carrying `_meta` and the work directory (ADR-021 §2, §9)
- serving and shutting down
- long work polled with `check_job` (ADR-030 §4)
- test helpers

The copies fail as ADR-030 said copies of the protocol failed: each in a different way (the table below; measured on 2026-11-28 by three read-only surveys).

| Copy | Measured |
|---|---|
| The layer adapting tools to the module | Family C: 13 servers, 7 variants. Families A/B: 19 servers in 3 groups |
| Argument decoding | A name in another case passes as the declared one: 22 servers fixed it separately, 8 in family C still accept it. Four spellings of the argument-error code: `invalid_input`, `invalid_argument`, `invalid_arguments`, and plain text without a code. Type errors show Go type names |
| Errors | 5 servers have no codes and answer plain text. A failure to encode the result is reported as `network_error` (5) or `invalid_argument` (2) |
| Work-directory adapter | 9 servers × 110–121 lines, differing by 6–47 lines |
| Job managers | 6, 1,894 lines. Defects: a panic ends the process (5); after a cancellation, queued jobs stay "queued" forever (3); Submit after stopping never returns (3); a cancellation recorded as a failure (video-studio); no bound on the number of jobs (video-studio) |
| Serving | moving fd 1 aside (3), signal seams and logger wiring differ per repository |
| Tests | some have no test that their schemas are closed (cve, shodan, report-studio); chrome-pilot's schemas are not closed |

This module implements the conventions in one place. Its users are the organization's MCP server developers; those who benefit are the operators and agents connecting to the servers. A defect in a convention is then fixed once in this module and reaches every server by raising the floor (ADR-031 §3).

## 2. Functional Specification

### API Surface

Go module `github.com/nlink-jp/mcptool`. Packages, type names and function names are settled in the design; below is **what it holds**, with provisional names.

#### (a) Registering tools and their arguments

- A tool is registered with a name, a description, an input schema (hand-written by each repository, not generated) and a handler.
- **The module decodes the arguments before the handler runs.** The handler receives the decoded value (the repository's Go type). A handler that takes its arguments raw says so in its registration, where review sees it.
- Only the names the schema declares are accepted, matched exactly (case included).
  - Refused: an unknown name, a wrong type, a missing required argument, and a name in the Go type that the schema does not declare (an error at registration).
  - A refusal **names the argument and the expected type**; no Go type names. The code is `invalid_arguments` (unknown name, wrong type) or `missing_argument` (missing required), with the name in `details.argument` (§3).
- A handler that reads no arguments (`get_usage` and the like) still refuses unknown names (four servers let them pass today).
- Empty and `null` arguments mean no arguments (nlink-jp/mcp normalizes them to `{}`).

#### (b) Errors

- A tool failure is an `isError` result holding one text block with the JSON `{code, message, details}` (ADR-030 §2). Each repository keeps its own list of codes. An optional `retryable` field is written only when true (§3).
- A plain Go error returned by a handler becomes the internal-error code.
- So does a failure to encode the result.

#### (c) Results

- A value is one JSON text block; HTML characters are not escaped (as in nlink-jp/mcp).
- Blocks as given, and image blocks (chrome-pilot, urlscan), can be returned.
- `get_usage`'s manual is returned as plain text (today: plain text, a JSON string or a JSON object, depending on the server).

#### (d) `_meta` and the work directory

- Reads the call's `_meta` (`jp.nlink/work_dir`, ADR-021 §9).
- Resolves a tool's `work_dir` from its argument and `_meta` in ADR-021 §2's order, using nlink-jp/pathguard's judgement, and returns its refusals as (b)'s errors. Today's `work_dir_*` codes and details do not change.

#### (e) Serving and shutting down

- Runs nlink-jp/mcp's `ToolServer` over stdio.
- Stops on SIGINT and SIGTERM, with a seam so tests can check the registration.
- Uses the organization's options (Workers 1, QueueDepth 256, logging to stderr). A server whose cleanup has a bound may set `ShutdownGrace` to it.
- **A stdout guard** can be chosen, so that a linked C library writing to stdout cannot break the MCP stream (three servers do this today).
- After `Serve` returns:
  1. cancel the background work;
  2. wait for it within a bound;
  3. free resources (close an engine, say) only if it stopped; after a timed-out wait, leave them to the end of the process.

#### (f) Jobs (`check_job`)

- Submit, read the state, wait for the jobs to stop. Job ids are unguessable random strings.
- A job runs under a context beneath the server's. The context is checked right after a job is dequeued.
- States are `queued`, `running`, `done`, `failed`, `cancelled` (§3). A cancelled job is recorded as `cancelled`, telling a job cancelled before it started from one cancelled while it ran. On stopping, every job left in the queue is settled as cancelled before it started.
- A panic inside a job is recorded as that job's failure; the process goes on.
- Options: the number of runners (serial, N, unbounded), a bound on live jobs (refused beyond it, never left waiting), and how many finished jobs are kept.
- Each repository may keep its own progress shape and builds the JSON `check_job` returns (except for the differences §3 settles).
- The work itself is a function each repository passes.

#### (g) Test helpers

- Opening a server with nlink-jp/mcp's client over io.Pipe.
- The three probe clients (legacy only, dual, modern only; ADR-030 §7).
- ADR-021 §10's schema architecture test, called in one line:
  - every schema is closed;
  - a tool returning a path has `work_dir`;
  - no retired spelling.
- **A before/after comparison of what clients see.** It records `tools/list` and representative error answers (unknown argument, wrong type, missing required) and compares them. It is used, throwaway, to verify a migration; the records are not committed.

#### (h) A starting point

- A minimal one-tool server in the README and the tests. A new server starts from it instead of copying another.

### Input / Output

A library has no input or output of its own; JSON-RPC over MCP stdio is nlink-jp/mcp's.

### Configuration

None. Options are passed by the calling code.

### External Dependencies

The standard library, nlink-jp/mcp and nlink-jp/pathguard only (ADR-031 §1); both are organization modules written with the standard library only.

## 3. Design Decisions

- **Go.** All 32 servers are Go.
- **One layer for the conventions,** beside nlink-jp/mcp (the specification) and nlink-jp/pathguard (judging places): the organization's own rules, which are neither (ADR-031 §1, §2).
- **Versions are floors** (ADR-031 §3). This module's floor is set when the first server moves.
- **How the client-visible differences are settled** (the owner's decision, 2026-11-28):
  1. **Argument-error codes** are `invalid_arguments` (unknown name, wrong type) and `missing_argument` (missing required), both with the argument's name in `details.argument`. The most common spelling wins, so the fewest repositories change (`invalid_arguments` 14, `invalid_input` 7, `invalid_argument` 6, no code 5).
  2. **`retryable`** is an optional field of the error, written only when true; any server may use it. The `false` bigquery always wrote is no longer written (absent means false).
  3. **Job states** are `queued`, `running`, `done`, `failed`, `cancelled`. The three that spelled failure `error` (gem-scribe, voice-scribe, image-forge) become `failed`. A cancellation is told apart from a failure and shown as `cancelled`.
  4. **Retired work-directory spellings** (`workspace_root`, `workspaceRoot`, `workspace_dir`) get no special treatment. ADR-021 §4 allowed it "for one release cycle", which has passed; they are refused with `invalid_arguments` like any unknown name (four servers' answers change).
  5. Each changed answer is recorded in the repository's migration ADR; its manual (`get_usage` and its source) and the tests pinning it change in the same commit.
- **Out of scope.** None of these is held, being either new to the copies or meaning different things per repository:
  - structuredContent and outputSchema
  - response budgets (`max_bytes`, the 128 KiB caps)
  - the tasks extension
  - the tools themselves
  - the lists of error codes
  - logging setup (`internal/logging`)

## 4. Development Plan

### Phase 1: Design

- Architecture, detailed design and development plan, in both languages.
- One independent pass against this RFP and ADR-031, then approval before code (ADR-029).
- The detailed design measures the job shape against the six real managers to confirm they fit.

### Phase 2: Core

(a)–(e), and (g)'s test helpers.

- Tests that fail before the fix; each defect the surveys found becomes one test line.
- Tests of the default options and of the stdout guard.

### Phase 3: Features

(f) jobs, (g)'s before/after comparison, (h) the starting point.

### Phase 4: Release

- README in both languages, CHANGELOG, AGENTS.
- One independent pass before the release, and one more over the fix diff.
- Release v0.1.0 and update lib-series.
- The migration policy (ADR-031 §5) is a separate document of this module (stage 3 of the plan).

## 5. Required API Scopes / Permissions

None.

## 6. Series Placement

- Series: lib-series
- Reason: a library the organization's servers share, beside nlink-jp/mcp and nlink-jp/pathguard.
- Name: `mcptool` (the owner's decision).

## 7. External Platform Constraints

- None; following the MCP specification is nlink-jp/mcp's.
- The dependency is at or above that module's floor (ADR-031 §3).

---

## Discussion Log

- 2026-11-28: ADR-031 accepted: the conventions go to a new module, versions are floors, all 32 servers move in this session (the owner's decisions).
- 2026-11-28: after three surveys (families A/B, family C, the job managers), the owner added nine requirements:
  - the work-directory adapter
  - catching panics inside jobs
  - the stdout guard
  - messages without type names
  - `get_usage` as plain text
  - the code for an encoding failure
  - keeping the manuals in sync
  - the before/after comparison
  - the starting point
- 2026-11-28: the name is mcptool; argument errors are `invalid_arguments` and `missing_argument` (with `details.argument`); `retryable` is optional; job failures are `failed` (the owner's decisions). Retired work-directory spellings get no special treatment, ADR-021 §4's period having passed.
- 2026-11-29: migrating web-fetch showed that the copies did hold "tool annotations", listed as out of scope (every web-fetch tool sends `readOnlyHint` and the rest). The premise "new to the copies" was wrong. By the owner's decision, `Tool` carries `Annotations` and hands it to nlink-jp/mcp unchecked (v0.1.6; design §2.2 item 6). Moving would drop them from `tools/list`, so they do not stay out of scope.
- Not taken:
  - keep the copies and check them byte for byte (ADR-031 Alternatives)
  - packages of nlink-jp/mcp (ditto)
  - move each server when next changed (the owner's decision)
