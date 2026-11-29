# mcptool 参照マニュアル

> Version: 0.1.0

英語版（`docs/en/reference.md`）と同じ内容です。名前の裏にある規則は [詳細設計](design.ja.md) にあります。

## 概要

`github.com/nlink-jp/mcptool` は、nlink-jp の MCP サーバーのツールの作法（組織 ADR-031）です。`github.com/nlink-jp/mcp` の `server.ToolServer` の上に載り、作業ディレクトリには `github.com/nlink-jp/pathguard` を使います。`go 1.23`、依存は標準ライブラリとこの 2 つだけです。

```
go get github.com/nlink-jp/mcptool
```

## Package `github.com/nlink-jp/mcptool`

### `type Info`

`Name`・`Version`・`Instructions`（空なら出しません）。

### `type Options`

`Workers`（1）、`QueueDepth`（256）、`ShutdownGrace`（5s。後片づけに上限を持つサーバーはそれ以上に）、`Logger`（nil なら stderr へ Warn 以上）、`LogCalls`（呼び出しごとに、ツールの名前・時間・結果の大きさを Debug で出します。中身は出しません）。

### `type Server`

MCP のツールのサーバー。nlink-jp/mcp の `ToolServer` に作法を載せたものです。

### `New(info Info, opts Options) (*Server, error)`

サーバーを作ります。

### `(*Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error`

`in` が終わる、`ctx` が取り消される、書き込みが失敗する、のどれかまで答えます。1 つのサーバーは 1 回だけ動かせます。ふつうのプログラムは `serve.Run` を呼びます。

### `(*Server) Tools() []Tool`

登録したツールを、登録順に返します。

### `type Tool`

`Name`・`Description`・`InputSchema`（手で書きます）と、任意の `Annotations`（v0.1.6 から）。`Annotations` は JSON のオブジェクトで、そのまま `tools/list` の `annotations` になります（`readOnlyHint` など。中身は確かめません）。

### `Add[A any](s *Server, t Tool, h func(ctx context.Context, args A) (any, error)) error`

引数を構造体 `A` に読んでから `h` を呼ぶツールを登録します。登録は次のものを断ります。`A` と、引数が持ちうる入れ子のすべての構造体の型に当てます。タグの無い埋め込みの構造体は、欄を上に持ち上げます。
- オブジェクトで `type: "object"`・`additionalProperties: false` でないスキーマ
- property でない `required` の名前
- 欄の無い property、property の無い欄
- json の名前の無い欄、同じ名前の 2 つの欄

呼び出しでは、次の順で最初に見つけた問題を答えにします。

1. 未知の名前（バイトで一致させる）— `invalid_arguments`
2. 無い、または `null` の必須の引数 — `missing_argument`
3. そのあと引数ごとに（辞書順）、入れ子の未知の名前（配列・スライス・マップの値・ポインタの中の構造体。`json.RawMessage`・`any`・自分で読む型の中は見ません。マップのキーは `*` と書きます）、続けて型の誤り — どちらも `invalid_arguments`。型は引数のスキーマの `type` で言います（`argument "n" must be a number`）

`details.argument` に引数の名前が入ります（64 バイトまで、制御文字は置き換え）。名前は辞書順に見ます。空文字・範囲・形式の検査は、ハンドラに残ります。

### `AddNoArgs(s *Server, t Tool, h func(ctx context.Context) (any, error)) error`

引数の無いツールを登録します。スキーマは property を宣言しません。引数の名前は、どれも断ります。

### `AddRaw(s *Server, t Tool, h func(ctx context.Context, args json.RawMessage) (any, error)) error`

引数を読まずに渡すツールを登録します。スキーマの検査は `Add` と同じです。

### `type Error`

構造化されたツールのエラー。`isError` の結果の text block 1 つに、この JSON を入れて答えます。`code`・`message`・`details`（空なら省く）・`retryable`（真のときだけ出す）。

### `NewError(code, message string) *Error`、`Errorf(code, format string, args ...any) *Error`

作ります。

### `(*Error) Error() string`

`code: message`、文言が無ければコードだけ。

