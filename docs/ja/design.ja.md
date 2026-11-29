# 詳細設計: mcptool

> Date: 2026-11-28
> Status: 承認済み（2026-11-28）
> 上位文書: [architecture.ja.md](architecture.ja.md)、[mcptool-rfp.ja.md](mcptool-rfp.ja.md)、組織 ADR-031
> 依存: nlink-jp/mcp v0.4.0 以上（`server`・`client`・`probe`）、nlink-jp/pathguard v0.3.1 以上（`workdir`）

名前は設計上の名前である。実装で変えるなら、この文書を先に直す（ADR-029 §3）。`go 1.23`、標準ライブラリと上の 2 つだけを使う。

## 1. 共通の取り決め

- **書き出し**: JSON は、HTML の文字（`<`・`>`・`&`）を逃がさず、1 行で書く（nlink-jp/mcp の design §1 と同じ）。内部のエンコーダ `internal/jsonw` を 1 つだけ使う。アーキテクチャの試験で、ほかの書き方を構文木から拒む。
- **相手の値を文言に入れるとき**: 入れてよいのは引数の名前（入れ子の欄の名前を含む）だけである。64 バイトまでで、文字の途中では切らない。制御文字は `?` に置き換える。`details.argument` と `details.one_of` の名前にも同じ形で入れる。引数の値は入れない。
- **ログ**: 引数と結果の中身は出さない。出すのは、ツールの名前・かかった時間・大きさ・誤りのコードだけである。
- **panic**: 入力によって panic しない。ハンドラの panic は nlink-jp/mcp が -32603 にする。ジョブの panic は §5 で拾う。

## 2. ルートパッケージ `mcptool`

### 2.1 サーバー

```go
type Info struct {
    Name, Version string
    Instructions  string // 空なら出さない
}
type Options struct {
    Workers       int           // 既定 1（nlink-jp/mcp と同じ）
    QueueDepth    int           // 既定 256
    ShutdownGrace time.Duration // 既定 5s。後片づけに上限を持つサーバーはそれ以上にする
    Logger        *slog.Logger  // nil なら stderr へ Warn 以上
    LogCalls      bool          // 呼び出しごとに、名前・時間・大きさを Debug で出す（ask-* が使う）
}
func New(info Info, opts Options) (*Server, error)
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error // nlink-jp/mcp の ToolServer.Serve
func (s *Server) Tools() []Tool                                                  // 登録順の写し
```

`New` は `server.New(server.Info{…}, server.Options{…})` を作って持つ。`Serve` はそれに渡すだけである。

### 2.2 ツールの登録

```go
type Tool struct {
    Name, Description string
    InputSchema       json.RawMessage // 各リポが手で書く
    Annotations       json.RawMessage // 任意。そのまま nlink-jp/mcp に渡す（v0.1.6）
}
func Add[A any](s *Server, t Tool, h func(ctx context.Context, args A) (any, error)) error
func AddNoArgs(s *Server, t Tool, h func(ctx context.Context) (any, error)) error
func AddRaw(s *Server, t Tool, h func(ctx context.Context, args json.RawMessage) (any, error)) error
```

**登録の検査**: どれかに当たれば error を返し、登録しない。`Serve` の後でも error を返す。

1. `InputSchema` が JSON のオブジェクトで、`type` が `"object"`、`additionalProperties` が `false`。
2. `required` はあれば文字列の配列で、名前はすべて `properties` にある。
3. `Add` の `A` は構造体の型である。その欄の json の名前の集合が、`properties` の名前の集合と等しい。
   - RFP (a) が求めるのは「Go の型にあってスキーマに無い名前」を拒むことである。ここではその逆も拒む。スキーマにあって Go の型に無い名前は、受け付けたのに黙って捨てられる引数になるからである（knowledge「無視される引数はツールに宣言しない」）。
   - 欄の決まり:
     - 公開の欄は、json の名前を明示する（`json:"name"` または `json:"name,omitempty"`）。明示していない欄があれば誤り。
     - `json:"-"` の欄は数えない。
     - タグの無い埋め込みの構造体は、その欄を上に持ち上げる。asn・cert・vpn の写しは、ここで欄を落としていた。公開していない構造体へのポインタの埋め込みは、設定できない（encoding/json も断る）ので、誤りにする。
   - 同じ名前の欄が 2 つあれば誤り。
   - この欄の決まりは、引数の中に現れる入れ子の構造体の型（配列・スライスの要素、マップの値、ポインタの先を含む）にも、登録の時点で当てる。自分を含む型（`[]Node` など）は、一度見た型を覚えて循環を止める。ポインタだけで自分を指す型（`type P *P`）は誤りにする。スライス・配列・マップを挟む自分を含む型（`type S []S`）は、データの深さで終わるので受け付ける。マップを持ちうる型には、自分で読む型（`json.RawMessage` と `any` を除く）も数える。
