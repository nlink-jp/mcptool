# 自前の MCP サーバを nlink-jp/mcptool に移す — 共通の方針

| 項目 | 値 |
|---|---|
| 状態 | 承認済み（2026-11-28）・実施済み（2026-11-29）— 32 本と中継 2 本が出荷し、check-org が下限と「写しが無い」ことを検査する（組織 ADR-031 §6） |
| 対象 | 自前の stdio MCP サーバ 32 本（組織 ADR-031 §5） |
| 前提 | nlink-jp/mcptool v0.1.3（§8）、nlink-jp/mcp v0.4.0、nlink-jp/pathguard v0.3.1 |
| 判定役 | 組織 ADR-031、mcptool の詳細設計（`design.ja.md`）、この文書、各リポの ADR |

この文書は mcptool の文書であり、使う側への手引きである。各サーバは、この文書に従って自分の作業として移る（組織 ADR-025 §6）。

- 各リポの ADR は、この文書を引いたうえで、そのリポだけの違いを書く。
- 移行の途中で、この文書や mcptool の設計に無い判断が要ったら、サーバの側では決めない。mcptool の側で文書と設計を改めてから、サーバの作業に戻る。

## 1. 何を消し、何を残すか

**消すもの**（mcptool が持つ。詳細設計 §2〜§6）:

| 消すもの | 当たるリポ | 代わり |
|---|---|---|
| ツールを載せる薄い層 | 家系 C は `internal/mcpserver`（`internal/mcp/mcpserver`）と `transport`。家系 A・B は `internal/mcp` の殻（`Serve`・`toolResult`・`textResult`・`jsonResult`・`errorResult`・`toolError`・`structuredError`） | `mcptool.New`・`Add`・`AddNoArgs` |
| 引数の読み取り | `decodeArgs`・`parseArgs`・`unmarshalStrict`・`argNames`・`jsonNames`・ハンドラの中の直の読み取り | `mcptool.Add[A]`（ハンドラは読み取り済みの `A` を受け取る） |
| エラーの型 | `internal/toolerr` の `Error` 型・`New`・`Newf`・`WithDetails`・`Is` | `mcptool.Error`・`NewError`・`Errorf`。**コードの定数は各リポに残す**（`internal/toolerr` は定数だけのパッケージになる） |
| work_dir の取り次ぎ | `internal/workdir`・`internal/mcp/workdir`（9 本。`Where`・`Sensitive` の写しを含む） | `mcptool/workdir` |
| ジョブの管理 | `internal/job`・`internal/mcp/job`（6 本） | `mcptool/job` |
| 起動の定型 | `signal.NotifyContext` の差し替え口、stdin・stdout の差し替え口、`drainJobs`、標準出力の付け替え（`mcpClaim`・`redirectStdoutToStderr` など） | `serve.Run`・`serve.GuardStdout` |
| 試験の写し | 探り 3 種の組み合わせ、管の上のクライアントの手書き、スキーマが閉じていることの試験 | `tooltest.ProbeMatrix`・`Open`・`Call`・`ToolError`・`SchemaContract`（閉じていることは登録が確かめる） |

**残すもの**:
- ツールそのもの、手で書いたスキーマ、エラーのコードの一覧。
- 応答の上限（`max_bytes`、128 KiB の上限、`capStrings` など）。
  - *（2026-11-28 足す。shodan-lookup の移行で見つけた穴）* 上限は、mcptool が書く形で測る。1 行で、HTML の文字を逃がさない（`json.Encoder` に `SetEscapeHTML(false)`、末尾の改行なし）。字下げや `json.Marshal` で測ると、送る形と違う数で間引き・拒否をする。上限を越えない結果は、測ったバイト列を `mcptool.Text` で返す（測ったものを送る）。逃がした後のバイト数を数える関数は、実際の符号化と突き合わせる試験を置く（Go 1.27 では、不正なバイトは U+FFFD の 3 バイト、`\b`・`\f` は 2 バイト）。
  - *（同）* 打ち切りが 2 度走る（ハンドラの中と上限の手前）なら、2 度目は何もしないこと。打ち切った文字列は目印込みで上限の長さにする。