### `(*Error) Is(target error) bool`

同じコードの `*Error` なら真。

### `(*Error) With(key string, value any) *Error`、`(*Error) WithDetails(d map[string]any) *Error`、`(*Error) AsRetryable() *Error`

details を 1 つ足した写し、details を入れ替えた写し、再試行してよい印をつけた写しを返します。

### `CodeInvalidArguments`、`CodeMissingArgument`、`CodeInternal`

`invalid_arguments`（未知の名前・型の誤り・ハンドラ自身の引数の検査）・`missing_argument`（必須の引数。「どちらか 1 つ」の欠けは `details.one_of` つき）・`internal_error`。ハンドラが返したふつうの Go の error と、書き出せない結果は `internal_error` になります。

### `type Content`

`Text`・`Blocks`・`Image` が返すもの。block をそのまま答えます。

### `type Block`

`Type`・`Text`・`Data`・`MimeType`。

### `Text(s string) Content`、`Blocks(b ...Block) Content`、`Image(data []byte, mime string) Content`

text block 1 つ（`get_usage` の説明書）、block を順に、image block 1 つ（base64）。ハンドラが返すそれ以外の値は、JSON の text block 1 つ（1 行、HTML の文字はそのまま）になります。

### `Meta(ctx context.Context) map[string]json.RawMessage`

その呼び出しの `_meta`。呼び出しの外では nil。

## Package `github.com/nlink-jp/mcptool/workdir`

### `type Resolver`

pathguard の `workdir.Resolver` に、呼び出しの `_meta` と `mcptool.Error` の拒否（同じコード・文言・details）を足したもの。

### `New(o pgwd.Options) Resolver`

`pgwd` は `github.com/nlink-jp/pathguard/workdir`。サーバーが守る階層と、1 文の説明を渡します。

### `(Resolver) Resolve(ctx context.Context, arg string) (string, error)`

確かめた作業ディレクトリ。`work_dir` の引数、無ければランタイムの `_meta` の示し。

### `(Resolver) Validate(dir string) (string, error)`、`(Resolver) CheckBeneath(dir string) error`

pathguard の検査。拒否は `mcptool.Error` です。

### `(Resolver) LocalPath(raw, resolved string) (reason, why string)`、`(Resolver) OutboundPath(raw, resolved string) (reason, why string)`

pathguard の答えをそのまま返します。空の 2 つなら可。

### `Where(p string) string`

`p` のある場所、またはあるはずの場所。リンクをすべてたどり、壊れたリンクはその行き先、残りはつなげます（pathguard の walk の終わり）。pathguard が置けなければ `p`。

### `Sensitive(paths ...string) string`

この機械で読み書きしてよいかの、pathguard の判定。理由か `""` を返します。すべての綴り（渡されたまま、と解決した形）を渡します。

### `MetaKey`、`CodeRequired`、`CodeInvalid`、`CodeNotFound`、`CodeNotWritable`、`CodeDenied`

`jp.nlink/work_dir` と `work_dir_*` のコード（pathguard の綴り）。

## Package `github.com/nlink-jp/mcptool/serve`

### `Run(ctx context.Context, s *mcptool.Server, o Options) error`

stdin の終わり・SIGINT か SIGTERM・書き込みの失敗のどれかまで答えます。そのあと `Background` を順にすべて止め、合わせて `DrainTimeout` のうちに待ち、すべて止まったかを `AfterDrain` に渡します。信号は `Serve` が戻ったときに手放すので、待ちの間の 2 回目の Ctrl+C はプロセスを終わらせます。`Serve` の戻り値を返します。

### `type Options`

`Stdin`（nil なら os.Stdin）、`Stdout`（nil なら os.Stdout。`GuardStdout` の戻りを渡す）、`Background`、`DrainTimeout`（合わせて 30s）、`AfterDrain`、`Logger`。

### `type Background`

`Stop()`（取り消す。何度でも可）と `Wait(timeout) bool`。`job.Manager` はこれを満たします。

### `GuardStdout() (*os.File, error)`