4. `AddNoArgs` のスキーマは `properties` を持たないか、空である。
5. ツールの名前の検査（文字の種類・長さ・重複）は、nlink-jp/mcp の `AddTool` が行う。
6. *（2026-11-29 足す。web-fetch の移行で見つけた RFP の前提の誤り。v0.1.6）* `Annotations` は、あれば nlink-jp/mcp の `AddTool` にそのまま渡し、`tools/list` の `annotations` になる（中身とキーの順は登録したとおり。空白は `InputSchema` と同じく詰められる）。JSON のオブジェクトであることは `AddTool` が確かめる（そうでなければ登録の誤り）。中身（`readOnlyHint` などの名前と値）は、このモジュールも nlink-jp/mcp も確かめない。仕様が任意の手がかりとしているもので、正しさは各リポが試験で押さえる。`Tools()` は登録したとおりの `Annotations` を返す。

### 2.3 引数の読み取り（`Add`）

nlink-jp/mcp から届く `req.Arguments` は、いつも JSON のオブジェクトである（無ければ `{}`）。次の順で読み、最初に見つけた 1 つで断る。名前は辞書順に見る。

1. オブジェクトを `map[string]json.RawMessage` に読む。キーが重なれば、最後のものが残る（受け入れた残余。nlink-jp/mcp の design §5.5 と同じ）。
2. **未知の名前**: `properties` に無い名前があれば断る。名前の数が多くても、最初の 1 つ（辞書順）だけを言う。
   - `invalid_arguments`、文言は `unknown argument "<名前>"`、`details.argument` は名前。
   - 大文字小文字の違う名前も未知である。照合はバイトの一致で行う。
3. **必須の欠け**: `required` の名前が無ければ断る。値が `null` のときも欠けとみなす。
   - `missing_argument`、文言は `missing required argument "<名前>"`、`details.argument` は名前。
   - *（2026-11-28 足す。data-toolbox の移行で見つけた穴。v0.1.5 で改める）* **例外は `work_dir` だけ。** `work_dir` が無い（`null` も）呼び出しを、ここでは断らない。組織 ADR-021 の契約を守るためである。読む順は §2 のとおり引数 → `_meta` で、どちらも無ければ §4 のとおり `work_dir_required`（サーバーの一文つき）になる。`work_dir` はスキーマで必須のまま残す（§3、スキーマを確かめるクライアントのため）。欄はゼロのまま渡り、`workdir.Resolve` が `_meta` を読み、無ければ `work_dir_required` を返す。
     - v0.1.4 は、`_meta` があるときだけ例外にしていた。`_meta` も無い呼び出しを `missing_argument` で断り、`work_dir_required` にならなかった（data-toolbox の e2e で見つけた）。
