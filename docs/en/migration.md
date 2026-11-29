# Moving the in-house MCP servers onto nlink-jp/mcptool — the common policy

| Field | Value |
|---|---|
| Status | Approved (2026-11-28); carried out 2026-11-29 — all 32 servers and both relays released, and `check-org.sh` holds the floors and the no-copies check (organization ADR-031 §6) |
| Scope | the 32 in-house stdio MCP servers (organization ADR-031 §5) |
| Requires | nlink-jp/mcptool v0.1.3 (§8), nlink-jp/mcp v0.4.0, nlink-jp/pathguard v0.3.1 |
| Arbiters | organization ADR-031, mcptool's detailed design (`design.md`), this document, each repository's ADR |

The Japanese version (`docs/ja/migration.ja.md`) is the source; this is its translation. This is mcptool's document, a guide for those who use it: each server moves as its own work, following it (organization ADR-025 §6).

- Each repository's ADR cites this document and writes only what differs there.
- A decision a migration needs that this document or mcptool's design does not cover is not made on the server's side: the document and design change on mcptool's side first, then the server's work resumes.

## 1. What goes, and what stays

**What goes** (mcptool holds it; detailed design §2–§6):

| What goes | Where | Instead |
|---|---|---|
| The layer adapting tools to the module | family C: `internal/mcpserver` (`internal/mcp/mcpserver`) and `transport`; families A/B: `internal/mcp`'s shell (`Serve`, `toolResult`, `textResult`, `jsonResult`, `errorResult`, `toolError`, `structuredError`) | `mcptool.New`, `Add`, `AddNoArgs` |
| Argument decoding | `decodeArgs`, `parseArgs`, `unmarshalStrict`, `argNames`, `jsonNames`, decoding inside handlers | `mcptool.Add[A]` (the handler receives the decoded `A`) |
| The error type | `internal/toolerr`'s `Error`, `New`, `Newf`, `WithDetails`, `Is` | `mcptool.Error`, `NewError`, `Errorf`. **Code constants stay in each repository** (`internal/toolerr` becomes a package of constants only) |
| The work-directory adapter | `internal/workdir`, `internal/mcp/workdir` (9; copies of `Where` and `Sensitive` included) | `mcptool/workdir` |
| Job managers | `internal/job`, `internal/mcp/job` (6) | `mcptool/job` |
| Serving boilerplate | `signal.NotifyContext` seams, stdin/stdout seams, `drainJobs`, moving stdout aside (`mcpClaim`, `redirectStdoutToStderr` and the like) | `serve.Run`, `serve.GuardStdout` |
| Copied tests | the probe matrix, hand-written pipe clients, tests that schemas are closed | `tooltest.ProbeMatrix`, `Open`, `Call`, `ToolError`, `SchemaContract` (closed schemas are checked at registration) |

