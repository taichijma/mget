# AGENTS.md

本文件面向在本仓库中修改代码的 AI 助手和开发者。**使用** `mget` 整理媒体资料的流程见 [SKILL.md](SKILL.md)，用户文档见 [README.md](README.md)。

`mget` 是一个 Go 命令行工具：从 TMDB 读取元数据，在本地媒体文件旁写入 Emby/Kodi 可读取的 NFO 和图片。

## 常用命令

| 命令 | 作用 |
| --- | --- |
| `make test` | 运行全部单元测试和端到端测试（离线，不访问真实网络） |
| `make race` | 带竞态检测运行测试 |
| `make lint` | `gofmt` 检查、`go vet`、`staticcheck` |
| `make check` | CI 实际执行的内容（`lint` + `race`），提交前运行 |
| `make golden` | 有意修改 NFO 输出后重新生成 golden 文件，并审阅 diff |
| `make build` | 构建到 `bin/mget` |
| `make dist` | 交叉编译 Linux/macOS/Windows 二进制到 `dist/` |

Go 版本以 `go.mod` 为准（1.22+）。不要为了运行测试设置 `TMDB_API_KEY`，测试不需要它。

## 架构

```
cmd/mget            入口：信号处理 + cli.Run
internal/cli        cobra 命令树；解析参数、组装依赖、格式化输出（唯一知道 stdout/stderr 的包）
internal/fetch      编排：TMDB 数据 + 本地文件 → plan.Plan（只做规划，从不写文件）
internal/plan       Plan / Executor / Report：跳过判断、dry-run、写 NFO、并发下载
internal/tmdb       TMDB v3 客户端、响应类型、图片选择
internal/nfo        NFO XML 渲染（纯函数，时间由调用方传入）
internal/media      本地剧集扫描与 Emby/Kodi 命名规则（无网络）
internal/config     配置结构、键表、TOML 读写
internal/httpx      共享 HTTP 客户端；重试实现为 http.RoundTripper；错误脱敏
internal/apperr     错误分类与退出码
internal/fsutil     原子写文件
internal/parallel   有界、保序的泛型并发 Map
internal/tmdbtest   测试专用：内嵌 TMDB 响应样本 + 假 TMDB/图片 CDN 服务器
```

依赖方向只能自上而下：

- `cli` → `fetch`、`plan`、`tmdb`、`config`、`httpx`
- `fetch` → `tmdb`、`nfo`、`media`、`plan`、`parallel`
- `nfo` → `tmdb`（只用类型和 `ImageURL`）
- `apperr`、`fsutil`、`parallel` 是叶子包，不依赖其他内部包
- 任何包都不得导入 `cli`；生产代码不得导入 `tmdbtest`

设计要点：

- **规划与执行分离。** `fetch.Planner` 只产出 `plan.Plan`；`plan.Executor` 统一处理已存在跳过、`--dry-run`、写入和下载。新增输出文件时只改规划，不要在 `fetch` 里直接写盘。
- **接口定义在使用方。** `fetch.Source` 是 `fetch` 需要的 TMDB 能力，`plan.Downloader` 是下载能力；测试用假实现替换它们。
- **外部依赖全部注入。** `cli.Env` 注入 stdout/stderr、环境变量、时钟和 HTTP transport；`config.Store` 注入路径和 `Getenv`。不要在业务代码里直接读 `os.Getenv`、`time.Now` 或 `os.Stdout`。
- **context 贯穿。** 所有网络调用第一个参数是 `context.Context`；Ctrl-C 会取消进行中的请求，原子写保证不留下半截文件。

## 不可破坏的契约

修改以下任何一项都需要同时更新 README，并在 PR 中明确说明：