4. **型**: 名前ごとに、その欄へ `json.Decoder`（`DisallowUnknownFields`）で読む。
   - 型の検査は Go の型で行う。スキーマで値を検査すること（JSON Schema の検証器）はしない。写しに無い新しい機能だからである。
   - **入れ子の名前もバイトの一致で照らす。** encoding/json は、入れ子の構造体の欄を大文字小文字を区別せずに当てる。そのため、読む前に値を JSON の木として歩き、構造体の欄に当たるオブジェクトのキーを、その型の json の名前と照らす。
     - 配列・スライスの要素、マップの値の中の構造体もたどる。ポインタは何段でも外して、指す先をたどる。
     - マップのキーそのものは自由な名前なので照らさない。文言の道にも入れず、`*` と書く（§1。2026-11-28 のリリース前の検証で直した）。
     - 次の型で照らすのを止め、そこから下はその型に任せる: `json.Unmarshaler` または `encoding.TextUnmarshaler` を実装する型（そのポインタを含む。`json.RawMessage` はここに入る）、`interface{}`（`any`）の欄。
     - 違えば `invalid_arguments`、文言は `argument "<名前>": unknown field "<道>"`。
   - 道は、引数の中の名前と配列の添字を `.` でつないだもの（引数 `items` の中なら `1.label`）。マップのキーは `*`。型の誤りの道は encoding/json が出す形をそのまま使うので、ツールチェーンによって添字が入らないことがある（jsonv2 で組まれた Go 1.27 の既定では入る）。ただし、マップを持ちうる引数では、その道にキーが入りうるので道を出さず、`argument "<名前>": a nested value must be <型>` と言う。
   - 入れ子の深さは encoding/json の上限（10000）に任せる。1 行の上限は nlink-jp/mcp の 16 MiB である。
   - 任意の引数の値が `null` なら、読まずに欄をゼロのままにする。
   - 誤りは、`invalid_arguments`、`details.argument` に名前を入れる。文言は次の形にする。

| encoding/json の誤り | 文言 |
|---|---|
| `*json.UnmarshalTypeError` | `argument "<名前>" must be <型>`。入れ子なら `argument "<名前>": <道>.<欄> must be <型>` |
| 未知の欄（入れ子の構造体） | `argument "<名前>": unknown field "<道>"` |
| それ以外 | `argument "<名前>" is not valid JSON for its type` |

`<型>` は、その引数のスキーマの `type` から作る。
- `string` → `a string`、`integer` → `an integer`、`number` → `a number`、`boolean` → `a boolean`、`array` → `an array`、`object` → `an object`
- 配列なら `one of …`
- `type` が無ければ `a valid value`
- 入れ子の道の先の型は、行き先の Go の種類を同じ言葉に移して言う。

Go の型の名前は出さない。

**ハンドラに残すもの**: 必須の判定は「無い」か「null」だけである。空文字・範囲・形式の検査（例: splunk の空の `spl`、whois の空の `query`）は、各リポのハンドラに残す。移行でこれを消さない。

`AddNoArgs` は、引数に名前が 1 つでもあれば、2 の規則で断る。`AddRaw` は読まずに渡すが、登録の検査（§2.2 の 1・2）は同じである。

### 2.4 エラー

```go
type Error struct {
    Code      string         `json:"code"`
    Message   string         `json:"message"`
    Details   map[string]any `json:"details,omitempty"`
    Retryable bool           `json:"retryable,omitempty"`
}
const (
    CodeInvalidArguments = "invalid_arguments"
    CodeMissingArgument  = "missing_argument"
    CodeInternal         = "internal_error"
)
func NewError(code, message string) *Error
func Errorf(code, format string, args ...any) *Error
func (e *Error) Error() string                     // "code: message"
func (e *Error) Is(target error) bool              // 同じ Code の *Error なら true
func (e *Error) With(key string, value any) *Error // details に足した写しを返す
func (e *Error) WithDetails(d map[string]any) *Error
func (e *Error) AsRetryable() *Error
```

ハンドラが error を返したときの扱い:
- 鎖に `*Error` があれば（`errors.As`）、その JSON を text block 1 つにして、`isError: true` で返す。
- それ以外の error は、`{"code":"internal_error","message":<err.Error()>}` にする。

### 2.5 結果

ハンドラが返した値の扱い。`Text`・`Blocks`・`Image` は、block の並びを持つ型 `Content` を返す。

| 返した値 | 結果 |
|---|---|
| `Text(s)` | text block 1 つ（`get_usage` の説明書はこれで返す） |
| `Blocks(b ...Block)` | 並べたとおり。`Block{Type, Text, Data, MimeType}` |
| `Image(data []byte, mime string)` | image block 1 つ（base64） |
| それ以外（nil を含む） | 値を JSON にして text block 1 つ。1 行に詰め、字下げはしない |

