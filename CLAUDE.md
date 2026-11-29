# CLAUDE.md — mcptool

Organization rules: https://github.com/nlink-jp/.github/blob/main/CONVENTIONS.md
Read AGENTS.md first, then the approved design: `docs/ja/mcptool-rfp.ja.md`,
`docs/ja/architecture.ja.md`, `docs/ja/design.ja.md`,
`docs/ja/development-plan.ja.md` (Japanese is the source; `docs/en/` mirrors it).

## Non-negotiable rules

- **The design comes first.** Implementation follows `docs/ja/design.ja.md`.
  A change of behaviour, name or bound is made in the design documents (both
  languages) and approved before the code changes (ADR-029 §3).
- **Dependencies: the standard library, nlink-jp/mcp and nlink-jp/pathguard
  only** (organization ADR-031 §1), `go 1.23`. No other `require` line, not
  even for tests.
- **Only ADR-031 §1.** What the 32 servers repeat on top of the protocol, and
  nothing they do not do: no structuredContent, response budgets, tasks,
  tools or error-code lists. Tool annotations are only passed through,
  unchecked (design §2.2 item 6: web-fetch sends them).
- **Write JSON with `internal/jsonw.Marshal`**, never `json.Marshal`: it keeps
  HTML characters (design §1).
- **Never panic on input**; put only argument names into messages (64 bytes,
  design §1); never log argument or result content.
- **Tests with every change**, in the same commit; `make test` (race) before
  every commit. Docs in sync: README.md and README.ja.md together.
- **Small, typed commits.**