- ハンドラの中の空文字・範囲・形式の検査（mcptool の必須は「無い」か「null」だけ。設計 §2.3）。
- ドメインの試験。消す内部の関数を呼んでいた試験（12 ファイル）は、確かめている所見を `tooltest` の上に書き直して残す。

## 2. 家系ごとの写し方

### 2.1 ツールの登録

- 各ツールの引数を、1 つの構造体の型にする。欄は json の名前を明示し、スキーマの `properties` と同じ名前の集合にする。`mcptool.Add` が、登録の時点でこれを確かめる。
- **登録が断ったら、どちらが正しいかを決めて直す。** 外から見える変化として ADR に書く。
  - スキーマにあって構造体に無い名前は、いまは「受け付けて黙って捨てる」引数である。スキーマから消すか、構造体に足して使う。
  - 構造体にあってスキーマに無い名前は、いまは「宣言せずに受け付ける」引数である。使っているならスキーマに足し、使っていないなら構造体から消す。
- 引数を読まないツール（`get_usage` など）は `AddNoArgs` で登録する。いまのスキーマが空の `properties: {}` を持つなら、そのまま残す（`tools/list` を変えない）。
- 生の引数が本当に要るツールだけ `AddRaw` を使い、理由を ADR に書く。
- *（2026-11-29 足す。web-fetch の移行で見つけた穴）* ツールの annotations を出しているリポは、`Tool.Annotations` に同じ JSON を渡す（v0.1.6 から。下限も v0.1.6）。`tools/list` は変えない。調べた範囲（2026-11-29）で annotations を出すのは web-fetch だけである。

### 2.2 ハンドラ

- 形は `func(ctx context.Context, args A) (any, error)`。
- 成功は値をそのまま返す（家系 A・B の字下げは無くなる。設計 §5.1）。説明書の平文は `mcptool.Text`、画像は `mcptool.Image`、そのままの block の並びは `mcptool.Blocks` で返す。
- 失敗は `*mcptool.Error` を返す（コードはリポの定数）。コードの無いふつうの error は `internal_error` になる。
- **ハンドラの中で見つける引数の誤り**（空文字・範囲・形式。例: rdns の「/25 の範囲は不可」）は `invalid_arguments` にし、`details.argument` に引数の名前を入れる。いま `invalid_input`・`invalid_argument` で返している 13 本も、引数の誤りはこれにそろえる（利用者の判断、2026-11-28）。読み取りで断るときと同じコードになり、呼ぶ側は引数の誤りを 1 つのコードで扱える。引数でない失敗（相手の誤り、データが無い）は、各リポのコードのまま。
- **「どちらか 1 つ」の引数の欠け**（asn の `ip` か `ips` など）は `missing_argument` にし、`details.one_of` に引数の名前の文字列の配列を入れる（`details.argument` は入れない）。
- この 2 つは、`mcpsnap` が送らない呼び出しにしか現れない。各リポの `tooltest` の試験で押さえる（§5）。
- **コードを持たずに平文でエラーを返していた 5 本**（abuse・asn・icloud-relay・mac・tor-exit）は、失敗のそれぞれにコードを付ける。コードは説明書の回復の表に載せる。
- `_meta` を読むのは workdir だけである。読むときは `mcptool.Meta(ctx)` を使う。

### 2.3 起動

`instructions` は、いま `SetInstructions` で後から渡している 9 本も、`mcptool.Info` で作るときに渡す（どれも作る時点で決まっている定数である）。

```go
s, err := mcptool.New(mcptool.Info{Name: name, Version: version, Instructions: instructions}, mcptool.Options{})
// ... mcptool.Add(...)
err = serve.Run(ctx, s, serve.Options{Background: ..., AfterDrain: ...})
```