- 書き出しに失敗したら、`internal_error`（文言 `the result could not be encoded`）の isError にする。
- **見える変化**: 家系 A・B の 17 本は、いまは値を字下げして書いている（`MarshalIndent`）。これが 1 行になる。値は同じで、各リポの移行の ADR に書く。

### 2.6 呼び出しの文脈

```go
func Meta(ctx context.Context) map[string]json.RawMessage // その呼び出しの _meta。無ければ nil
```

ハンドラの ctx に載せる。`LogCalls` が真なら、戻ったときに Debug で名前・時間・結果の大きさを出す（ask-* の 2 本の写しにある振る舞い）。時代を読む API は、使うサーバーが無いので持たない。

## 3. `mcptool/workdir`

```go
const MetaKey = pgwd.MetaKey // "jp.nlink/work_dir"
type Resolver struct{ /* pgwd.Resolver */ }
func New(o pgwd.Options) Resolver
func (r Resolver) Resolve(ctx context.Context, arg string) (string, error) // mcptool.Meta(ctx) を使う
func (r Resolver) Validate(dir string) (string, error)
func (r Resolver) CheckBeneath(dir string) error
func (r Resolver) LocalPath(raw, resolved string) (reason, why string)    // pathguard と同じ。空なら可
func (r Resolver) OutboundPath(raw, resolved string) (reason, why string)
func Where(p string) string                        // pathguard.Where の終わり。リンクをたどった先。無ければ p
func Sensitive(paths ...string) string              // pgwd.Sensitive。読み書きを断る理由、空なら可
```

*（2026-11-28 足す。移行の方針 §8）* `Where`・`Sensitive` は、data-toolbox・pcap・gem-scribe・voice-scribe が写していた取り次ぎである（写しに無い `SensitiveOutbound` は持たない）。判定そのものは pathguard のものをそのまま使う。

- pathguard の `*workdir.Error` は、同じ `Code`・`Message`・`Details` の `*mcptool.Error` に移す。
- ほかの error は、そのまま返す。
- 9 本の写しの `toolErr`・`NewResolver(serverDirs…)` の形は、`pgwd.Options` を渡す形にそろえる。
- *（2026-11-28 足す。v0.1.5）* `work_dir` を必須にしたツールでも、引数に無い `work_dir` は `Resolve` に空の文字列で届く（§2.3 の 3 の例外）。`Resolve` は `_meta` の値を読み、それも無ければ `work_dir_required` を返す。
  - **そのため、`work_dir` を取るハンドラは、作業ディレクトリを必ず `Resolve(ctx, a.WorkDir)` で得る。** 欄を直に使えば、空のまま（サーバのカレントディレクトリを起点に）動きうる。mcptool はこれを見張れない（ツールを呼ばずには分からず、汎用の試験がツールを呼べば仕事を始めうる）。各サーバが、`work_dir` も `_meta` も無い呼び出しが `work_dir_required` になることを、ツールごとに試験する（移行の方針 §2.4）。

## 4. `mcptool/serve`

```go
type Background interface {
    Stop()                          // 取り消す。何度呼んでもよい
    Wait(timeout time.Duration) bool // 止まるまで待つ。間に合えば true
}
type Options struct {
    Stdin        io.Reader // nil なら os.Stdin
    Stdout       io.Writer // nil なら os.Stdout。GuardStdout の戻りを渡す
    Background   []Background
    DrainTimeout time.Duration    // 既定 30s。全部を合わせての上限
    AfterDrain   func(drained bool) // 待ちの後に 1 回呼ぶ（エンジンを閉じる、など）
    Logger       *slog.Logger
}
func Run(ctx context.Context, s *mcptool.Server, o Options) error
func GuardStdout() (*os.File, error)
var NotifyContext = signal.NotifyContext // 試験の差し替え口
```

**`Run` の手順**:
1. `NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)` で、サーバーの ctx を作る。
2. `s.Serve(ctx, Stdin, Stdout)` を呼ぶ（EOF・信号・書き込みの失敗のどれかで戻る）。戻ったらすぐ信号を手放す。待ちの間の 2 回目の Ctrl+C は、ふだんどおりプロセスを終わらせる。
3. `Background` を、並べた順にすべて `Stop` する。
4. 合わせて `DrainTimeout` のうちに、順に `Wait` する。
5. `AfterDrain(すべて止まったか)` を呼ぶ。止まらないものがあれば、その添字を Warn で出す。
6. 2 の戻り値を返す。

