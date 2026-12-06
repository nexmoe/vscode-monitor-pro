# Monitor Pro

[github-shield]: https://img.shields.io/github/stars/nexmoe/vscode-monitor-pro?style=social
[github-url]: https://github.com/nexmoe/vscode-monitor-pro

[![Github Repo][github-shield]][github-url]

[vscode-url]: https://marketplace.visualstudio.com/items?itemName=nexmoe.monitor-pro

[![VSCode Installs](https://img.shields.io/badge/install-20k+-green?logo=visual-studio-code)][vscode-url]

[English](./README.md) | [简体中文](./README_zh-cn.md) | [繁體中文](./README_zh-tw.md) | 日本語

Monitor Pro は、VS Code のステータスバーと専用の Webview パネルで動作するリアルタイムシステムリソース監視ツールです。設計当初から、クロスプラットフォームと、ローカルおよびリモート開発マシンのパフォーマンス監視を考慮しており、ローカル環境、Remote SSH、WSL に完全対応しています。

**ハイブリッドアーキテクチャ**を採用し、各プラットフォームに最適なデータソースを使い分けています：Windows ではネイティブ Go バイナリが PowerShell/WMI のオーバーヘッドを回避し、`systeminformation` と比較して **10 倍以上のデータ収集速度**を実現。macOS Apple Silicon マシンでは [mactop](https://github.com/metaspartan/mactop)（有効な場合）を介して Prometheus HTTP エンドポイントから SoC レベルのメトリクス（CPU/GPU/ANE 電力、温度）を取得。Linux および mactop を使わない macOS は Node.js（`systeminformation`）データソースを使用します。Windows では同じ Go バックエンドが PDH/DXGI 経由で GPU 全体の使用率と専用 VRAM も取得します（GPU ベンダーに依存しません）。データソースが暗黙に切り替わることはありません：mactop が有効な間は、起動に失敗すると収集を停止し、内蔵データソースへの切り替えは失敗通知から明示的に選べます。

> [!WARNING]
>
> **破壊的変更 0.7.0**
>
> ステータスバーのデフォルト表示は CPU、メモリ、バッテリーのみになりました。その他のメトリクス（ネットワーク、CPU 温度、CPU 速度、稼働時間、ディスク I/O、ディスク容量、OS ディストリビューション）は、VS Code 設定の `monitor-pro.metrics.*` で手動で有効にする必要があります。
>
> 背景：リソース使用状況ビューの導入により、ほとんどのメトリクスは専用パネルでより適切に表示されます。ステータスバーを最小限に保つことで、新規ユーザーにとっての煩雑さを避けられます。

## 新機能

- **macOS Apple Silicon（mactop）**：オプションの [mactop](https://github.com/metaspartan/mactop) バックエンドが、SoC レベルのメトリクス（CPU/GPU/ANE 電力、温度、GPU 使用率）を提供します。初回起動時にワンクリックの `brew install mactop` を提案します。
- **GPU 監視**：Windows はネイティブ Go バックエンド（PDH/DXGI、ベンダー非依存）が GPU 全体の使用率と専用 VRAM を提供します（温度は取得しません）。Linux は `nvidia-smi` 経由の NVIDIA GPU、Apple Silicon は mactop 経由の統合 GPU に対応し、こちらは温度も提供します。使用率・温度・VRAM のグラフと GPU ごとのカード別ビューを備えます。
- **ワット単位の電力**：Windows では符号付きのバッテリー正味電力、Apple Silicon では SoC 総電力を表示。0W の破線ガイドラインと 5 サンプルの移動平均で安定した値を保ちます。
- **コアごとの CPU ビュー**：CPU 使用率と温度のカードをコアごとのグリッド表示に切り替えられます。
- そのほか各種修正：テーマ対応のグラフ配色、macOS 27 のバッテリー健全性、最後の VS Code ウィンドウを閉じた際の mactop 終了など。

## 0.7.0 メジャーアップデート概要

サイドパネル監視ビュー：

![サイドパネル監視ビュー](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image.png)

CPU 速度、ディスクなどの情報：

![CPU 速度、ディスクなどの情報](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-1.png)

補助パネル全画面表示：

![補助パネル全画面表示](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-2.png)

メインパネル表示：

![メインパネル表示](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-3.png)

ボトムパネルサイドバー表示：

![ボトムパネルサイドバー表示](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-4.png)

テーマ適応——ダーク：

![テーマ適応——ダーク](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-5.png)

棒グラフ表示デモ：

![棒グラフ表示デモ](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-6.png)

l10n——日本語ソース：

![l10n——日本語ソース](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-7.png)

l10n——中国語：バッテリー残量、健全度、電力：

![l10n——中国語：バッテリー残量、健全度、電力](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-8.png)

放電と充電のグラフ切り替え：

![放電と充電のグラフ切り替え](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-9.png)

## 機能

### ステータスバー

個別に切り替え可能な 14 個のメトリクスを、Codicon アイコンとフォーマットされた数値で表示します：

| メトリクス                | デフォルト | アイコン                            | 例                      |
| ------------------------- | ---------- | ----------------------------------- | ----------------------- |
| CPU                       | オン       | `$(chip)`                           | `73.2%`                 |
| メモリ                    | オン       | `$(pie-chart)`                      | `4.21 / 15.6 GiB`       |
| バッテリー                | オン       | `$(plug)`                           | `85.2% (充電中)`        |
| スワップ                  | オフ       | `$(pie-chart)`                      | `2.00 / 8.00 GiB`       |
| ネットワーク              | オフ       | `$(cloud-download) $(cloud-upload)` | `125 KiB/s 2.34 MiB/s`  |
| CPU 温度                  | オフ       | `$(flame)`                          | `52.3°C`                |
| CPU 速度                  | オフ       | `$(dashboard)`                      | `3.81 GHz`              |
| GPU                       | オフ       | `$(circuit-board)`                  | `73.2%`                 |
| GPU 温度                  | オフ       | `$(lightbulb-sparkle)`              | `52.3°C`                |
| GPU メモリ                | オフ       | `$(layers)`                         | `11.2 / 24 GiB`         |
| 稼働時間                  | オフ       | `$(clock)`                          | `2d 14h 32m`            |
| ディスク I/O              | オフ       | `$(log-in) $(log-out)`              | `50.2 MiB/s 12.1 MiB/s` |
| ディスク容量              | オフ       | `$(database)`                       | `/ 45.2% 120/256 GiB`   |
| OS ディストリビューション | オフ       | —                                   | `Ubuntu 22.04`          |

> GPU メトリクスは、Windows の Go バックエンド（PDH/DXGI、任意のベンダー：使用率と専用 VRAM、温度なし）、Linux の NVIDIA `nvidia-smi`、または Apple Silicon の mactop バックエンドから取得します。どれもない場合は自動的に非表示になります。GPU メモリの値は 2 つの読み取りから成り立ちます。容量は DXGI から、使用量は PDH のメモリカウンターから取得し、どちらか一方でも取得できなければカードは非表示になります。mactop の統合 GPU バックエンドは VRAM を公開しません。
>
> スワップ領域がない場合、スワップカードは非表示になり、ステータスバーの項目は空のテキストになります。
>
> Windows では、ネットワーク速度はシステムの IPv4 デフォルトルートを担うインターフェースの値です。バックエンドはそのインターフェースのみを収集し、デフォルトルートがない場合は 0 B/s を報告して他のアダプターに切り替えません。VPN、仮想アダプター、2 枚目のアダプターの通信は含まれません。

### リソース使用状況ビュー

サイドバーの専用パネルです。14 個のメトリクスについて、リアルタイムの折れ線/棒グラフを表示します：CPU、メモリ、スワップ、ネットワーク（ダウンロード/アップロード）、ディスク（読み取り/書き込み）、バッテリー、バッテリー電力 / SoC 電力、CPU 温度、CPU 速度、GPU、GPU 温度、GPU メモリ。macOS Apple Silicon で mactop バックエンドを使用する場合、電力グラフは SoC 電力モードに切り替わり、チップの総消費電力（CPU + GPU + ANE）を表示します。スワップはパネルでデフォルト有効です。ステータスバーの項目は別途有効にする必要があります。

各グラフの特徴：

- Canvas 2D によるリアルタイム描画（グラデーション塗りつぶしとベジェ曲線）
- 自動スケーリング Y 軸；現在の最大目盛りを `↑` 接頭辞で表示
- 折れ線グラフ/棒グラフをワンクリックで切り替え。選択内容はカードの既定の表示として `resourceUsage.charts.<id>.view` に保存され、書き換わるのは操作したカードだけです
- **ドラッグで並べ替え**：カードのタイトル部分にマウスを合わせるとドラッグハンドルが表示され、タイトル部分をつかんでカードを他の位置へ動かせます。ドロップすると順序はただちにユーザー設定（`resourceUsage.chartsOrder`）に保存されるため、パネルを開き直したり VS Code を再起動しても維持されます
- **コア別/カード別ビュー**：CPU 使用率、CPU 温度、GPU、GPU 温度、GPU メモリのカードは、色付きバーのグリッドに切り替えられます。各 CPU コア（`C0`、`C1`、…）または各 GPU（`G0`、`G1`、…）に 1 本のバーが対応し、それぞれの使用率 / 温度 / メモリを表示します。GPU セルにホバーするとカードモデル（GPU メモリビューでは使用量/合計）が表示されます。このビューは保存されません。パネルを開き直したりパネル関連の設定を変更すると、カードは保存済みの折れ線グラフまたは棒グラフに戻り、項目別のデータを取得できない場合（例：GPU が 1 枚のみ）は折れ線グラフに切り替わります。
- サブタイトル：バッテリー健全度、充放電状態、速度範囲
- 履歴ポイント数を設定可能（10〜500）

GPU グラフはデフォルトで有効で、GPU データソース（Windows の Go バックエンド、Linux の NVIDIA `nvidia-smi`、または Apple Silicon の mactop バックエンド）がないマシンでは自動的に非表示になります。カード別ビューは GPU が複数ある場合のみ表示されます。

稼働時間、OS ディストリビューション、ディスク容量はグラフのカードと同じ並びに属し、グラフの下に固定された独立したセクションではありません。デフォルトでは最後に表示されますが、任意の位置へドラッグできます。プログレスバーを描画するのはディスク容量のカードだけで（マウントポイントごとに 1 本）、稼働時間と OS ディストリビューションはテキスト表示です。

これらのカードも `resourceUsage.charts` 設定の一部であり、`charts.osDistro.enabled` / `charts.uptime.enabled` / `charts.diskSpace.enabled` でオン/オフを切り替えられます（デフォルトで有効）。ディスク行にマウスを合わせると、そのマウントポイントの使用済み・合計・空き容量を確認できます。

カードの順序とステータスバーの順序は互いに影響しません。`monitor-pro.metricsOrder` はステータスバーの項目だけを、`monitor-pro.resourceUsage.chartsOrder` はパネルのカードだけを並べ替えます。

ドラッグにはマウスが必要です。パネルはブラウザー標準のドラッグ＆ドロップを使うため、タッチ操作では並べ替えを開始できません。タッチ対応デバイスでは `resourceUsage.chartsOrder` を直接設定してください。

### オンデマンドクエリ

無効化されたメトリクスは**一切クエリされません**——収集は有効になっている項目だけで決まります。実際のデータソース呼び出し（macOS/Linux の `systeminformation`、Windows の Go バックエンド）は、現在使われている収集項目だけを取得します：

- ステータスバーの `monitor-pro.metrics.*` トグルと Webview の `resourceUsage.charts.*.enabled` は 1 つの有効セットに統合されます。
- 未使用の `SI.*` 呼び出しや未使用の Go 収集グループ（CPU / メモリ / ディスク / ネットワーク / ホスト / バッテリー / GPU）は、「取得してからフィルタ」するのではなく完全にスキップされます。
- 少数のメトリクスだけを表示する場合、更新サイクルのオーバーヘッドを最小限に抑えられます。いずれかのトグルを変更すると、次の更新時にホットリロードで収集が切り替わります。

例外が 2 つあります。いずれかのウィンドウで GPU メトリクスを有効にすると、Windows バックエンドはプロセスが終了するまでサンプリングを続けます。また mactop バックエンドは、`/metrics` が固定のメトリクス集合を返すため、有効化された集合を無視します。

### バッテリー / SoC 電力監視

Monitor Pro は、ワット単位で 2 つのモードのリアルタイム電力消費を報告します：

- **Windows**：バッテリー正味電力（充電時は正、放電時は負）をネイティブ Go バックエンド経由で取得。
- **macOS Apple Silicon**：mactop バックエンド経由で総 SoC 電力（CPU + GPU + ANE）を非負の値で表示。`pmset` からのバッテリー健全度と残り時間も表示。
- **Linux**：バッテリーデータは `systeminformation` を経由せず、`/sys/class/power_supply` から直接読み取ります。健全度は、同じ基準で換算した満充電容量と設計容量の比です。電力は `POWER_NOW` から取得し、この値がない、または 0 の場合は `CURRENT_NOW × VOLTAGE_NOW` で算出します。バッテリーノードが電力を報告しない機種では、電力は 0 と表示されます。

- **符号付き表示**：正の値は充電中、負の値は放電中
- **0W 基準線**：点線で常に 0W の位置を示します
- **5 サンプル移動平均**で Windows バックエンドの測定値を安定させます
- **健全度パーセンテージ**：現在の満充電容量と設計容量の比率
- **状態検出**：充電中 / 放電中 / 満充電 / アイドル

### フォーマットの一貫性

すべてのフォーマットされた値（%、W、°C、GHz、バイトレート）は、3 つの設定項目に共通して従います：

- `showSpace`：数値と単位の間にスペースを入れるかどうか
- `singleUnit`：単位を最初の文字に省略（K、M、G）
- `significantDigits`：メトリクスごとの有効桁数

これらの設定はステータスバーと Webview の両方に適用されます。

### CPU パフォーマンス

- **Windows**：タスクマネージャーと同じ PDH カウンター（`% Processor Utility`）を使用して、正確な CPU 使用率を取得。CPU 周波数は `% Processor Performance` から動的に読み取り、ターボブーストや省電力状態の変化をリアルタイムで反映します。
- **Linux**：`/proc/stat` に基づく非ブロッキングの差分計算で、初回のサンプルはキャッシュされます——従来のブロッキング方式と比較して約 30 倍高速。

### クロスプラットフォーム

- ローカル、Remote SSH、WSL 環境で動作
- Go バイナリは Windows（ネイティブパフォーマンス）、mactop は macOS Apple Silicon（SoC メトリクス）、Linux と mactop を使わない macOS は Node.js——内蔵データソースへの切り替えは常にユーザーの明示的な選択であり、自動フォールバックではありません
- 多言語：英語、簡体字中国語、繁体字中国語、日本語

## 設定

すべての設定は `monitor-pro.*` の下にグループ化され、ホットリロードで即座に適用されます。

| 設定                                        | デフォルト     | 説明                                                                                                                                                          |
| ------------------------------------------- | -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `monitor-pro.metrics.*`                     | 上表参照       | 各ステータスバーメトリクスのオン/オフ                                                                                                                         |
| `monitor-pro.metricsOrder`                  | —              | ステータスバー項目の順序（パネルのカード順には影響しません）                                                                                                  |
| `monitor-pro.mactop.enabled`                | `true`         | macOS の mactop バックエンド（SoC メトリクス）とインストール提案を有効化。有効中は起動に失敗してもフォールバックせず収集を停止                                |
| `monitor-pro.refresh-interval`              | `2000` ms      | ポーリング間隔（500〜30000ms）                                                                                                                                |
| `monitor-pro.unitSystem`                    | `binary`       | `binary`（KiB/MiB）または `decimal`（kB/MB）                                                                                                                  |
| `monitor-pro.showSpace`                     | `false`        | 数値と単位の間にスペースを入れる                                                                                                                              |
| `monitor-pro.singleUnit`                    | `false`        | 単位を最初の文字に省略（K、M、G）                                                                                                                             |
| `monitor-pro.significantDigits`             | メトリクスごと | 有効桁数（1〜6）                                                                                                                                              |
| `monitor-pro.uptimeFormat`                  | `auto`         | カスタムフォーマット、`{d}` `{h}` `{m}` `{s}` をサポート                                                                                                      |
| `monitor-pro.resourceUsage.charts`          | —              | グラフ/カードの有効化・表示・色設定（`osDistro` `uptime` `diskSpace` を含む）                                                                                 |
| `monitor-pro.resourceUsage.chartsOrder`     | `[]`           | パネルのカード順。`[]` は組み込みの順序を使い、挙げたカードが記載順に先頭へ並び、一覧にないカードは組み込みの順序でその後に続きます。不明な ID は無視されます |
| `monitor-pro.resourceUsage.samplingPoints`  | `60`           | グラフ履歴ポイント数（10〜500）                                                                                                                               |
| `monitor-pro.resourceUsage.diskSpaceMounts` | `["all"]`      | ディスク容量カードのマウントフィルター                                                                                                                        |
| `monitor-pro.diskSpace`                     | `["/", "C:"]`  | ステータスバーのディスク容量マウントフィルター                                                                                                                |

## スクリーンショット（0.6.0 以前、現在のバージョンでも互換性あり）

![Screenshot 0](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/screenshot0.png)
![Screenshot 1](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/screenshot1.png)
![Screenshot 2](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/screenshot2.png)

## システム要件

- VS Code 1.104+
- Windows 10/11 はネイティブ Go バックエンドを使用。Apple Silicon はデフォルトで mactop、Linux と Intel Mac は内蔵データソースを使用
- macOS 12+ Apple Silicon（オプション）：SoC メトリクス用に [mactop](https://github.com/metaspartan/mactop)（v2.1.4+）を Homebrew でインストール（`brew install mactop`）。mactop が未インストールで設定が有効な場合、VS Code を起動するたびに自動インストールを提案します。「自動インストール」は Homebrew コマンドを実行し、「閉じる」はそのセッションだけメトリクスを無効のままにして次回の起動時に再度提案し、「今後表示しない」は `monitor-pro.mactop.enabled: false` を保存して以降は内蔵データソースを使用します。mactop が有効な間は、起動に失敗するとフォールバックせず収集を停止します。失敗通知には内蔵データソースへの切り替えボタンがあります

## 開発

[CONTRIBUTING.md](./CONTRIBUTING.md) を参照

### クイックスタート

```bash
pnpm install
pnpm run compile
```

### コマンド

| コマンド                            | 説明                                            |
| ----------------------------------- | ----------------------------------------------- |
| `pnpm run lint`                     | TypeScript コードのリント                       |
| `pnpm run go:test`                  | Go バックエンドのテストを実行                   |
| `pnpm run go:vet`                   | Go 静的解析を実行                               |
| `pnpm run go:build:win32-x64`       | Windows x64 Go バイナリをクロスコンパイル       |
| `pnpm run go:build:win32-arm64`     | Windows ARM64 Go バイナリをクロスコンパイル     |
| `pnpm run package:vsix:universal`   | ユニバーサル VSIX をパッケージ化（macOS/Linux） |
| `pnpm run package:vsix:win32-x64`   | Windows x64 VSIX をパッケージ化                 |
| `pnpm run package:vsix:win32-arm64` | Windows ARM64 VSIX をパッケージ化               |
| `pnpm run gen-l10n`                 | ソースからローカライゼーションファイルを再生成  |
| `pnpm run l10n:check`               | l10n バンドルがソースと一致するか検証           |
| `pnpm run l10n:parity`              | ロケール間のキー一致を検証                      |

## インスピレーションと謝辞

### インスピレーション

- [vscode-resource-monitor](https://github.com/chneau/vscode-resource-monitor)
- [resmon](https://github.com/Njanderson/resmon)

### 謝辞

- [TrafficMonitor](https://github.com/zhongyang219/TrafficMonitor)：その PDH クエリライフサイクル（常駐ハンドル、ベースライン収集、更新ごとに 1 回の収集）を採用し、Windows Go バックエンドの CPU 使用率監視に用いることで、読み取り値がタスクマネージャーと完全に一致するようにしています。

## フィードバック

問題や機能リクエスト：[Issue を作成](https://github.com/nexmoe/vscode-monitor-pro/issues)

## サポート

[GitHub](https://github.com/nexmoe/vscode-monitor-pro) でスターを付けていただくか、[VS Code マーケットプレイス](https://marketplace.visualstudio.com/items?itemName=nexmoe.monitor-pro&ssr=false#review-details) でレビューをお願いします！