1. **退出码**（`internal/apperr`）：`0` 成功、`1` 未找到、`2` 网络/TMDB API 错误或用法错误、`3` 配置错误、`4` 文件系统错误、`5` 部分文件失败。错误要在产生处用 `apperr.New` / `apperr.Wrap` 分类；未分类的错误退出码为 `1`。
2. **输出通道**：stdout 只输出机器可读结果（`search` 的 JSON、`--format json`、`config get/list/path`）；进度和日志一律写 stderr。
3. **JSON 结构**：`search` 输出 `results[]`（`id`、`title`、`original_title`、`year`、`overview`、`poster_url`、`vote_average`）和 `total_results`；`fetch --format json` 输出 `id`、`title`、`files_written`、`files_skipped`、`errors`，dry-run 时另有 `files_planned`。空列表必须是 `[]` 而不是 `null`。
4. **密钥安全**：API key 不得出现在日志、错误信息或 NFO 中。网络错误必须经过 `httpx.Redact`；`config set` 只读写文件本身，从不把 `TMDB_API_KEY` 环境变量写入磁盘；配置文件权限为 `0600`。
5. **文件安全**：默认跳过已存在的文件，只有 `--force` 或 `defaults.overwrite=true` 才覆盖；所有写入经 `fsutil` 原子替换；媒体文件权限为 `0644`（受 umask 影响）。
6. **NFO 确定性**：相同输入和时间必须产生逐字节相同的输出，golden 测试依赖这一点。

## 常见改动

**新增配置项**：在 `config.Config` 加字段（带 `toml` tag），在 `Default()` 设默认值，在 `internal/config/keys.go` 的 `keys` 表加一项（名称、帮助、`get`/`set`）。`config list`、帮助文本、补全和往返测试会自动覆盖新键。最后更新 README 的配置表。

**新增 NFO 字段**：先确认 `tmdb` 类型中有该字段（没有就加到 `types.go`，并在 `internal/tmdbtest/testdata/` 对应样本中补数据），再在 `internal/nfo/nfo.go` 中输出，运行 `make golden`，审阅 `internal/nfo/testdata/*.nfo` 的 diff 后一起提交。

**新增 TMDB 请求**：在 `tmdb.Client` 加方法，复用 `c.get`（它负责鉴权、404 → 未找到、错误信息提取）。如果 `fetch` 需要它，同时扩展 `fetch.Source` 接口和 `fetch_test.go` 中的 `fakeSource`。

**新增图片类型**：在 `fetch.go` 的 `artworks` 表和 `planArtwork` 的来源映射中各加一项；命名规则放在 `media`。

**新增子命令**：在 `internal/cli` 新建文件，构造函数 `newXxxCmd(a *app)`，`RunE` 用 `handler(...)` 包装（保证错误被分类），在 `newRoot` 注册，并在 `cli_test.go` 加端到端用例。

## 测试约定

- 测试永不访问真实网络。端到端测试用 `tmdbtest.Server`：它的 `Transport()` 把发往 `api.themoviedb.org` 和 `image.tmdb.org` 的请求全部路由到本地假服务器。
- 样本命名：API 路径把 `/` 换成 `_`，语言特定版本加 `@<language>`。例如 `tv_1396_season_1@en.json` 对应 `/3/tv/1396/season/1?language=en`；没有语言版本时回退到不带后缀的文件。
- 用 `t.TempDir()` 存放文件，不要写到仓库或系统临时目录的固定路径。
- 重试测试注入 `RetryTransport.Sleep`，不要真的等待退避时间。
- 断言错误时用 `apperr.Is(err, apperr.KindXxx)`，不要比较完整字符串（面向用户的消息除外）。

## 代码风格

- 提交前运行 `make check`；代码必须通过 `gofmt`。
- 导出标识符写文档注释；其他注释只说明代码本身表达不了的约束或原因，不要复述代码。
- 字符串字段用 `""` 表示缺失；只在零值有意义、需要区分“不存在”时用指针（如评分、演员顺序）。
- 不引入全局可变状态；新依赖需要有明确理由，优先使用标准库。
