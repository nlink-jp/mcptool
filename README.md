# mcptool

[日本語](README.ja.md)

The nlink-jp MCP servers' tool conventions in one Go module (organization
ADR-031). The protocol is [nlink-jp/mcp](https://github.com/nlink-jp/mcp)'s;
judging places is [nlink-jp/pathguard](https://github.com/nlink-jp/pathguard)'s.
Standard library and those two only, `go 1.23`.

| Package | Holds |
|---|---|
| `mcptool` | `Server`; tools registered with a Go type for their arguments (`Add`, `AddNoArgs`, `AddRaw`), with optional annotations passed through; argument decoding before the handler runs; `Error`; results (`Text`, `Blocks`, `Image`); the call's `_meta` (`Meta`) |
| `mcptool/workdir` | the `work_dir` adapter over pathguard, refusals as `mcptool.Error` |
| `mcptool/serve` | `Run`: stdio, SIGINT/SIGTERM, and stopping background work after `Serve`; `GuardStdout` |
| `mcptool/job` | the `check_job` job manager |
| `mcptool/tooltest` | test helpers: a client over a pipe, the three probe clients, the schema contract |
| `cmd/mcpsnap` | records what a server shows its clients and compares two records (`go run`) |

## A server

```go
type echoInput struct {
	Text string `json:"text"`
}

s, err := mcptool.New(mcptool.Info{Name: "echo", Version: version}, mcptool.Options{})
err = mcptool.Add(s, mcptool.Tool{Name: "echo", Description: "Return the text.", InputSchema: json.RawMessage(`{
  "type": "object", "additionalProperties": false, "required": ["text"],
  "properties": {"text": {"type": "string"}}}`)},
	func(ctx context.Context, in echoInput) (any, error) {
		return mcptool.Text(in.Text), nil
	})
err = serve.Run(context.Background(), s, serve.Options{})
```

- **The schema and the Go type must agree.** Registration refuses a schema
  that is not closed (`additionalProperties: false`), a property without a
  field, a field without a property, and a field without a json name.
- **Arguments are decoded before the handler runs.** Names match byte for
  byte (nested ones too). An unknown name or a wrong type is
  `invalid_arguments`, a missing required argument `missing_argument`, with
  the name in `details.argument`; messages name the argument and the schema's
  type, never a Go type. A required `work_dir` left out is never refused here:
  `workdir.Resolve` reads it from the call's `_meta` (`jp.nlink/work_dir`), and
  answers `work_dir_required` with neither (organization ADR-021 §2, §4). So a
  handler taking `work_dir` gets the directory only from
  `Resolve(ctx, a.WorkDir)`, never from the field itself.
- **Results.** A value becomes one JSON text block (one line, HTML characters
  kept); `Text`, `Blocks` and `Image` go out as given. An `*mcptool.Error` is
  the structured tool error `{code, message, details[, retryable]}`; any other
  error is `internal_error`.

## Long work

```go
jobs := job.New[progress](job.Options{Runners: 1})
id, err := jobs.Submit("transcribe", progress{}, func(ctx context.Context, report func(progress)) (any, error) {
	// ... return ctx.Err() if ctx is cancelled
})
snap, ok := jobs.Get(id) // build check_job's answer from snap
err = serve.Run(ctx, s, serve.Options{
	Background: []serve.Background{jobs},
	AfterDrain: func(drained bool) { if drained { engine.Close() } },
})
```

States are `queued`, `running`, `done`, `failed` and `cancelled`; a panic in a
job is its failure; beyond `MaxLive` (128) a submit is refused at once.

## Tests

```go
tooltest.ProbeMatrix(t, newServer) // legacy-only, dual and modern-only clients
c := tooltest.Open(t, newServer)
c2 := tooltest.OpenWith(t, newServer, client.Options{CancelNotice: true}) // for cancellation tests
res := tooltest.Call(t, c, "echo", `{"text":"hi"}`)
e, isErr := tooltest.ToolError(res)
tooltest.SchemaContract(t, s, tooltest.Contract{PathTools: []string{"render"}})
```

`newServer` builds a fresh server each call: a server is served once.

## Comparing a migration

```bash
go run github.com/nlink-jp/mcptool/cmd/mcpsnap record -call echo -- ./old-binary mcp > before.json
go run github.com/nlink-jp/mcptool/cmd/mcpsnap record -call echo -- ./dist/new-binary mcp > after.json
go run github.com/nlink-jp/mcptool/cmd/mcpsnap diff before.json after.json
```

It sends only calls a tool must refuse, and only to the tools named with
`-call`: by default an unknown argument and a wrong type; a call without
arguments only with `-probes unknown,type,empty`. Run it by version
(`…/cmd/mcpsnap@v0.1.3`), cut off from credentials (see
`docs/en/migration.md` §5).

## Design

`docs/en/` (RFP, architecture, design, development plan); the Japanese
documents in `docs/ja/` are the source.

## License

MIT
