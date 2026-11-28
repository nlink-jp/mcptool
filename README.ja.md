# mcptool

[English](README.md)

nlink-jp の MCP サーバーのツールの作法を、1 つの Go モジュールにまとめたもの（組織 ADR-031）。ハンドラの前の引数の読み取り、構造化されたツールのエラー、結果、`work_dir` の取り次ぎ、起動と後片づけ、`check_job` のジョブの管理、試験の道具を持つ。プロトコルは [nlink-jp/mcp](https://github.com/nlink-jp/mcp)、場所の判定は [nlink-jp/pathguard](https://github.com/nlink-jp/pathguard) が受け持つ。

状態: 開発中（設計は 2026-11-28 に承認）。`docs/ja/` を参照。

## ライセンス

MIT