**What stays**:
- the tools, their hand-written schemas, their lists of error codes;
- response budgets (`max_bytes`, the 128 KiB caps, `capStrings` and the like);
  - *(added 2026-11-28; a hole found by shodan-lookup's migration)* a budget measures the result as mcptool writes it: on one line, HTML characters not escaped (`json.Encoder` with `SetEscapeHTML(false)`, no trailing newline). Measured indented or with `json.Marshal`, it thins and refuses against a number other than what is sent. A result under the ceiling is returned as the bytes measured, through `mcptool.Text` (what is measured is sent). A function counting escaped bytes gets a test against the real encoding (on Go 1.27 an invalid byte is the three bytes of U+FFFD, `\b` and `\f` two);
  - *(same)* where the backstop runs twice (inside a handler and before the ceiling), the second pass does nothing: a shortened string is the limit's length, its mark included;
- empty-string, range and format checks inside handlers (mcptool's "required" means absent or null only; design §2.3);
- domain tests. The tests that called the removed internal functions (12 files) keep the findings they check, rewritten on `tooltest`.

## 2. Moving each family

### 2.1 Registering tools

- Each tool's arguments become one struct type, each field naming its json name, the set of names equal to the schema's `properties`; `mcptool.Add` checks this at registration.
- **When registration refuses, decide which side is right and fix it**, recording it as a client-visible change in the ADR:
  - a name in the schema and not in the struct is today an argument accepted and silently dropped: remove it from the schema, or add it to the struct and use it;
  - a name in the struct and not in the schema is today an argument accepted without being declared: add it to the schema if used, remove it from the struct if not.
- A tool that reads no arguments (`get_usage` and the like) is registered with `AddNoArgs`. If today's schema has an empty `properties: {}`, it stays (`tools/list` does not change).
- Only a tool that truly needs its raw arguments uses `AddRaw`, with the reason in the ADR.
- *(Added 2026-11-29: a gap found migrating web-fetch)* A repository that sends tool annotations hands the same JSON to `Tool.Annotations` (from v0.1.6, which is then its floor). `tools/list` does not change. Among the servers surveyed (2026-11-29), only web-fetch sends annotations.

### 2.2 Handlers

- The shape is `func(ctx context.Context, args A) (any, error)`.
- Success returns the value (families A/B lose their indentation; design §5.1). A manual as plain text is `mcptool.Text`, an image `mcptool.Image`, blocks as given `mcptool.Blocks`.
- Failure returns `*mcptool.Error` (with the repository's code constant); a plain error becomes `internal_error`.
- **An argument error found inside a handler** (an empty string, a range, a format — rdns's "a /25 block is not allowed", say) is `invalid_arguments` with the argument's name in `details.argument`. The 13 servers that answer `invalid_input` or `invalid_argument` today move their argument errors to it too (the owner's decision, 2026-11-28): the same code as a refusal at decoding, so a caller handles argument errors by one code. Failures that are not about an argument (the upstream's error, no data) keep each repository's codes.
- **A missing "one of" argument** (asn's `ip` or `ips`, say) is `missing_argument` with `details.one_of`, an array of the arguments' names as strings (no `details.argument`).
- Both show only in calls `mcpsnap` does not send; each repository's `tooltest` tests pin them (§5).
- **The five that answered errors as plain text without codes** (abuse, asn, icloud-relay, mac, tor-exit) give each failure a code, listed in the manual's recovery table.
- Only workdir reads `_meta`, through `mcptool.Meta(ctx)`.

### 2.3 Serving

`instructions` go into `mcptool.Info` at creation, also for the nine that pass them later with `SetInstructions` today (each is a constant known at creation).

```go
s, err := mcptool.New(mcptool.Info{Name: name, Version: version, Instructions: instructions}, mcptool.Options{})
// ... mcptool.Add(...)
err = serve.Run(ctx, s, serve.Options{Background: ..., AfterDrain: ...})
```

| Repository | Adds |
|---|---|
| the four that moved stdout aside (report-studio, gem-scribe, voice-scribe, image-forge) | `serve.GuardStdout()` first thing at startup, its file passed as `Options.Stdout` |
| the six with jobs | `Background: []serve.Background{jobs}` |
| image-forge | `AfterDrain` closes the engine only when `drained` (as today) |
| voice-studio | `AfterDrain` stops the engine's supervisor (keeping today's order of `sup.Stop`) |
| pcap-analyzer-mcp | `DrainTimeout: 60s` (as today); `mcptool.Options.ShutdownGrace` above the container cleanup's bound (30 s), closing ADR-0011's "cut at the 5-second grace" (§4); the end after a signal can then take up to the grace plus 60 s |
| ask-gemini, ask-llm | `mcptool.Options.LogCalls: true`. Today's per-call log is Info and carries the error; `LogCalls` is Debug and does not — recorded in the ADR as a client-visible change |

The logger stays the repository's own (`internal/logging` and the like).

### 2.4 The work directory

- The copies are built two ways (`NewResolver(serverDirs…)`, and report-studio's, chrome-pilot's and image-forge's `NewResolverFor(places…)`); both become `workdir.New(pgwd.Options{Protected: …, RequiredHint: …})`:
  - `Protected` takes today's `pathguard.ServerDir(...)` and the like;
  - `RequiredHint` keeps today's sentence (the `work_dir_required` message does not change).
- `Resolve(ctx, arg)`, `Validate` and `CheckBeneath` keep their names.
- `LocalPath` and `OutboundPath` return `(reason, why)`; chrome-pilot's `details.reason` uses the first. The copies that return one value today (video-studio, voice-studio, image-forge) use `why` at the call site.
- `Where` and `Sensitive` come from `mcptool/workdir` (§8; data-toolbox, pcap, gem-scribe and voice-scribe use them).
- **opencti** calls pathguard's `workdir` directly and moves to `mcptool/workdir`. Its three `errors.As` checks for `*workdir.Error` (`internal/mcp/tools.go`, `internal/app/commands.go`) become `*mcptool.Error`, and the CLI's `file --out` path gets a test.
- *(added 2026-11-28; a hole found by data-toolbox's migration)* **A server that takes `work_dir` requires mcptool v0.1.5 or later.** Up to v0.1.3, a tool requiring `work_dir` refuses a call that names the work directory only in `_meta` (organization ADR-021 §2, the gem-agent and lagent channel) as `missing_argument`; v0.1.4 refuses a call with neither as `missing_argument` instead of §4's `work_dir_required` (detailed design §2.3 rule 3):
  - so a handler **always gets the work directory from `Resolve(ctx, a.WorkDir)`**, never from `a.WorkDir` directly: given in `_meta`, the field arrives empty;
  - tests: a call without the `work_dir` argument and with `jp.nlink/work_dir` in `_meta` does its work in that directory, and one with neither is `work_dir_required`.

### 2.5 Jobs

- `job.New[P](job.Options{…})` takes today's way of running (detailed design §5's table):
  - the trio: `Runners: 1`;
  - pcap: `Runners: <config>`, `MaxLive: 64`;
  - video-studio and voice-studio: `Unbounded` (the default bound of 128).
- The work is a `Work[P]` function that returns an error when it sees the cancellation. voice-studio returns nil after a cancellation today; that is fixed.
- Each repository builds its `check_job` answer from `Snapshot[P]`:
  - progress shapes, times and fields such as `tool` stay as they are;
  - only the state spellings become `queued`, `running`, `done`, `failed`, `cancelled` (RFP §3).
- The "not found" message is rewritten in each repository's words; gem-scribe's and voice-scribe's copy slip ("re-submit generate") is fixed.
- *(added 2026-11-29; holes found by gem-scribe's migration)* What the removed copies' tests pinned and mcptool cannot test stays tested in each repository:
  - `check_job`'s answer, compared whole for each state (the progress, `done`'s `fraction`, the times, the failure's and the cancellation's code and sentence, the "not found" sentence);
  - the job scheduling chosen (`Runners` and the like), by the concurrency and the order;
  - the `work_dir_required` sentence through the wired resolver, word for word, and the cleanup bound's value (`DrainTimeout`);
  - `serve.GuardStdout` returns the bare errno on failure, so the caller says what failed (keeping today's copy's words).

## 3. What clients will see change

Every row of detailed design §5.1's table that applies goes into the repository's ADR.

- For each row, the manual (`get_usage` and its source) and the tests pinning it change in the same commit — and so does a shell e2e (`scripts/e2e.sh`) that checks wording or codes (rdns's `unknown field`, `invalid_input` and the like).
- **Nothing else that clients see changes.** A change in calls refused at decoding is found by §5's comparison; a handler's own errors (§2.2) are not seen by it and are pinned by each repository's `tooltest` tests. Both are written in the ADR.

## 4. Defects fixed along the way

The defects the surveys found in released versions are closed structurally by the migration and recorded in each ADR under "defects found":
- a name in another case is accepted (8 in family C);
- pcap's container cleanup can be cut at the 5-second grace (closing ADR-0011's accepted residual);
- handlers that read no arguments accept unknown names (report-studio, chrome-pilot, pcap);
- chrome-pilot's schemas are not closed;
- errors without codes (5); the wrong code for a failure to encode (7);
- a name check that does not follow embedded structs (asn, cert, vpn);
- no test that schemas are closed (cve, shodan, report-studio): registration checks it now;
- jobs: a panic ends the process (5), queued jobs after a cancellation, Submit after stopping, a cancellation recorded as a failure, no bound.

A defect found during the migration is fixed the same way and recorded (the owner's rule: no known defect is left as out of scope).

## 5. Tests and the comparison

1. **Test shape**:
   - tool tests use `tooltest.Open`, `Call` and `ToolError`; a test that needs the client's options (`CancelNotice` for a cancellation test, say; 25 servers) opens with `tooltest.OpenWith`;
   - **hand-written line tests** (19 servers: `tools/call` lines written by hand through a helper that answers `initialize`) are sorted by what they check: protocol behaviour (non-object arguments, an unknown tool, the line limit and the like) is removed — nlink-jp/mcp tests it; tool behaviour moves to `tooltest.Call`, which takes the raw arguments as a string;
   - each repository has one `tooltest.ProbeMatrix` and one `tooltest.SchemaContract` (naming its path tools);
   - domain tests inside handlers stay;
   - *(added 2026-11-28; a hole found by shodan-lookup's migration)* **compare codes whole.** `invalid_arguments` contains `invalid_argument`, so a test checking a code with `strings.Contains` passes on either. Read the error with `tooltest.ToolError` and compare `Code` and `Details["argument"]`. A CLI test that checks a code by substring is fixed the same way;
   - *(same)* every argument check inside a handler or the engine is pinned one by one, down to the name in `details.argument`, so that a swapped name fails a test.
2. **The before/after comparison (`mcpsnap`)**:
   - record the version before (the one installed today) and after (the `dist/` binary), and compare;
   - run it by version: `go run github.com/nlink-jp/mcptool/cmd/mcpsnap@v0.1.6 …` — without a version, inside a server's module, the mcpsnap of its go.mod's version runs;
   - the only differences are the rows §3 put in the ADR and the changes §2.1 decided (a handler's own errors are pinned by tests, not by the comparison); an unexplained difference stops the release;
   - **the calls sent**: `mcpsnap` defaults to an unknown name and a wrong type only (§8's change); every one of the 32 refuses both before any work starts today (checked 2026-11-28);
   - no call without arguments (`{}`): families A/B check required arguments inside handlers today. Every one checked refused before any I/O, but nothing guarantees it, family C included. The `missing_argument` answers are pinned by each repository's `tooltest` tests, not by the comparison;
   - left out of `-call`:
     - tools that read no arguments in today's version (report-studio's `get_usage`, chrome-pilot's `list_pages`, pcap's `get_usage` and `describe_runtime`), which really run there;
     - tools with an argument whose Go type is wider than its schema (`any` and the like; detailed design §7's accepted residual);
   - **run cut off from credentials**: point `HOME`, `XDG_CONFIG_HOME` and `CLOUDSDK_CONFIG` at an empty temporary directory and empty the key variables (bigquery's ADC comes from `~/.config/gcloud`), so that a call that runs by mistake neither costs nor reaches anything outside. A server that will not start without a configuration gets a stand-in one (without keys) in that directory.
3. **The real binary**: the three probes against the `dist/` binary.
4. **e2e**:
   - an e2e that costs nothing and reaches nothing outside runs;
   - **brave-search's e2e does not run** (the real API: four billed calls);
   - an e2e that costs money or quota (bigquery's `live-test`, shodan's `e2e-credits`, ask-gemini's Vertex and the like) runs only after its cost is estimated, told and agreed.

## 6. Documents and versions

- README in both languages, CHANGELOG, AGENTS and CLAUDE.md are updated.
- The dependency rule's sentence becomes "the standard library, and nlink-jp modules written under the same rule (mcp, mcptool, pathguard)".
- The version is a minor bump.
- *(added 2026-11-28; holes found by the asn and shodan migrations)* ADR-0001's decisions that ADR-0002 replaces (keeping the shell, `decodeArgs` and the like) and the RFP's lines naming the argument code get a note that ADR-0002 replaced them. When an ADR's example writes an escape such as `\u0026`, check it in the file as written (a file-writing tool may unescape it).
- mcptool's floor (ADR-031 §3) is set with the first server's release (the reference, asn-lookup); writing it into the organization ADR's table is the organization repository's work (§9).

## 7. How it proceeds

1. Each family's reference goes first, through release: asn-lookup for A, shodan-lookup for B, data-toolbox-mcp for C. A hole in this policy is fixed here before the rest.
2. The other 29, one at a time per family; twins and siblings as sets (ask-gemini/ask-llm, gem-scribe/voice-scribe/image-forge, brave-search/web-fetch).
3. For each one:
   1. open an issue;
   2. commits:
      - `docs(adr)` (its ADR);
      - one per client-visible change, its code, manual, tests and README in both languages together (`feat`/`fix`);
      - `refactor` only for moves that change nothing clients see;
      - each defect found, its own `fix:`;
   3. `make test` (and `make check` where there is one) in a call separate from the commit;
   4. §5's comparison;
   5. release (CONVENTIONS, the tap's sha256 matched);
   6. close the issue with a link to the release.
4. One independent pass per family before release; after fixes, one more over the fix diff.
5. The umbrellas' references are updated at each family's end (part of the release steps; ADR-025 §6).
6. The reference data-toolbox uses neither jobs nor moving stdout aside, so family C's second reference — the first of the trio, gem-scribe — goes next, to find the holes in jobs and `GuardStdout` there.

## 8. What mcptool changes for this policy

- **`mcpsnap` defaults to two probes, an unknown name and a wrong type.** A call without arguments (`{}`) is sent only when named, as in `-probes unknown,type,empty` (§5's reason).
- **`mcptool/workdir` gains `Where` and `Sensitive`.** Four servers copy them (`Where` returns the end of pathguard's `Where`); both carry pathguard's judgement.
- Detailed design §3 and §7 change, released as mcptool v0.1.2, before the first server. The floor stays v0.1.1 (ADR-031 §3: not a fix every consumer must have).
- *(Added 2026-11-28: a hole found by asn-lookup's migration.)* **`tooltest.OpenWith`**, detailed design §6 changed, released as v0.1.3; the floor stays v0.1.1.
- *(Added 2026-11-29: a hole found migrating web-fetch.)* **`Tool.Annotations`**, taken out of the RFP's out-of-scope list, detailed design §2.2 changed, released as v0.1.6 (the owner's decision). The floor stays v0.1.1; only a repository that sends annotations requires v0.1.6. In the same version, `mcpsnap` records and compares `tools/list`'s `title`, `outputSchema` and `annotations` too (up to v0.1.5 it did not); §5's comparison is taken, before and after, with `mcpsnap` v0.1.6 or later.

## 9. Outside this policy (each its own work)

- check-org's checks of mcptool's floor and of "no `ToolServer` built outside mcptool", and removing ADR-030 §6's named relay lines (the plan's stage 5; the organization repository's work).
- The two relays moving onto `Tracker.IsEraProbe` (each relay's own work; the plan's stage 4).
- Revising knowledge's "a new Go MCP server transplants a proven skeleton" (stage 5).
- Writing mcptool's floor into organization ADR-031 §3's table (the organization repository's work, after the first server's release).
- After image-forge releases, image-forge-gui's `CLI_VERSION` update and release (image-forge-gui's work; check-org's check 16 holds it).