| リポ | 足すもの |
|---|---|
| 標準出力を付け替えていた 4 本（report-studio・gem-scribe・voice-scribe・image-forge） | 起動のいちばん初めに `serve.GuardStdout()` を呼び、戻りを `Options.Stdout` に渡す |
| ジョブを持つ 6 本 | `Background: []serve.Background{jobs}` |
| image-forge | `AfterDrain` で、`drained` が真のときだけエンジンを閉じる（いまと同じ） |
| voice-studio | `AfterDrain` で、エンジンの監督を止める（いまの `sup.Stop` の順を保つ） |
| pcap-analyzer-mcp | `DrainTimeout: 60s`（いまと同じ）。`mcptool.Options.ShutdownGrace` を、コンテナの後片づけの上限（30 秒）より長くする（ADR-0011 の「5 秒で切られる隙間」を閉じる。§4）。そのため、信号から終わるまでは最長で猶予＋60 秒になる |
| ask-gemini・ask-llm | `mcptool.Options.LogCalls: true`。いまの呼び出しごとのログは Info で誤りの中身も出しているが、`LogCalls` は Debug で誤りを出さない。これを外から見える変化として ADR に書く |

ロガーは、いまのリポのもの（`internal/logging` など）をそのまま渡す。

### 2.4 work_dir

- 写しの作り方は 2 通りある（`NewResolver(serverDirs…)` と、report-studio・chrome-pilot・image-forge の `NewResolverFor(places…)`）。どちらも `workdir.New(pgwd.Options{Protected: …, RequiredHint: …})` にする。
  - `Protected` には、いまの `pathguard.ServerDir(...)` などを渡す。
  - `RequiredHint` は、いまの文をそのまま使う（`work_dir_required` の文言を変えない）。
- `Resolve(ctx, arg)`・`Validate`・`CheckBeneath` は同じ名前で呼べる。
- `LocalPath` と `OutboundPath` は `(reason, why)` の 2 つを返す。chrome-pilot の `details.reason` はこれを使う。いま 1 つを返している写し（video-studio・voice-studio・image-forge）は、呼ぶ側で `why` を使う。
- `Where`・`Sensitive` は、`mcptool/workdir` のものを使う（§8。data-toolbox・pcap・gem-scribe・voice-scribe が使っている）。
- **opencti** は、pathguard の `workdir` を直に呼んでいる。これを `mcptool/workdir` にする。`*workdir.Error` を `errors.As` で見ている 3 か所（`internal/mcp/tools.go`・`internal/app/commands.go`）は `*mcptool.Error` に直し、CLI の `file --out` の経路も試験する。
- *（2026-11-28 足す。data-toolbox の移行で見つけた穴）* **`work_dir` を取るサーバは mcptool v0.1.5 以上を require する。** v0.1.3 までは、`work_dir` を必須にしたツールが、`_meta` だけで作業ディレクトリを渡す呼び出し（組織 ADR-021 §2。gem-agent・lagent の道）を `missing_argument` で断る。v0.1.4 は、どちらも無い呼び出しを `work_dir_required`（§4）ではなく `missing_argument` で断る（詳細設計 §2.3 の 3）。
  - そのため、ハンドラは作業ディレクトリを **必ず `Resolve(ctx, a.WorkDir)` で得る**。`a.WorkDir` を直に使わない。`_meta` で渡されたときは、欄が空のまま届くからである。
  - 試験: 引数に `work_dir` が無く、`_meta` に `jp.nlink/work_dir` がある呼び出しが、そのディレクトリで仕事をすること、どちらも無ければ `work_dir_required` になることを置く。

### 2.5 ジョブ

- `job.New[P](job.Options{…})` に、いまの走らせ方を写す（詳細設計 §5 の表）。
  - 三つ子は `Runners: 1`。
  - pcap は `Runners: <設定>`・`MaxLive: 64`。
  - video-studio と voice-studio は `Unbounded`（上限は既定の 128）。
