# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project adheres
to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.6] - 2026-11-29

### Added

- **`Tool.Annotations`**: a JSON object handed to nlink-jp/mcp as it is and
  sent as the tool's `annotations` in `tools/list` (`readOnlyHint` and the
  rest; the content is not checked). Annotations that are not an object are
  a registration error. The RFP had left annotations out of scope as new to
  the copies, but web-fetch sends them on every tool, and moving it would
  have dropped them (design §2.2 item 6; the owner's decision, 2026-11-29).
  The floor stays v0.1.1; a server that sends annotations requires v0.1.6.

### Fixed

- **`mcpsnap record` records the whole `tools/list` entry**, as the design
  says: each tool's `title`, `outputSchema` and `annotations` beside its
  name, description and input schema, and `diff` names a change in any of
  them. Only the name, description and input schema were recorded, so a
  migration that dropped a tool's annotations would have compared clean.
  Retake a before-migration record with v0.1.6: compared with a v0.1.5
  record, every tool with annotations shows as a difference.

### Documentation

- A handler taking `work_dir` gets the directory only from `Resolve`; the
  migration policy names what each repository keeps testing for jobs and the
  stdout guard's error.

## [0.1.5] - 2026-11-28

### Fixed

- A call leaving out a required `work_dir` with no `_meta` either was
  refused as `missing_argument`; organization ADR-021 §4 answers it
  `work_dir_required`, with the server's sentence, which every server did
  before its migration. Decoding no longer refuses a missing `work_dir` at
  all: `workdir.Resolve` reads `_meta` and answers `work_dir_required` with
  neither. v0.1.4 had excused it only when `_meta` named it. Found by
  data-toolbox-mcp's e2e.

### Tests

- The defaults the servers rely on — one call at a time, calls sent side by
  side waiting rather than refused — are pinned (40 at once). Found missing by
  data-toolbox-mcp's pre-release review.

## [0.1.4] - 2026-11-28

### Fixed

- A tool that lists `work_dir` in `required` (organization ADR-021 §3) refused
  a call that left it out and named the work directory in `_meta`
  (`jp.nlink/work_dir`) as `missing_argument` — ADR-021 §2's second channel,
  the one gem-agent and lagent use. `work_dir` is now the one required name a
  call may leave out (or send `null`) when `_meta` carries the key with a
  value other than `null`; the field reaches the handler empty and
  `workdir.Resolve` reads `_meta`. Found by data-toolbox-mcp's migration
  (design §2.3 rule 3).

### Documentation

- The migration policy §2.4: a server taking `work_dir` requires v0.1.4, gets
  the directory only through `Resolve(ctx, a.WorkDir)`, and tests a call that
  names it in `_meta` alone.

## [0.1.3] - 2026-11-28

### Added

- `tooltest.OpenWith`: `Open` with the client's options (`CancelNotice` for a
  test of cancellation). Found missing by asn-lookup's migration: 25 servers'
  tests open the client with options.

### Documentation

- The migration policy: a handler's own argument errors are
  `invalid_arguments`, a missing one-of argument `missing_argument` with
  `details.one_of`; `instructions` go into `Info`; shell e2e expectations
  change with the code; hand-written line tests are sorted into protocol
  checks (removed) and tool checks (`tooltest.Call`).

## [0.1.2] - 2026-11-28

### Added

- `workdir.Where` and `workdir.Sensitive`: the pass-throughs to pathguard
  that four servers copied (migration policy §8).
- `mcpsnap record -probes`: the kinds of call to send (`unknown`, `type`,
  `empty`).

### Changed

- `mcpsnap` sends an unknown argument and a wrong type by default; a call
  without arguments only when `-probes` names `empty`. Today's servers check
  required arguments inside their handlers, with no guarantee such a call
  starts no work (migration policy §5).

### Documentation

- `docs/{ja,en}/migration`: the common policy for moving the 32 servers
  (organization ADR-031 §5).

## [0.1.1] - 2026-11-28

### Fixed

- A pointer-only cycle behind a slice, an array or a map (`[]P` with
  `type P *P`) passed registration, and a call holding such an argument
  would make the nested-name walk loop forever. Registration refuses it
  now: a recursive type is accepted only when the cycle itself passes
  through a slice, an array or a map.

## [0.1.0] - 2026-11-28

### Added

- The nlink-jp MCP servers' tool conventions in one module (organization
  ADR-031), on nlink-jp/mcp v0.4.0 and nlink-jp/pathguard v0.3.1:
  - `mcptool`: `Server`; tools registered with a Go type for their arguments
    (`Add`, `AddNoArgs`, `AddRaw`). Registration matches the hand-written
    schema against the type (closed schema, the same names, json names,
    embedded structs promoted, nested types checked). A call is decoded
    before the handler runs: unknown names byte for byte (nested too) and
    wrong types are `invalid_arguments`, a missing required argument
    `missing_argument`, the name in `details.argument`, worded with the
    schema's type. `Error` (`retryable` written only when true); results
    `Text`, `Blocks`, `Image`, any other value as one JSON line with HTML
    characters kept; `Meta`.
  - `mcptool/workdir`: pathguard's Resolver with the call's `_meta`, its
    refusals as `mcptool.Error`.
  - `mcptool/serve`: `Run` (SIGINT/SIGTERM, then stopping and waiting for the
    background work, `AfterDrain` told whether it stopped) and
    `GuardStdout` (fd 1 kept for the stream, close-on-exec; C library writes
    to stderr).
  - `mcptool/job`: the `check_job` manager — FIFO runners or unbounded,
    `MaxLive` refused at once, cancellation told apart before and while
    running, a panic recorded as the job's failure, `Stop` settling the
    queue.
  - `mcptool/tooltest`: `Open`, `Call`, `ToolError`, `ProbeMatrix`,
    `SchemaContract`.
  - `cmd/mcpsnap`: records what a server shows its clients and compares two
    records, to check a migration.
- Reference manual in English and Japanese, with a test that it names every
  exported name.
