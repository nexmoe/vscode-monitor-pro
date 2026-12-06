# Monitor Pro

[github-shield]: https://img.shields.io/github/stars/nexmoe/vscode-monitor-pro?style=social
[github-url]: https://github.com/nexmoe/vscode-monitor-pro

[![Github Repo][github-shield]][github-url]

[vscode-url]: https://marketplace.visualstudio.com/items?itemName=nexmoe.monitor-pro

[![VSCode Installs](https://img.shields.io/badge/install-20k+-green?logo=visual-studio-code)][vscode-url]

English | [简体中文](./README_zh-cn.md) | [繁體中文](./README_zh-tw.md) | [日本語](./README_ja.md)

Monitor Pro is a real-time system resource monitoring tool that works directly in the VS Code status bar and a dedicated Webview panel. The extension was designed from the start for cross-platform monitoring of both local and remote development machines, with complete implementations on local systems, Remote SSH, and WSL.

A **hybrid architecture** gives each platform the most suitable data source: a native Go binary on Windows bypasses PowerShell/WMI overhead, collecting data over 10x faster than `systeminformation`; macOS Apple Silicon machines use [mactop](https://github.com/metaspartan/mactop) (when enabled) for SoC-level metrics (CPU/GPU/ANE power, temperature) via a Prometheus HTTP endpoint; Linux and macOS without mactop use the Node.js (`systeminformation`) data source. On Windows, the same Go backend also reads whole-card GPU utilization and dedicated VRAM through PDH/DXGI, independent of the GPU vendor. Data sources are never switched silently: while mactop is enabled, a failed start stops collection, and switching to the built-in source is an explicit choice offered in the failure notification.

> [!WARNING]
>
> **Breaking Change 0.7.0**
>
> The status bar now defaults to CPU, Memory, and Battery only. Other metrics (Network, CPU Temperature, CPU Speed, Uptime, Disk I/O, Disk Space, OS Distro) must be enabled manually in VS Code settings under `monitor-pro.metrics.*`.
>
> Rationale: with the new Resource Usage Webview, most metrics display better in their dedicated panel. Keeping the status bar lean avoids clutter for new users.

## What's new

- **macOS Apple Silicon (mactop)**: an optional [mactop](https://github.com/metaspartan/mactop) backend provides SoC-level metrics — CPU/GPU/ANE power, temperature and GPU usage. On first run the extension offers a one-click `brew install mactop`.
- **GPU monitoring**: Windows reads whole-card utilization and dedicated VRAM from the native Go backend (PDH/DXGI, any vendor, no temperature); Linux uses NVIDIA `nvidia-smi` and Apple Silicon uses mactop, which also provide temperature. Charts cover usage, temperature and VRAM, with a per-GPU array view.
- **Power in watts**: Windows shows signed battery net power; Apple Silicon shows total SoC power. A dashed 0W reference line and a 5-sample moving average keep readings stable.
- **Per-core CPU views**: the CPU usage and temperature cards can switch to a per-core grid.
- Plus a batch of fixes: theme-aware chart colors, macOS 27 battery health, and mactop shutting down when the last VS Code window closes.

## 0.7.0 Major Update Overview

Side panel monitoring view:

![Side panel monitoring view](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image.png)

CPU speed, Disk and other info:

![CPU speed, Disk and other info](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-1.png)

Auxiliary panel fullscreen view:

![Auxiliary panel fullscreen view](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-2.png)

Main panel view:

![Main panel view](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-3.png)

Bottom panel sidebar view:

![Bottom panel sidebar view](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-4.png)

Theme adaptive — Dark:

![Theme adaptive — Dark](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-5.png)

Bar chart demo:

![Bar chart demo](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-6.png)

l10n — Japanese source:

![l10n — Japanese source](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-7.png)

l10n — Chinese, battery level, health and power:

![l10n — Chinese, battery level, health and power](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-8.png)

Discharge and charge chart transition:

![Discharge and charge chart transition](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/image-9.png)

## Features

### Status Bar

14 individually toggleable metrics shown as status bar items with Codicon icons:

| Metric          | Default | Icon                                | Example                 |
| --------------- | ------- | ----------------------------------- | ----------------------- |
| CPU             | on      | `$(chip)`                           | `73.2%`                 |
| Memory          | on      | `$(pie-chart)`                      | `4.21 / 15.6 GiB`       |
| Battery         | on      | `$(plug)`                           | `85.2% (Charging)`      |
| Swap            | off     | `$(pie-chart)`                      | `2.00 / 8.00 GiB`       |
| Network         | off     | `$(cloud-download) $(cloud-upload)` | `125 KiB/s 2.34 MiB/s`  |
| CPU Temperature | off     | `$(flame)`                          | `52.3°C`                |
| CPU Speed       | off     | `$(dashboard)`                      | `3.81 GHz`              |
| GPU             | off     | `$(circuit-board)`                  | `73.2%`                 |
| GPU Temperature | off     | `$(lightbulb-sparkle)`              | `52.3°C`                |
| GPU Memory      | off     | `$(layers)`                         | `11.2 / 24 GiB`         |
| Uptime          | off     | `$(clock)`                          | `2d 14h 32m`            |
| Disk I/O        | off     | `$(log-in) $(log-out)`              | `50.2 MiB/s 12.1 MiB/s` |
| Disk Space      | off     | `$(database)`                       | `/ 45.2% 120/256 GiB`   |
| OS Distro       | off     | —                                   | `Ubuntu 22.04`          |

> GPU metrics come from the Windows Go backend (PDH/DXGI, any vendor: utilization and dedicated VRAM, no temperature), NVIDIA `nvidia-smi` on Linux, or the mactop backend on Apple Silicon; they hide automatically otherwise. GPU Memory needs both halves of the reading: the Windows backend takes the capacity from DXGI and the usage from the PDH memory counters, and the card stays hidden when either one is unavailable; the mactop integrated-GPU backend exposes no VRAM at all.
>
> Without swap space the Swap card is hidden and the status bar item is left empty.
>
> On Windows, network rates describe the interface that carries the system's IPv4 default route; the backend samples only that interface: with no default route the rate is 0 B/s instead of another adapter's, and traffic on VPN, virtual, or secondary adapters is not counted.

### Resource Usage Webview

A dedicated side panel with live line/bar charts for 14 metrics: CPU, Memory, Swap, Network (Down/Up), Disk (Read/Write), Battery, Battery Power / SoC Power, CPU Temperature, CPU Speed, GPU, GPU Temperature, GPU Memory. On macOS Apple Silicon with the mactop backend, the power chart switches to SoC Power mode, showing total chip power consumption (CPU + GPU + ANE). Swap is enabled in the panel by default; its status bar item has to be turned on separately.

Each chart features:

- Live 2D canvas rendering with gradient fill and Bézier curves
- Auto-scaling Y-axis; the current scale maximum is labeled with an `↑` prefix
- Toggle between line and bar view; the choice is saved as that card's default in `resourceUsage.charts.<id>.view`, and only the card you touched is written
- **Drag to reorder**: hovering a card title reveals a drag handle; hold the title area to drag the card to another position. The new order is saved to your user settings (`resourceUsage.chartsOrder`) as soon as you drop it, so it survives reopening the panel and restarting VS Code
- **Per-core / per-card array view**: CPU Usage, CPU Temperature, GPU, GPU Temperature, and GPU Memory cards can switch to a grid of colored bars — one per CPU core (`C0`, `C1`, …) or per GPU (`G0`, `G1`, …) — showing each item's utilization / temperature / memory. Hovering a GPU cell reveals the card model (and used/total memory for the GPU Memory view). This view is never saved: reopening the panel or changing any of the panel's settings brings the card back to its saved line or bar view, and when the per-item data is not available (a single GPU, for example) the card falls back to the line view.
- Subtitle: battery health, charge/discharge state, speed range
- 10–500 configurable history points

GPU charts are enabled by default and automatically hidden when no GPU data source is available (the Windows Go backend, NVIDIA `nvidia-smi` on Linux, or the mactop backend on Apple Silicon). The per-GPU array view only appears with more than one GPU.

Uptime, OS distro, and disk space are cards in the same sequence as the charts, not a separate block pinned below them: they render last by default and can be dragged to any position. Only the disk space card draws a progress bar, one per mount point; uptime and OS distro are plain text.

These cards still belong to the `resourceUsage.charts` configuration and can be toggled via `charts.osDistro.enabled` / `charts.uptime.enabled` / `charts.diskSpace.enabled` (enabled by default). Hovering a disk row shows that mount point with its used, total, and free capacity.

Card order and status bar order are independent: `monitor-pro.metricsOrder` only reorders status bar items, while `monitor-pro.resourceUsage.chartsOrder` only reorders panel cards.

Dragging requires a mouse — the panel uses the browser's native drag and drop, which touch gestures do not trigger; on a touch screen, set `resourceUsage.chartsOrder` directly.

### On-Demand Querying

Disabled metrics are **never queried** — collection is driven entirely by what is enabled. The actual data source call (`systeminformation` on macOS/Linux, the Go backend on Windows) only fetches the dimensions currently in use:

- Status bar `monitor-pro.metrics.*` toggles and Webview `resourceUsage.charts.*.enabled` are merged into a single enabled set.
- Unused `SI.*` calls and unused Go collection groups (CPU / Memory / Disk / Network / Host / Battery / GPU) are skipped entirely, not fetched-and-filtered.
- This keeps the refresh cycle lightweight when only a few metrics are shown. Changing any toggle makes collection adapt on the next tick via hot-reload.

Two exceptions: once any window enables a GPU metric, the Windows backend keeps sampling it until the process exits; and the mactop backend ignores the enabled set because its `/metrics` endpoint returns a fixed metric set.

### Battery / SoC Power Monitoring

Monitor Pro reports real-time power consumption in watts across two modes:

- **Windows**: Battery net power (positive for charging, negative for discharging) via the native Go backend.
- **macOS Apple Silicon**: Total SoC power (CPU + GPU + ANE) via the mactop backend, shown as a non-negative value. Also includes battery health and time remaining from `pmset`.
- **Linux**: Battery data comes directly from `/sys/class/power_supply` instead of `systeminformation`. Health is full-charge capacity over design capacity, both converted on the same basis, and power comes from `POWER_NOW`, or `CURRENT_NOW × VOLTAGE_NOW` when it is absent or zero. On machines whose battery node does not report power, the reading is 0.

- **Signed values**: positive for charging, negative for discharging
- **Zero reference**: a dashed guideline always marks 0W
- **5-sample moving average** for stable readings on the Windows backend
- **Health percentage**: ratio of current full capacity to design capacity
- **State detection**: Charging / Discharging / Full / Idle

### Formatting Consistency

All formatted values (%, W, °C, GHz, byte rates) uniformly respect three configuration options:

- `showSpace`: whether to insert a space between number and unit
- `singleUnit`: abbreviate units to first letter (K, M, G)
- `significantDigits`: per-metric significant digits

These settings apply to the status bar and Webview alike.

### CPU Performance

- **Windows**: Uses the same PDH counters as Task Manager (`% Processor Utility`) for accurate CPU readings. CPU frequency is read dynamically via `% Processor Performance`, reflecting actual turbo boost and power-saving states in real time.
- **Linux**: Non-blocking delta-based calculation from `/proc/stat` with cached initial values — 30x faster than traditional blocking approaches.

### Cross-Platform

- Works in local, Remote SSH, and WSL environments
- Go binary for Windows (native performance); mactop for macOS Apple Silicon (SoC metrics); Node.js on Linux and macOS without mactop — switching to it is always an explicit user choice, never an automatic fallback
- Multi-language: English, Simplified Chinese, Traditional Chinese, Japanese

## Configuration

Settings are grouped under `monitor-pro.*` and apply instantly via hot-reload.

| Setting                                     | Default       | Description                                                                                                                                        |
| ------------------------------------------- | ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `monitor-pro.metrics.*`                     | varies        | Toggle each status bar metric on/off                                                                                                               |
| `monitor-pro.metricsOrder`                  | —             | Reorder status bar items only; panel cards are unaffected                                                                                          |
| `monitor-pro.mactop.enabled`                | `true`        | Enable the macOS mactop backend (SoC metrics) and its install prompt; while enabled, a failed start stops collection rather than falling back      |
| `monitor-pro.refresh-interval`              | `2000` ms     | Polling interval (500–30000ms)                                                                                                                     |
| `monitor-pro.unitSystem`                    | `binary`      | `binary` (KiB/MiB) or `decimal` (kB/MB)                                                                                                            |
| `monitor-pro.showSpace`                     | `false`       | Space between number and unit                                                                                                                      |
| `monitor-pro.singleUnit`                    | `false`       | Abbreviate unit to first letter (K, M, G)                                                                                                          |
| `monitor-pro.significantDigits`             | per-metric    | Significant digits (1–6) per metric                                                                                                                |
| `monitor-pro.uptimeFormat`                  | `auto`        | Custom format with `{d}`, `{h}`, `{m}`, `{s}`                                                                                                      |
| `monitor-pro.resourceUsage.charts`          | —             | Chart/card enable/view/color per metric (incl. `osDistro`, `uptime`, `diskSpace`)                                                                  |
| `monitor-pro.resourceUsage.chartsOrder`     | `[]`          | Panel card order; `[]` keeps the default order, listed cards come first, and cards not listed follow in the default order; unknown ids are ignored |
| `monitor-pro.resourceUsage.samplingPoints`  | `60`          | Chart history length (10–500)                                                                                                                      |
| `monitor-pro.resourceUsage.diskSpaceMounts` | `["all"]`     | Mount filter for disk space card                                                                                                                   |
| `monitor-pro.diskSpace`                     | `["/", "C:"]` | Mount filter for status bar                                                                                                                        |

## Screenshots (pre-0.6.0, still compatible with the current version)

![Screenshot 0](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/screenshot0.png)
![Screenshot 1](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/screenshot1.png)
![Screenshot 2](https://raw.githubusercontent.com/nexmoe/vscode-monitor-pro/refs/heads/main/assets/screenshot2.png)

## Requirements

- VS Code 1.104+
- Windows 10/11 for the native Go backend; Apple Silicon uses mactop by default, and Linux and Intel Macs use the built-in data source
- macOS 12+ Apple Silicon (optional): [mactop](https://github.com/metaspartan/mactop) via Homebrew (v2.1.4+) for SoC metrics (`brew install mactop`). While mactop is missing and the setting is on, every activation offers to auto-install it: `Auto install` runs the Homebrew command, `Dismiss` leaves metrics off for that session and the prompt returns on the next activation, and `Don't show again` persists `monitor-pro.mactop.enabled: false` so later activations go straight to the built-in source. While mactop is enabled, a failed start stops collection rather than falling back; the failure notification offers a one-click switch to the built-in source

## Developing

See [CONTRIBUTING.md](./CONTRIBUTING.md)

### Quick Start

```bash
pnpm install
pnpm run compile
```

### Commands

| Command                             | Description                               |
| ----------------------------------- | ----------------------------------------- |
| `pnpm run lint`                     | Lint TypeScript sources                   |
| `pnpm run go:test`                  | Run Go backend tests                      |
| `pnpm run go:vet`                   | Run Go vet                                |
| `pnpm run go:build:win32-x64`       | Cross-compile Go binary for Windows x64   |
| `pnpm run go:build:win32-arm64`     | Cross-compile Go binary for Windows ARM64 |
| `pnpm run package:vsix:universal`   | Package universal VSIX (macOS/Linux)      |
| `pnpm run package:vsix:win32-x64`   | Package Windows x64 VSIX                  |
| `pnpm run package:vsix:win32-arm64` | Package Windows ARM64 VSIX                |
| `pnpm run gen-l10n`                 | Regenerate l10n bundle from source        |
| `pnpm run l10n:check`               | Verify l10n bundles match the source      |
| `pnpm run l10n:parity`              | Verify locale key parity                  |

## Inspiration & Acknowledgments

### Inspiration

- [vscode-resource-monitor](https://github.com/chneau/vscode-resource-monitor)
- [resmon](https://github.com/Njanderson/resmon)

### Acknowledgments

- [TrafficMonitor](https://github.com/zhongyang219/TrafficMonitor): Adopted its PDH query lifecycle pattern (persistent handle + baseline collection + single collection per tick) for the Windows Go backend CPU monitoring, ensuring readings match Task Manager exactly.

## Feedback

Issues and feature requests: [github.com/nexmoe/vscode-monitor-pro/issues](https://github.com/nexmoe/vscode-monitor-pro/issues)

## Support

Please give a star on [GitHub](https://github.com/nexmoe/vscode-monitor-pro) or leave a review on [VS Code Marketplace](https://marketplace.visualstudio.com/items?itemName=nexmoe.monitor-pro&ssr=false#review-details)!
