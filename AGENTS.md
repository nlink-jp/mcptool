# AGENTS.md — mcptool

## What this is

`github.com/nlink-jp/mcptool` is the organization's MCP **tool conventions**
in one module (organization ADR-031): what every in-house MCP server repeats
on top of the protocol — argument decoding (declared names, exact case,
refused by name), structured tool errors, results, `_meta` and the
`work_dir` adapter over nlink-jp/pathguard, serving with a stdout guard and a
shutdown phase that drains background work, the `check_job` job manager, and
test helpers. The protocol itself is nlink-jp/mcp's; judging places is
nlink-jp/pathguard's.

Approved design: `docs/{ja,en}/` (RFP, architecture, design, development
plan). Japanese is the source.

## Build and test

```bash
make build   # go build ./... (cmd/mcpsnap to dist/ from Phase 3)
make test    # go test -race ./...
make vet
make vuln    # govulncheck
```

## Structure

```
mcptool/
├── (root)        # Server, Add / AddNoArgs / AddRaw, argument decoding, Error, results, Meta (design §2)
├── internal/jsonw/ # the one encoder: json.Marshal without HTML escaping (design §1)
├── workdir/      # pathguard's Resolver with the call's _meta, refusals as mcptool.Error (§3)
├── serve/        # Run: stdio, signals, the shutdown phase; GuardStdout (§4)
├── job/          # the check_job job manager (§5)
├── tooltest/     # client over a pipe, the three probes, the schema contract (§6)
├── cmd/mcpsnap/  # before/after comparison of a real binary (§7)
└── docs/{en,ja}/ # RFP, architecture, design, development plan
```

## Gotchas

- **The design is the contract.** A change of behaviour starts in
  `docs/ja/design.ja.md` (both languages) and its approval (ADR-029 §3).
- **Write JSON with `internal/jsonw.Marshal`.** `json.Marshal` escapes `<` `>`
  `&` even inside a `json.RawMessage` (design §1).
- **A server is served once** (nlink-jp/mcp's `Serve`): test helpers take a
  function that builds a fresh server (design §6).
- **Versions are floors** (ADR-031 §3): require nlink-jp/mcp and pathguard at
  or above theirs; this module's floor is set when the first server moves.