**`GuardStdout`**（unix）:
- fd 1 を複製して `*os.File` を返す。そのうえで fd 1 を fd 2 に向け直す。以後、組み込んだ C のライブラリが標準出力に書いたものは stderr に行く。
- 複製した fd には close-on-exec を立てる。子のプロセスに MCP の通信の口を渡さないためである（report-studio の写しと同じ）。複製と close-on-exec の間は `syscall.ForkLock` を持ち、同時に走る exec に渡さない。
- 1 回だけ呼ぶ。2 回目は stderr の複製を返してしまう。
- linux は `Dup3`、ほかの unix は `Dup2` を使う（linux/arm64 には `Dup2` が無い）。
- unix の外（windows）では、何もせず `os.Stdout` を返す（gem-scribe の写しと同じ）。
- 使っているのは 4 本である（report-studio・gem-scribe・voice-scribe・image-forge）。RFP §1 の表の「3 本」は数え落としで、report-studio を含めて 4 本である。
- 組み込んだライブラリが初めて書くより前に呼ぶ。

## 5. `mcptool/job`

```go
type State string // "queued" "running" "done" "failed" "cancelled"
type Options struct {
    Runners      int  // 同時に走らせる数。既定 1
    Unbounded    bool // 真なら待ち行列を持たず、投げたらすぐ走らせる
    MaxLive      int  // 待ち＋走っている数の上限。既定 128。超えたら ErrTooMany
    KeepFinished int  // 終わったジョブを残す数。既定 32。古いものから捨てる
    Logger       *slog.Logger // panic のスタックを出す先。nil なら stderr へ Warn 以上
}
type Work[P any] func(ctx context.Context, report func(P)) (any, error)
type Snapshot[P any] struct {
    ID, Label            string
    State                State
    Progress             P
    Result               any
    Err                  error // failed のとき。cancelled のときは理由
    CancelledBeforeStart bool
    QueuedAt, StartedAt, FinishedAt time.Time
}
var ErrTooMany, ErrStopped error
func New[P any](o Options) *Manager[P]
func (m *Manager[P]) Submit(label string, initial P, w Work[P]) (string, error)
func (m *Manager[P]) Get(id string) (Snapshot[P], bool)
func (m *Manager[P]) Stop()
func (m *Manager[P]) Wait(timeout time.Duration) bool // serve.Background を満たす
```

**振る舞い**:
- **id**: `job_` に、`crypto/rand` の 16 桁の 16 進を続ける。
- **順番**: 待ち行列は投げた順（FIFO）で、`Runners` 本の走り手が順に取る。`Unbounded` なら走り手を使わない。
- **取った直後**: 待ち行列から取ったら ctx を確かめる。取り消されていれば走らせず、`cancelled`（`CancelledBeforeStart: true`）にする。取り出しと確かめの間に、試験用の差し込み口（公開しない変数）を置き、その間の取り消しを決まった形で起こせるようにする。
- **終わり方の記録**:
  - `Work` が誤りを返したとき、ctx が取り消されていれば `cancelled` にする。理由は「the server shut down while it ran」。
  - そうでなければ `failed` にする。
  - nil なら `done` にする。取り消しの後でも、nil を返したなら仕事は終わっている。
  - **取り消しを見た `Work` は、誤りを返す**（`ctx.Err()` など）。voice-studio はいま、取り消しの後に nil を返して、自分で失敗にしている。移行では誤りを返す形に直す。
