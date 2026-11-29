# mcptool

[English](README.md)

nlink-jp の MCP サーバーのツールの作法を、1 つの Go モジュールにまとめたもの（組織 ADR-031）。プロトコルは [nlink-jp/mcp](https://github.com/nlink-jp/mcp)、場所の判定は [nlink-jp/pathguard](https://github.com/nlink-jp/pathguard) が受け持つ。依存は標準ライブラリとこの 2 つだけ、`go 1.23`。

| パッケージ | 持つもの |
|---|---|
| `mcptool` | `Server`。引数の Go の型つきのツールの登録（`Add`・`AddNoArgs`・`AddRaw`。任意の annotations はそのまま渡す）。ハンドラの前の引数の読み取り。`Error`。結果（`Text`・`Blocks`・`Image`）。呼び出しの `_meta`（`Meta`） |
| `mcptool/workdir` | pathguard の上の `work_dir` の取り次ぎ。拒否は `mcptool.Error` |
| `mcptool/serve` | `Run`: stdio・SIGINT/SIGTERM・`Serve` の後の裏の仕事の停止。`GuardStdout` |
| `mcptool/job` | `check_job` のジョブの管理 |
| `mcptool/tooltest` | 試験の道具: 管の上のクライアント、探り 3 種、スキーマの契約 |
| `cmd/mcpsnap` | サーバーがクライアントに見せるものを記録し、2 つの記録を比べる（`go run`） |

## サーバー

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

- **スキーマと Go の型は一致させる。** 登録は、次のものを断る。閉じていないスキーマ（`additionalProperties: false` が無い）、欄の無い property、property の無い欄、json の名前の無い欄。
- **引数はハンドラの前に読む。** 名前はバイトで一致させる（入れ子も）。未知の名前と型の誤りは `invalid_arguments`、必須の欠けは `missing_argument` で、`details.argument` に名前を入れる。文言は引数の名前とスキーマの型で言い、Go の型は出さない。必須の `work_dir` が無くても、ここでは断らない。`workdir.Resolve` が呼び出しの `_meta`（`jp.nlink/work_dir`）から読み、どちらも無ければ `work_dir_required` を返す（組織 ADR-021 §2・§4）。そのため、`work_dir` を取るハンドラは、作業ディレクトリを `Resolve(ctx, a.WorkDir)` だけから得る。欄を直に使わない。
- **結果。** 値は JSON の text block 1 つ（1 行、HTML の文字はそのまま）。`Text`・`Blocks`・`Image` はそのまま返す。`*mcptool.Error` は構造化されたツールのエラー `{code, message, details[, retryable]}` になり、ほかの error は `internal_error` になる。

## 長い仕事

```go
jobs := job.New[progress](job.Options{Runners: 1})
id, err := jobs.Submit("transcribe", progress{}, func(ctx context.Context, report func(progress)) (any, error) {
	// ... ctx が取り消されたら ctx.Err() を返す
})
snap, ok := jobs.Get(id) // check_job の答えは snap から組み立てる
err = serve.Run(ctx, s, serve.Options{
	Background: []serve.Background{jobs},
	AfterDrain: func(drained bool) { if drained { engine.Close() } },
})
```

状態は `queued`・`running`・`done`・`failed`・`cancelled`。ジョブの中の panic はそのジョブの失敗になる。`MaxLive`（128）を超えた投入は、すぐに断る。

## 試験

```go
tooltest.ProbeMatrix(t, newServer) // 旧方式だけ・両対応・新方式だけのクライアント
c := tooltest.Open(t, newServer)
c2 := tooltest.OpenWith(t, newServer, client.Options{CancelNotice: true}) // 取り消しの試験に
res := tooltest.Call(t, c, "echo", `{"text":"hi"}`)
e, isErr := tooltest.ToolError(res)
tooltest.SchemaContract(t, s, tooltest.Contract{PathTools: []string{"render"}})
```

`newServer` は呼ぶたびに新しいサーバーを作る。1 つのサーバーは 1 回しか動かせない。

## 移行の突き合わせ

```bash
go run github.com/nlink-jp/mcptool/cmd/mcpsnap record -call echo -- ./old-binary mcp > before.json
go run github.com/nlink-jp/mcptool/cmd/mcpsnap record -call echo -- ./dist/new-binary mcp > after.json
go run github.com/nlink-jp/mcptool/cmd/mcpsnap diff before.json after.json
```

送るのは、ツールが断るはずの呼び出しだけで、送る先は `-call` で名指ししたツールだけである。既定は未知の名前と型の誤りで、引数無しの呼び出しは `-probes unknown,type,empty` で明示したときだけ送る。版を名指しし（`…/cmd/mcpsnap@v0.1.3`）、資格情報から切り離して走らせる（`docs/ja/migration.ja.md` §5）。

## 設計

`docs/ja/`（RFP・アーキテクチャ・詳細設計・開発計画。日本語が正本）。英語版は `docs/en/`。

## ライセンス

MIT