- 仕事は `Work[P]` の関数で渡す。取り消しを見たら error を返す。voice-studio はいま、取り消しの後に nil を返している。これを直す。
- `check_job` の答えは、各リポが `Snapshot[P]` から組み立てる。
  - 進み具合の形・時刻・`tool` などの欄は、いまのまま。
  - 状態の綴りだけは、`queued`・`running`・`done`・`failed`・`cancelled` にそろえる（RFP §3）。
- 「見つからない」の文言は、各リポの言葉で書き直す。gem-scribe と voice-scribe の写し間違い（「generate を出し直す」）を直す。
- *（2026-11-29 足す。gem-scribe の移行で見つけた穴）* 消す写しの試験が押さえていたことのうち、mcptool では試験できないものを、各リポで試験に残す。
  - `check_job` の答えを状態ごとに丸ごと比べる（進み具合、`done` の `fraction`、時刻、失敗と取り消しのコードと文、「見つからない」の文）。
  - ジョブの並びの選び方（`Runners` など）を、並行の上限と順で確かめる。
  - 配線したリゾルバで、`work_dir_required` の文を一字一句比べる。後片づけの上限（`DrainTimeout`）の値を確かめる。
  - `serve.GuardStdout` の失敗は errno だけを返すので、呼ぶ側で何が失敗したかを前に付ける（いまの写しの文を残す）。

## 3. 外から見える変化

詳細設計 §5.1 の表から、そのリポに当たる行をすべて ADR に写す。

- 写した行ごとに、説明書（`get_usage` とその元の文書）と、それを押さえる試験を同じコミットで直す。シェルの e2e（`scripts/e2e.sh`）が文言やコードを照らしていれば、それも同じコミットで直す（rdns の `unknown field`・`invalid_input` など）。
- **ここで決めたこと以外に、外から見える形を変えない。** 読み取りで断る呼び出しの変化は §5 の突き合わせで見つかる。ハンドラの中の誤り（§2.2）は突き合わせでは見えないので、各リポの `tooltest` の試験で押さえる。どちらも ADR に書く。

## 4. 移行のついでに直す、見つかった不具合

調査で見つかった、リリース済みの版の中の不具合は、移行で構造ごと閉じる。それぞれの ADR に「見つけた不具合」として書く。
- 大文字小文字の違う名前を受け入れる（家系 C の 8 本）。
- pcap のコンテナの後片づけが、5 秒の猶予で切られうる（ADR-0011 の受け入れた残余を閉じる）。
- 引数を読まないハンドラが、未知の名前を受け入れる（report-studio・chrome-pilot・pcap）。
- chrome-pilot のスキーマが閉じていない。
- エラーにコードが無い（5 本）。結果の書き出しの失敗のコードが誤っている（7 本）。
- 埋め込みの構造体をたどらない名前の検査（asn・cert・vpn）。
- スキーマが閉じていることの試験が無い（cve・shodan・report-studio）。登録が確かめるようになる。
- ジョブ: panic でプロセスが終わる（5 本）、取り消しの後の待ち、止まった後の Submit、取り消しを失敗と記録、上限が無い。

移行の中で新しく見つけた不具合も、同じく直して ADR に書く（利用者の方針: 見つけた不具合を範囲外で見送らない）。

## 5. 試験と突き合わせ

1. **試験の形**:
   - ツールの試験は `tooltest.Open`・`Call`・`ToolError` で書く。クライアントの選択肢が要る試験（取り消しの試験の `CancelNotice` など。25 本）は `tooltest.OpenWith` で開く。
   - **手書きの行の試験**（19 本。`tools/call` の行を書いて、`initialize` に答える助けを通すもの）は、確かめていることで分ける。プロトコルの振る舞い（オブジェクトでない引数、未知のツール、行の上限など）を確かめるものは消す（nlink-jp/mcp が試験している）。ツールの振る舞いを確かめるものは、`tooltest.Call` に移す（生の引数の文字列を渡せる）。
   - 各リポに `tooltest.ProbeMatrix` を 1 本と、`tooltest.SchemaContract`（パスを返すツールを名指し）を 1 本置く。
   - ハンドラの中のドメインの試験は残す。
   - *（2026-11-28 足す。shodan-lookup の移行で見つけた穴）* **コードは丸ごと比べる。** `invalid_arguments` は `invalid_argument` を含むので、`strings.Contains` でコードを確かめる試験は、どちらのコードでも通ってしまう。`tooltest.ToolError` で読んで `Code` と `Details["argument"]` を比べる。CLI の側でコードを部分一致で確かめている試験も、同じく直す。
   - *（同）* ハンドラの中とエンジンの中の引数の検査は、1 つずつ、`details.argument` の名前まで試験で押さえる。名前を取り違えても落ちる試験にする。
