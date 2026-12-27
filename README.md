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

从 `brief` 开始，查看近期游玩、成就和截图的本地线索。若 Steam 装在自定义位置，可用 `--root` 指定包含 `userdata` 的 Steam 根目录。若有多个本地账号且无法自动选定，可用 `--account` 指定 `userdata` 下的数字账号目录名。

| 想做什么 | 命令 |
| --- | --- |
| 查看本地数据概况 | `steamlog overview` |
| 找游戏及 App ID | `steamlog games --query "星港巡航"` |
| 找缺少游玩证据的本地候选 | `steamlog games --unplayed` |
| 查看单款游戏的记录 | `steamlog game 4242000001` |
| 查看最近玩过的游戏 | `steamlog recent` |
| 查看最近解锁的成就 | `steamlog achievements --since 7d` |
| 查看某款游戏的截图时间 | `steamlog screenshots --game 4242000001` |
| 按时间查看本地活动 | `steamlog timeline` |

表中的游戏名和 App ID 均为虚构示例。成就也可用 `--game` 过滤。截图命令仅在显式传入 `--paths` 时输出文件路径。筛选和分页选项见各子命令的 `--help`。

## 如何理解结果

- 本机同步数据可能过时或不完整。未知字段可能为 `null` 或省略，空列表只表示此次查询没有找到相符的本地记录。
- 受保护的许可缓存无法用于核验购买状态。`games --unplayed` 只筛出缺少游玩证据的本地候选。零分钟与未知是两种状态，购买状态和可玩性需在 Steam 中确认。
- 最近游玩时间只提供一个时间点。总时长和近两周时长是汇总值，本机记录可能缺少逐次会话或成就解锁明细。成就和截图时间可作为进度线索，剧情进度仍需向玩家确认。

供 AI 助手使用的说明见 [steamlog 技能](skills/steamlog/SKILL.md)。

[MIT 许可证](LICENSE)