- **`report`**: 並行に呼んでよい（中で鍵をかける）。渡した `P` は、渡した後に変えない。`Get` は最後に渡されたものを返す。
- **`Unbounded`** なら `Runners` は使わない。`MaxLive` は効く。
- **`KeepFinished`**: ジョブが終わるたびに、終わったものが上限を超えていれば、終わった時刻の古いものから捨てる。待ち・走っているものは捨てない。
- **`Err` の中身**: panic なら `panic: <値>` の文言の error、取り消しなら `context.Canceled` を包んだ error である。どちらも `*mcptool.Error` ではない。`check_job` の形は各リポが組み立てる。
- **panic**: `Work` の panic は拾って `failed` にする。`Err` は `panic: <値>` で、値は 128 バイトまで、文字の途中では切らず、制御文字は `?` にする。スタックは Warn のログに出す。
- **`Stop`**:
  - 全体の ctx を取り消す。
  - 待ち行列に残ったものは、すべて `cancelled`（`CancelledBeforeStart: true`）で確定させる。
  - 以後の `Submit` は `ErrStopped` を返す。投げた側が待たされることは無い。
- **`MaxLive`**: 待ちと走っているものを合わせて上限に達していれば、`Submit` は `ErrTooMany` を返す。投げた側は待たされない。
- **`Get`**: 写しを返す。`report` で受けた進み具合のうち、最後のものを持つ。

**6 本の実物に当てた結果**:

| リポ | 選択肢 | ここに入らないもの |
|---|---|---|
| gem-scribe・voice-scribe・image-forge | `Runners 1` | なし。`check_job` の形は各リポで組み立てる |
| pcap-analyzer-mcp | `Runners <設定>`、`MaxLive 64` | 返した行数を進み具合に移す処理は、`Work` の終わりに `report` で行う |
| video-studio-mcp | `Unbounded`。上限は既定の 128（いまは上限が無い。直す） | なし |
| voice-studio-mcp | `Unbounded`。行の並列の数は、リポのセマフォで `Work` の中で守る | 行ごとの失敗は `report` で積む。応答の平らな形は、リポが組み立てる |

### 5.1 移行で外から見える変化（各リポの移行の ADR に書く）

| 変化 | 当たるリポ |
|---|---|
| 値の JSON が 1 行になる（字下げをやめる） | 家系 A・B の 17 本 |
| `<`・`>`・`&` が逃がされずに届く | `json.Marshal` で書いていたすべて |
| 未知の名前・型の誤り・ハンドラの中の引数の検査のコードが `invalid_arguments` になる | 別のコードかコード無しの 18 本（`invalid_input` 7、`invalid_argument` 6、コード無し 5） |
| 必須の欠けのコードが `missing_argument` になる | 上の 18 本と、`invalid_arguments` で返していた 4 本（bigquery・ask-gemini・ask-llm・brave-search） |
| 「どちらか 1 つ」の引数の欠けが `missing_argument` と `details.one_of`（名前の配列）になる | その形の引数を持つリポ（asn の `ip`/`ips` など） |
| 拒否の文言が `unknown argument "<名前>"` などになる | 全部。splunk の `get_usage` は、いまの文言を例に載せているので直す |
| 大文字小文字の違う名前を断る | 家系 C の 8 本（report-studio・chrome-pilot・video-studio・voice-studio・gem-scribe・voice-scribe・image-forge・pcap） |
| 引数を読まないハンドラが未知の名前を断る | report-studio（`get_usage`）、chrome-pilot（`list_pages`）、pcap（`get_usage`・`describe_runtime`） |
| 書き出しの失敗のコードが `internal_error` になる | `network_error` で返していた 5 本（doh・malware・rdns・urlscan・whois）、`invalid_argument` で返していた 2 本（gti・otx） |
| 誤りが重なった呼び出しで、最初に返す誤りが変わりうる（未知 → 必須 → 型の順） | 全部 |
| コードの無い平文のエラーが、`internal_error` の JSON になる | 5 本 |
| やめた work_dir の綴りが `invalid_arguments` になる | 4 本 |
| `get_usage` が平文になる | report-studio・pcap |
| スキーマが閉じ、未知の名前を断る | chrome-pilot |
| ジョブの失敗の状態が `failed` になる | gem-scribe・voice-scribe・image-forge |
| 取り消しが `failed` ではなく `cancelled` になる | pcap・voice-studio・video-studio |
| 生きているジョブが 128 を超えると断る（いまは、待たせるか上限が無い） | 三つ子（129 個目を待たせていた）、video-studio・voice-studio（上限が無い） |
| `retryable` の `false` が出なくなる | bigquery |

## 6. `mcptool/tooltest`

