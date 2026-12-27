# steamlog

steamlog 是一个离线、只读的 Steam CLI。它用本机 Steam 已同步的数据回答最近玩过什么、有哪些成就或截图，以及接下来有哪些本地游戏可考虑。默认输出紧凑 JSON，方便终端脚本和 AI 助手使用。无需 API Key。

## 安装

需要 Go 1.24 或更新版本。支持 Linux、macOS 和 Windows。

```sh
go install github.com/lpdink/steamlog@latest
```

从源码检出后，也可在仓库根目录运行 `go install .`。若终端找不到 `steamlog`，将 `go env GOBIN` 显示的目录加入 `PATH`。如果 `GOBIN` 为空，使用 `go env GOPATH` 下的 `bin` 目录。

## 快速开始

```sh
steamlog --help
steamlog brief --help
steamlog brief --since 7d
```

从 `brief` 开始，查看近期游玩、成就和截图的本地线索。若 Steam 装在自定义位置，可用 `--root` 指定包含 `userdata` 的 Steam 根目录。若有多个本地账号且无法自动选定，可用 `--account` 指定 `userdata` 下的数字账号目录名。两个选项都放在子命令之前。

| 想做什么 | 命令 |
| --- | --- |
| 查看本地数据概况 | `steamlog overview` |
| 从最新本地游戏活动回溯七天 | `steamlog brief --anchor latest --since 7d` |
| 找游戏及 App ID | `steamlog games --query "星港巡航"` |
| 找缺少游玩证据的本地候选 | `steamlog games --unplayed` |
| 按完整名称或 App ID 查看单款游戏 | `steamlog game "星港巡航"` 或 `steamlog game 4242000001` |
| 一次查看最多 10 个解锁及其条件 | `steamlog game "星港巡航" --unlock-limit 10 --descriptions` |
| 查看最近玩过的游戏 | `steamlog recent` |
| 查看最近解锁的成就 | `steamlog achievements --since 7d` |
| 查看某款游戏的截图时间 | `steamlog screenshots --game 4242000001` |
| 按时间查看本地活动 | `steamlog timeline` |

表中的游戏名和 App ID 均为虚构示例。`game` 默认展示 3 个解锁，省略描述。`--unlock-limit` 可设为 1 到 100，不影响截图数量。`game` 按名称精确匹配，忽略大小写。名称不完整、重名或未命中时，可用 `games --query` 找 App ID。`achievements`、`screenshots` 和 `timeline` 的 `--game` 接受 App ID。筛选和分页选项见各子命令的 `--help`。

## 如何理解结果

- `overview` 中的 `installed` 和 `with_play_record` 都统计 `games` 与 `unknown_type` 两类记录。
- `brief` 默认从当前时间回溯。`--anchor latest` 以最后游玩、解锁和本地截图中的最新时间为准，只接受 `7d` 等相对跨度。按 `since` 和 `anchor_at` 标明的日期解读，窗口可能早于本周。
- `brief` 空窗时先看 `empty_reason`。`outside_window` 表示最近的带日期证据早于所查窗口，可参照 `latest_available_at` 和 `hint` 回看此前的活动。`no_dated_evidence` 表示本地缓存没有可用的带日期证据。`brief` 的成就和截图预览受 `--since` 限制，`last_unlock_at`、`last_capture_at` 和 `last_played` 则可能早于窗口。
- `last_played` 是单个时间点。总时长和 Steam 缓存的近两周时长都是汇总值，独立于 `--since`。若最后游玩已超过 14 天，非零的近两周时长会显示为 `null`。成就和截图可以提供进度线索，剧情和逐次会话仍需其他证据。
- 本机缓存可能过时或不完整，未知值可能为 `null` 或省略。若条目标记为 `machine_only: true`，表示它仅由本机安装记录发现，未找到所选账号的记录。受保护的许可缓存无法用于核验购买状态。`games --unplayed` 只提供缺少本地游玩证据的候选，`0` 与未知有别，游玩历史、购买状态和可玩性仍需确认。

## 隐私

查询词、游戏名、Steam 根目录和账号目录 ID 可能透露个人信息。通过终端输入时，这些内容可能留在命令历史中。将命令或输出交给助手、日志系统或他人前，先移除无需分享的信息。截图路径只在显式传入 `--paths` 时输出，也可能包含个人信息。

供 AI 助手使用的说明见 [steamlog 技能](skills/steamlog/SKILL.md)。

[MIT 许可证](LICENSE)
