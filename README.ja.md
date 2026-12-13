# t3code-unbound (`Unbound`)

[English README (README.md)](./README.md)

**Unbound** は、[T3 Code](https://github.com/pingdotgg/t3code) の操作感を一切変えずに、**ピッカーでハーネスを選ぶだけで各社フロンティアモデルの本来の推論性能を引き出す**、外部依存ゼロ・単一バイナリの **フロンティア専用ミニマル ACP ハーネス**です。

## 設計背景（なぜ従来ハーネスの `SKILL.md` / `CLAUDE.md` を捨てるのか）

1. **[Freehand: The Bitter Lesson Comes to Agent Harnesses](https://arxiv.org/abs/2612.02442)** (`microsoft/FreeHand`): 数千語のシステムプロンプト、細分化された `Read`/`Edit`/`Grep` 専用ツール、強制自動コンパクションは、下位モデルにとっては「補助輪（Crutch）」として機能する一方、**各社フロンティアモデル（`GPT-6.3-Astra` / `Claude Opus 5.5` / `Gemini 4 Carbon` 等）にとっては自律探索を縛る「檻（Cage）」** になります。約200語の非処方的プロンプト＋単一 `bash` ツール＋自己編集可能な `transcript.json`＋1行計器だけに削ぎ落とすことで、正解率が **+2.5〜+7.6 ポイント向上** し、トークン消費と実行時間も削減されます。
2. **[SkillLens](https://arxiv.org/abs/2605.23899)**: 既存の `SKILL.md` や `CLAUDE.md` に含まれる手順強制（「まず調査し、次に計画を立て…」）はフロンティアモデルの柔軟な戦略選択を阻害し、真に有効なのは **① 環境固有の事実（コマンド・ポート・構成） ② 非自明な失敗の罠（Traps） ③ 絶対禁止境界（Blacklist）** の3要素のみであることが実証されています。

## 主な特徴

- **T3 Code と完全同一の操作感・再ログイン不要**: T3 Code のモデルピッカーから **`Unbound`** を選ぶだけで、ホスト上の既存認証（`~/.codex/auth.json` の ChatGPT/Codex サブスク、OpenCode Go、`~/.dsh/.credentials.yaml`、環境変数 API キー等）を自動検出し、そのまま利用できます。
- **T3 Code 設定画面への統合（`Plugins` タブ & `Agents / Models` 個別モデル選択）**:
  - **`Plugins` タブ（オン・オフ切替）**: `t3code-subagent-roster` 等の既存 `Plugins` タブがある場合はそのタブ内に相乗りし、未導入環境では `Plugins` タブを自動追加します。T3 Code 設定画面上から Unbound ハーネス自体の有効／無効（ON/OFF）や各種境界ポリシーをワンクリックで切り替えられます。
  - **`Agents / Models` タブ（利用可能モデルの個別選択）**: T3 Code 設定画面のエージェント／モデルタブ（および `:18795` の Web Workbench）から、Unbound で利用可能にするモデルを個別にオン・オフ選択したり、既定モデルを指定できます。
- **約195語の最小ランタイム契約 & Prefix Cache 最適化**: 手順指示・ツール使い分け強制・ペルソナ装飾をゼロに排除。動的な1行メーターはシステムプロンプトではなく直近のユーザー/ツール出力末尾にのみ付与するため、ターン間の Prefix Prompt Cache ヒット率を最大化します。
- **AGENTS.md 専用契約（レガシー指示書の自動隔離・蒸留）**: モデルへ注入するのは `AGENTS.md`（必要最低限の環境情報と禁止境界）のみです。同一リポジトリ内の `CLAUDE.md`、`.cursorrules`、`.claude/skills/**/SKILL.md` 等は自動的に隔離（Quarantine）され、モデルを縛りません。さらに `/distill` コマンドや Web Workbench から、既存の肥大化した指示書を **250語以下の高密度 `AGENTS.md`** へワンクリックで蒸留できます。
- **自己編集可能な作業メモリ (`$UNBOUND_SESSION/transcript.json`)**: モデル自身が `jq` や `python3` で古いビルドログ等を剪定可能。SHA-256 差分検知により、現ターンの実行結果保持・変更箇所以降の思考署名（Thinking Signature）自動無効化・JSON 破損時の自動ロールバックを安全に行います。
- **Shell AST + Taint 解析 + `bubblewrap` 境界ガード**: ワークスペース内および `transcript.json` の編集は **確認プロンプト 0 回** で即実行（Linux `bwrap` 利用時は `~/.ssh`、`~/.codex`、`~/.dsh`、`~/.aws`、`opencode.db` 等をマスク隔離）。境界外への書き込みや `git push` は T3 Code 標準の承認カード（`session/request_permission`）へ連携し、認証情報の外部送信や `t3code` 本体停止コマンドは実行前に即時遮断（`DENY`）します。

## `t3code-quota-plugin` との互換性および単独動作（Standalone）について

Unbound は [`Parumezatizu/t3code-quota-plugin`](https://github.com/Parumezatizu/t3code-quota-plugin) と**完全な互換性**を持ちつつ、**プラグイン未導入環境でも単体でクリーンに動作**するよう設計されています。

- **`t3code-quota-plugin` 導入済み環境での連動**: `http://127.0.0.1:18793/snapshot`（または `/t3-http-quota`・`~/.t3/quota-plugin/snapshot.json`）を自動検出し、選択中モデルに対応するサブスク利用枠（**5時間枠 / 週次枠の残り `%` とリセットまでの残り時間**）を毎ターンの1行計器（例: `[meter | ctx 42.1k/272k (15%) | cache 89% | step 3 · 14s | quota 5h:82%(2h14m) 1w:62%(4d11h)]`）および Web Workbench（`:18795`）に自動表示します。既存の `data-t3-dsh-quota="1"` や `data-t3-subagent-roster="1"` スクリプトタグも完全に保護します。
- **`t3code-quota-plugin` 未導入環境での単独動作（Standalone Mode）**: **`t3code-quota-plugin` は必須ではありません。** 未インストールまたは停止中の環境では、設定変更なしで自動的に `standalone` モードへ切り替わり、**エラー・警告・遅延を一切出さずに 100% 正常動作**します（1行計器からは `quota` セグメントのみが省略され、コンテキスト使用率・キャッシュ率・コスト・経過時間はそのまま機能します）。

## インストール方法

必要環境: Linux / macOS、**Go 1.19 以上**（Linux では `bubblewrap` (`bwrap`) があるとマウント名前空間隔離も自動有効化されます）。

```bash
git clone https://github.com/Parumezatizu/t3code-unbound.git
cd t3code-unbound
./install.sh
```

`./install.sh` は稼働中の `t3code.service` 等を一切停止せずに以下を実行します。
1. `~/.t3/unbound/unbound` 単一バイナリのビルド（`~/.local/bin/unbound` へシンボリックリンク作成）
2. `~/.t3/userdata/settings.json` への `acpRegistry_unbound`（表示名 `Unbound`）登録および T3 Code クライアント画面への設定タブ拡張（`t3-unbound.js`）の非破壊同期
3. ローカル管理画面 `t3-unbound.service`（`http://127.0.0.1:18795`）のユーザー systemd 登録・再起動反映
4. `unbound doctor` による認証情報・`bwrap`・`t3code-quota-plugin` 連携状態の診断表示

任意の環境変数: `T3CODE_HOME`（既定 `~/.t3`）、`UNBOUND_INSTALL_DIR`（既定 `~/.t3/unbound`）、`UNBOUND_PORT`（既定 `18795`）。

## CLI・T3 Code スラッシュコマンド

T3 Code チャット欄で使用可能なコマンド:
- `/status` — 現在のフロンティア階層判定、`AGENTS.md` 語数、隔離済みレガシー指示ファイル、`transcript.json` 自己圧縮回数、`t3code-quota-plugin` 連携状態を表示
- `/distill [--write]` — リポジトリ内の `CLAUDE.md` / `SKILL.md` を 250 語以下の `AGENTS.md` へ蒸留（`--write` で保存）
- `/trust` — 現在のワークスペースを信頼済みに登録して `AGENTS.md` を読込

ターミナル用 CLI:
```bash
unbound doctor
unbound agents lint .
unbound agents distill . --write
unbound serve --port 18795
./apply-t3-provider.sh
./uninstall.sh
```

## 推奨モデル（フロンティア専用）

最小ハーネスは推論能力の高い各社フロンティアモデル（`Reasoning: High` 以上）での利用を強く推奨します。
- **Codex (ChatGPT Plus / Pro サブスク)**: `GPT-6.3-Astra`, `GPT-6.2-Astra`, `GPT-6-Astra`
- **Anthropic**: `Claude Opus 5.5`, `Claude Fable 5`
- **Google Gemini**: `Gemini 4 Carbon`, `Gemini 4 Neon`
- **OpenCode Go**: `Qwen3.8 Max`, `MiMo-V2.6-Pro`, `Grok 4.7`, `Kimi K3`, `DeepSeek V4 Pro`, `Gemini 4 Argon`

※ 下位・軽量モデル（`Sonnet 5.5`, `GPT-6.2-Sol`, `Flash`/`Mini`/`Haiku` 系等）では従来型の手厚いハーネスの方が有利なため（`arXiv:2612.02442` の Crutch-to-Cage 逆転現象）、既定ではオフになっています（T3 Code のモデル選択画面または Web Workbench からいつでも個別にオンに切り替えられます）。

## ライセンス

MIT License — [LICENSE](./LICENSE) を参照してください。