```go
type NewServer func(t testing.TB) *mcptool.Server // 呼ぶたびに作り直す（1 つのサーバーは 1 回しか Serve できない）
func Open(t testing.TB, newServer NewServer) *client.Client // io.Pipe の上。Cleanup で閉じる
func OpenWith(t testing.TB, newServer NewServer, opts client.Options) *client.Client // クライアントの選択肢つき（取り消しの試験の CancelNotice など）
func Call(t testing.TB, c *client.Client, name, args string) *client.ToolResult
func ToolError(r *client.ToolResult) (*mcptool.Error, bool) // isError の text を読む
func ProbeMatrix(t *testing.T, newServer NewServer)        // probe の 3 種。Expect、Violations と Warnings が 0 で判定
func SchemaContract(t testing.TB, s *mcptool.Server, c Contract)
type Contract struct {
    PathTools []string // パスを返すツール（work_dir が必須であること）
    Retired   []string // スキーマと説明に出てはならない綴り（既定 workspace_root・workspaceRoot・workspace_dir）
}
```

*（2026-11-28 足す。asn-lookup の移行で見つけた方針の穴）* `OpenWith` は、クライアントの選択肢を渡して開く。取り消しの試験は `CancelNotice` で `notifications/cancelled` を送らせる必要があり、25 本の試験がこれを使っている。

閉じたスキーマは、登録の時点で確かめている（§2.2）。そのため、`SchemaContract` は次の 2 つだけを確かめる。
- パスを返すツールの `work_dir` が `required` にあること
- やめた綴りが無いこと

## 7. `cmd/mcpsnap`

```
go run github.com/nlink-jp/mcptool/cmd/mcpsnap record [-call t1,t2] [-probes unknown,type,empty] -- <command> [args] > snap.json
go run github.com/nlink-jp/mcptool/cmd/mcpsnap diff before.json after.json   # 違えば exit 1
```

- **`record`**:
  0. *（2026-11-28 改め。移行の方針 §5・§8）* 送る探りは `-probes` で選ぶ。既定は `unknown,type`（未知の名前と型の誤り）。引数無し（`empty`）は、明示したときだけ送る。いまの家系 A・B は必須の確かめをハンドラの中でしており、引数無しの呼び出しが仕事を始めない保証が無いからである。
  1. 両対応のクライアントで開く（nlink-jp/mcp の client）。
  2. 記録するのは次の 2 つ。
     - `instructions` と、`tools/list` の全体。名前順に並べ、スキーマはキーの順を揃えて 1 行に詰める。
       - *（2026-11-29 改め。v0.1.6）* 「全体」は、ツールごとの `name`・`title`・`description`・`inputSchema`・`outputSchema`・`annotations` である。v0.1.5 までは `name`・`description`・`inputSchema` しか記録しなかったので、web-fetch の移行で annotations が消えても、突き合わせには出なかったはずである。無い欄は記録に書かない。JSON の値はどれもキーの順を揃える。v0.1.5 で取った記録と v0.1.6 の記録を比べると、annotations などを持つツールが違いとして出るので、移行の前の記録は v0.1.6 で取り直す。
     - `-call` で名指ししたツールへの、次の呼び出しの答え。
       - 未知の名前 `{"mcpsnap_unknown":0}`
       - 宣言した引数ごとの型の誤り。値は、宣言したどの型にも当たらないものを選ぶ（`0`・`"mcpsnap"`・`false`・`[]`・`{}` の順。`number` があれば `0` は当たる。`null` は、任意の引数では「無い」と読まれて断られないので使わない）。どの候補も当たれば送らない。ほかの必須の引数には、正しい型の仮の値を入れる（`string` は `"mcpsnap"`、数は `0`、真偽は `false`、配列は `[]`、オブジェクトは `{}`）。必須の欠けで先に断られて、型の検査が記録されないことを防ぐ。`type` が配列なら最初の `null` でない型、`type` が無ければ仮の値を決められないので、その引数の型の誤りの呼び出しは送らない。
       - `required` があれば、`{}`
  3. 答えは `isError` と、エラーの `code`・`details` だけを記録する。文言は言い回しが変わるので入れない。
  4. 版と名前は入れない。どちらも移行で変わるからである。