2. **移行の前後の突き合わせ（`mcpsnap`）**:
   - 移行の前（入っているいまの版）と移行の後（`dist/` のバイナリ）を、それぞれ記録して比べる。
   - 版を名指しして走らせる: `go run github.com/nlink-jp/mcptool/cmd/mcpsnap@v0.1.6 …`。サーバのモジュールの中で版を付けずに走らせると、go.mod の版の mcpsnap が走る。
   - 違いは、§3 で ADR に写した行と、§2.1 で決めた変化だけであること（ハンドラの中の誤りは、突き合わせではなく試験で押さえる）。説明できない違いが出たら、リリースしない。
   - **送る呼び出し**: `mcpsnap` の既定は、未知の名前と型の誤りの 2 つだけにする（§8 の変更）。どちらも、いまの 32 本の読み取りが仕事を始める前に断ることを確かめた（2026-11-28 の検証）。
   - 引数無し（`{}`）は送らない。いまの家系 A・B では、必須の確かめはハンドラの中にある。調べた範囲では、どれも I/O の前に断っていたが、家系 C も含めて保証は無い。必須の欠けの答え（`missing_argument`）は、突き合わせではなく、各リポの `tooltest` の試験で押さえる。
   - 次のツールは `-call` に入れない。
     - いまの版で引数を読まないツール（report-studio の `get_usage`、chrome-pilot の `list_pages`、pcap の `get_usage`・`describe_runtime`）。いまの版では本当に走る。
     - Go の型がスキーマより広い引数（`any` など）を持つツール（詳細設計 §7 の受け入れた残余）。
   - **資格情報から切り離して走らせる**。`HOME`・`XDG_CONFIG_HOME`・`CLOUDSDK_CONFIG` を空の一時ディレクトリに向け、鍵の環境変数を空にする（bigquery の ADC は `~/.config/gcloud` から来る）。外へ出る呼び出しが誤って走っても、課金も外への問い合わせも起きない。設定が無いと起動しないサーバは、仮の設定（鍵を含まない）を一時ディレクトリに置く。
3. **実物のバイナリ**: `dist/` のバイナリに探り 3 種を当てる。
4. **e2e**:
   - 費用も外への問い合わせも要らない e2e は走らせる。
   - **brave-search の e2e は走らせない**（本物の API で、4 回分が課金される）。
   - 費用か利用枠を使う e2e（bigquery の `live-test`、shodan の `e2e-credits`、ask-gemini の Vertex など）は、走らせる前に見積もりを伝え、了承を得てから走らせる。

## 6. 文書と版

- README の日英・CHANGELOG・AGENTS・CLAUDE.md を更新する。
- 依存の決まりの文を「標準ライブラリと、同じ規則で書かれた nlink-jp のモジュール（mcp・mcptool・pathguard）」に改める。
- 版は minor を上げる。
- *（2026-11-28 足す。asn・shodan の移行で見つけた穴）* ADR-0001 の決定のうち ADR-0002 で置き換えたもの（殻を残す、`decodeArgs` など）と、RFP の引数のコードの行には、ADR-0002 で置き換えた旨の注記を足す。ADR の例文で `\u0026` のような逃がしを書くときは、書いた後のファイルで確かめる（ファイルを書く道具が逃がしを解くことがある）。
- mcptool の下限（ADR-031 §3）は、最初のサーバ（参照実装の asn-lookup）のリリースで置く。組織 ADR の表を書き換えるのは組織リポの作業である（§9）。

