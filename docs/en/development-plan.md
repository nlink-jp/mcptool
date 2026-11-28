# Development plan: mcptool

> Date: 2026-11-28
> Status: Approved (2026-11-28)
> Parent documents: [mcptool-rfp.md](mcptool-rfp.md), [architecture.md](architecture.md), [design.md](design.md)

The Japanese version (`docs/ja/development-plan.ja.md`) is the source; this is its translation. Each phase starts only when the previous one's completion criteria hold. Every phase puts its tests in the same commit and passes `make test` (`-race`) before each commit.

## Phase 1: Design (including this document)

- The RFP, architecture, detailed design and development plan, in both languages.
- One independent pass (read-only, against the RFP and ADR-031; it stops after one pass and one over the fix diff).
- Approval.
- **Done when**: approved, and the four documents committed under `docs/{ja,en}/`.

## Phase 2: Core

1. Scaffold (CONVENTIONS Phase 2):
   - `go.mod` requiring only nlink-jp/mcp and nlink-jp/pathguard;
   - a Makefile with build, test, vet, vuln and clean;
   - README, AGENTS, CLAUDE, CHANGELOG, LICENSE.
2. `internal/jsonw` and the architecture test (design §1).
3. The root `mcptool`:
   - `Server`, `Tool` and the registration checks (§2.2);
   - argument decoding (§2.3);
   - `Error` (§2.4);
   - results (§2.5);
   - the context (§2.6).
4. `mcptool/workdir` (§3).
5. `mcptool/serve` (§4), the stdout guard included.
6. `mcptool/tooltest` (§6).

**Done when**:
- every row of design §9's table except the job (§5) rows is a test that failed before the fix;
- `make test` passes.

## Phase 3: Features

1. `mcptool/job` (§5); every job row of design §9's table becomes a test.
2. `cmd/mcpsnap` (§7): no difference between two records of the same binary, a difference for a stand-in.
3. The starting point (§8) and its use in the README, both languages.

**Done when**: all of design §9's table is tests, and the example server passes the three probes.

## Phase 4: Release

1. The reference manual (`docs/{ja,en}/reference`), with a test that every exported name is in it (as in nlink-jp/mcp).
2. One independent pass before the release, and one more over the fix diff.
3. Release v0.1.0:
   - following CONVENTIONS (a library: no assets);
   - update lib-series and run check-org;
   - the repository is created and added to the umbrella by the `_wip` steps (push, then add as a submodule).

**Done when**: v0.1.0 is published, lib-series updated and check-org passing.

## Not in this plan (dependencies)

Each server's migration is its own repository's work (ADR-025). The migration policy (ADR-031 §5) is written after Phase 4 as this module's `docs/{ja,en}/migration`.
