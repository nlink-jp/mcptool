# 開発計画: mcptool

> Date: 2026-11-28
> Status: 承認済み（2026-11-28）
> 上位文書: [mcptool-rfp.ja.md](mcptool-rfp.ja.md)、[architecture.ja.md](architecture.ja.md)、[design.ja.md](design.ja.md)

各段の終わりの条件を満たしてから次へ進む。どの段も、試験を同じコミットに入れ、コミットの前に `make test`（`-race`）を通す。

## Phase 1: 設計（この文書を含む）

- RFP・アーキテクチャ・詳細設計・開発計画を、日英で書く。
- 独立検証を 1 回行う（読むだけ。照らすのは RFP・ADR-031。止めどきは 1 回と、直した差分への 1 回）。
- 承認を得る。
- **終わりの条件**: 承認を得て、4 つの文書を `docs/{ja,en}/` にコミットしたこと。

## Phase 2: 中核

1. 骨組みを作る（CONVENTIONS Phase 2）。
   - `go.mod`: require は nlink-jp/mcp と nlink-jp/pathguard だけ。
   - Makefile: build・test・vet・vuln・clean。
   - README・AGENTS・CLAUDE・CHANGELOG・LICENSE。
2. `internal/jsonw` と、アーキテクチャの試験（design §1）。
3. `mcptool` の中身。
   - `Server`・`Tool`・登録の検査（§2.2）
   - 引数の読み取り（§2.3）
   - `Error`（§2.4）
   - 結果（§2.5）
   - 文脈（§2.6）
4. `mcptool/workdir`（§3）。
5. `mcptool/serve`（§4）。標準出力の保護を含む。
6. `mcptool/tooltest`（§6）。

**終わりの条件**:
- design §9 の表のうち、ジョブ（§5）の行を除くすべての行が、直す前に落ちる試験として入っていること。
- `make test` が通ること。

## Phase 3: 機能

1. `mcptool/job`（§5）。design §9 の表のジョブの行を、すべて試験にする。
2. `cmd/mcpsnap`（§7）。同じ記録で違いなし、代役で違いあり、の 2 本。
3. 出発点の例（§8）と、README の日英の使い方。

**終わりの条件**: design §9 の表がすべて試験になっていること。例のサーバーが、探り 3 種を通ること。

## Phase 4: リリース

1. 参照マニュアル（`docs/{ja,en}/reference`）。
   - 公開している名前がすべて載っていることを、試験で確かめる（nlink-jp/mcp と同じ形）。
2. リリース前の独立検証を 1 回行い、直したら直した差分だけをもう 1 回。
3. v0.1.0 をリリースする。
   - CONVENTIONS の手順で行う。ライブラリなので資産は無い。
   - lib-series の参照を更新し、check-org を走らせる。
   - リポの作成と傘への追加は、`_wip` の手順に従う（push してから submodule にする）。

**終わりの条件**: v0.1.0 が公開され、lib-series と check-org が更新されていること。

## この計画に入らないもの（依存）

各サーバーの移行は、それぞれのリポの作業である（ADR-025）。移行の方針（ADR-031 §5）は、Phase 4 の後に、このモジュールの文書 `docs/{ja,en}/migration` として書く。