unix では、fd 1 を複製し（close-on-exec）、複製を MCP の通信のために返し、fd 1 を stderr に向けます。組み込んだ C のライブラリが書いたものは stderr に行きます。ライブラリが初めて書くより前に、1 回だけ呼びます。unix の外では `os.Stdout` を返します。

### `NotifyContext`

`signal.NotifyContext`。`Run` が求める信号を試験で確かめられるよう、変数にしています。

## Package `github.com/nlink-jp/mcptool/job`

### `type Manager`

`check_job` のジョブを走らせ、覚えます。進み具合の型 `P` はサーバーごとに決めます。

### `New[P any](o Options) *Manager[P]`

走り手を起こします。

### `type Options`

`Runners`（1）、`Unbounded`（待ち行列を持たず、すぐ走らせる）、`MaxLive`（待ち＋走っている数の上限、128）、`KeepFinished`（32）、`Logger`（panic のスタックを出す先）。

### `type Work`

`func(ctx, report func(P)) (any, error)`。取り消しを見た仕事は error を返します。`report` は並行に呼んでよく、渡した `P` は後で変えません。

### `(*Manager[P]) Submit(label string, initial P, w Work[P]) (string, error)`

ジョブを待ち行列に入れ（`Unbounded` ならすぐ走らせ）、id（`job_` と 16 桁の 16 進）を返します。待たせません。`MaxLive` を超えれば `ErrTooMany`、`Stop` の後は `ErrStopped`。

### `(*Manager[P]) Get(id string) (Snapshot[P], bool)`

記録の写し。最後に報告された進み具合を持ちます。

### `(*Manager[P]) Stop()`

走っているジョブを取り消し、待っていたものを「始まる前に取り消された」で確定させ、以後の投入を断ります。

### `(*Manager[P]) Wait(timeout time.Duration) bool`

待ち・走っているジョブが無くなるまで待ちます。

### `type Snapshot`

`ID`・`Label`・`State`・`Progress`・`Result`・`Err`・`CancelledBeforeStart`・`QueuedAt`・`StartedAt`・`FinishedAt`。各サーバーは、ここから `check_job` の答えを組み立てます。

### `type State`

`Queued`・`Running`・`Done`・`Failed`・`Cancelled`（`queued`・`running`・`done`・`failed`・`cancelled`）。取り消しの後に返した error は `Cancelled`、そのときでも nil なら `Done`、panic は `Failed`。

### `ErrTooMany`、`ErrStopped`

上限に達したとき、`Stop` の後に `Submit` が返すもの。

## Package `github.com/nlink-jp/mcptool/tooltest`

### `type NewServer`

`func(t testing.TB) *mcptool.Server`。呼ぶたびに新しいサーバーを作ります。

### `Open(t testing.TB, newServer NewServer) *client.Client`

新しいサーバーを io.Pipe の上で動かし、nlink-jp/mcp の両対応のクライアントで開きます。後始末で入力を閉じ、サーバーを待ちます。

### `OpenWith(t testing.TB, newServer NewServer, opts client.Options) *client.Client`

クライアントの選択肢つきの `Open`。取り消しの試験では `CancelNotice` を渡し、ctx が終わった呼び出しに `notifications/cancelled` を送らせます。

### `Call(t testing.TB, c *client.Client, name, args string) *client.ToolResult`

生の JSON の引数でツールを呼びます。

### `ToolError(r *client.ToolResult) (*mcptool.Error, bool)`

`isError` の結果の構造化されたエラーを読みます。

### `ProbeMatrix(t *testing.T, newServer NewServer)`

探り 3 種（旧方式だけ・両対応・新方式だけ）を、それぞれ新しいサーバーに当てます。期待する時代で開き、違反も警告も無いこと。

### `type Contract`

`PathTools`（`work_dir` を必須にすべきツール）と `Retired`（スキーマと説明に出てはならない綴り。nil なら `workspace_root`・`workspaceRoot`・`workspace_dir`）。

### `SchemaContract(t testing.TB, s *mcptool.Server, c Contract)`

契約を確かめます。閉じたスキーマは登録の時点で確かめ済みです。