- **`diff`**: 違いを、ツールと呼び出しごとに 1 行で書く。
- **安全**: 拒まれるはずの呼び出ししか作らない。そのうえで、送る先は操作する人が名指ししたツールだけである。
- **受け入れた残余**: Go の側の型がスキーマより広い引数（`any` など）では、スキーマにない型の値も受け付けられ、ツールが本当に走りうる。そうしたツールは `-call` に入れない。記録では `answered: result` として現れる。

## 8. 出発点の例

`example_test.go`（`Example`）と README に、次のサーバーを置く。
- ツール 1 本（`echo`。引数 `text`、必須）
- `serve.Run` で起動する
- 試験は、`tooltest.Open`・`Call`・`ProbeMatrix`（サーバーを作る関数を渡す）

## 9. 試験の設計

直す前に落ちることを、実物の写しの欠陥で確かめる。調査の所見を、1 件ずつ試験の行にする。

| 所見（RFP §1） | 試験 |
|---|---|
| 大文字小文字の違う名前が通る | `{"Text":…}` を `text` のツールに送り、`invalid_arguments`・`details.argument = "Text"`。入れ子の構造体の欄（配列の要素の中とマップの値の中も）で同じこと。`json.RawMessage`・`any`・Unmarshaler の欄の中は照らさないこと |
| 引数を読まないハンドラが未知の名前を通す | `AddNoArgs` のツールに `{"x":1}` を送り、断られる |
| 型の誤りに Go の型名が出る | 文言に `Go struct`・パッケージ名・型名が無く、`must be a number` がある |
| 埋め込みの構造体の欄を落とす | 埋め込みの欄を持つ型で登録でき、その欄を受け付ける |
| 閉じていないスキーマ | 登録が誤りを返す |
| コードの無い平文のエラー | ふつうの error が `internal_error` の JSON になる |
| 書き出しの失敗のコード | 書けない値（`chan`）を返すと `internal_error` |
| panic でプロセスが終わる | `Work` の panic が `failed` になり、次のジョブが走る |
| 取り消しの後、待ちが残る | `Stop` の後、待っていたジョブが `cancelled`（`CancelledBeforeStart`） |
| 止まった後の Submit が戻らない | `Stop` の後の `Submit` がすぐ `ErrStopped` |
| 走っていないのに「走っている間」 | 取った直後に取り消すと、`CancelledBeforeStart` |
| 取り消しを失敗と記録 | 走っている間の取り消しが `cancelled` |
| 上限が無い | `MaxLive` を超えた `Submit` がすぐ `ErrTooMany` |
| 標準出力の付け替え | 子のプロセスで `GuardStdout` を呼び、fd 1 への書き込みが stderr に行き、返った口が close-on-exec であること（darwin・linux で走らせる）。unix の外では `os.Stdout` が返ること（windows 向けの組み立てで型を確かめる） |
| 取り消しの後に nil を返す仕事 | `done` になる。誤りを返せば `cancelled` |
| 進み具合の並行の報告 | `report` を並行に呼んでも `-race` が通り、`Get` が最後の値を返す |
| pathguard の理由を落とす | `LocalPath` が pathguard と同じ `reason` を返す |
| *（v0.1.5）* 必須の `work_dir` の欠けを、`_meta` と `work_dir_required` の前に断る | `work_dir` を必須にしたツールが、引数に無く `_meta` にあれば通り、`Resolve` が `_meta` の値を返す。`_meta` が無いか `null` なら `work_dir_required`（サーバーの一文つき）。`work_dir` 以外の必須の名前は、`_meta` があっても `missing_argument` |

このほかに確かめること:
- `Run` の信号（差し替え口で登録を確かめる）と、`Serve` の後の順。止める → 待つ → `AfterDrain(true/false)`。
- `tooltest.ProbeMatrix` が、自分自身の例のサーバーで 3 種とも通る。
- `mcpsnap` が、同じバイナリの 2 回の記録で違いなしと言う。コードを 1 つ変えた代役では、違いを言う。
- `-race`。`go vet`。依存が 2 つだけであること（`go.mod` の試験）。