## 7. 進め方

1. 家系ごとに参照実装を先に、リリースまで通す。家系 A は asn-lookup、B は shodan-lookup、C は data-toolbox-mcp。方針の穴が見つかったら、この文書を直してから残りへ進む。
2. 残りの 29 本を、家系ごとに 1 本ずつ進める。双子・兄弟は組でそろえる（ask-gemini/ask-llm、gem-scribe/voice-scribe/image-forge、brave-search/web-fetch）。
3. 1 本ごとの流れ:
   1. issue を立てる。
   2. コミット:
      - `docs(adr)`（その ADR）
      - 外から見える変化ごとに 1 つ。コード・説明書・試験・README の日英を同じコミットに入れる（`feat`／`fix`）
      - 外から見える振る舞いを変えない載せ替えだけを `refactor` にする
      - 見つけた不具合は、それぞれ別の `fix:`
   3. `make test`（あれば `make check` も）は、コミットとは別の呼び出しで走らせる。
   4. §5 の突き合わせを行う。
   5. リリースする（CONVENTIONS の手順。tap の sha256 も突き合わせる）。
   6. issue を、リリースへのリンクつきで閉じる。
4. 家系ごとに、リリースの前に独立検証を 1 回行う。直したら、直した差分だけをもう 1 回。
5. 傘のリポの参照は、家系の区切りごとに更新する（リリースの手順に含まれる。ADR-025 §6）。
6. 参照実装の data-toolbox は、ジョブも標準出力の付け替えも使わない。そのため、家系 C の 2 本目の参照として、三つ子の最初の 1 本（gem-scribe）を先に通し、ジョブと `GuardStdout` の穴をそこで見つける。

## 8. この方針に合わせて mcptool を変えるもの

- **`mcpsnap` の既定の探りを、未知の名前と型の誤りの 2 つにする。** 引数無し（`{}`）は、`-probes unknown,type,empty` のように明示したときだけ送る。§5 の理由による。
- **`mcptool/workdir` に `Where`・`Sensitive` を足す。** 4 本が写している（`Where` は pathguard の `Where` の終わりを返す）。どちらも pathguard の判定の取り次ぎである。
- 詳細設計 §3・§7 を改め、mcptool v0.1.2 として出す。最初のサーバの前に済ませる。下限は v0.1.1 のまま（ADR-031 §3: すべての利用側に要る直しではない）。
- *（2026-11-28 足す。asn-lookup の移行で見つけた穴）* **`tooltest.OpenWith`** を足し、詳細設計 §6 を改めて v0.1.3 として出す。下限は v0.1.1 のまま。
- *（2026-11-29 足す。web-fetch の移行で見つけた穴）* **`Tool.Annotations`** を足し、RFP の範囲外から外して詳細設計 §2.2 を改め、v0.1.6 として出す（利用者の判断）。下限は v0.1.1 のまま。annotations を出すリポだけが v0.1.6 を求める。同じ版で、`mcpsnap` が `tools/list` の `title`・`outputSchema`・`annotations` も記録して比べるようにした（v0.1.5 までは記録しなかった）。§5 の突き合わせは、移行の前後とも v0.1.6 以降の `mcpsnap` で取る。

## 9. この方針の外にあるもの（それぞれの作業）

- check-org の、mcptool の下限と「`ToolServer` を mcptool の外で作らない」検査、ADR-030 §6 の中継の行の名指しの削除（計画の段 5。組織リポの作業）。
- 中継 2 本の `Tracker.IsEraProbe` への載せ替え（それぞれのリポの作業。計画の段 4）。
- knowledge の「新規 Go MCP サーバーは実績ある骨格を移植する」の改訂（段 5）。
- 組織 ADR-031 §3 の表に、mcptool の下限を書く（組織リポの作業。最初のサーバのリリースの後）。
- image-forge を出した後の、image-forge-gui の `CLI_VERSION` の更新と出し直し（image-forge-gui の作業。check-org の 16 番が止める）。
