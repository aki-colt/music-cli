# Music CLI

跨平台音乐 CLI。核心使用 Go 标准库，拆分目录查询、平台标签、个人音乐库、历史和认证。核心不保存歌曲目录，不内置本地数据，也不会自动登录或写入账号。不同平台可以只实现自己支持的能力。

## 构建和运行

需要 Go 1.22 或更高版本；无第三方 Go 模块。

```sh
go test ./...
go vet ./...
go build -o music ./cmd/music
./music --help
./music --json platforms list
```

## 命令速查

全局：`--json` 输出机器可读的 v1 JSON；`--provider <平台>` 指定平台。由 ID 已能确定平台时可省略；配置多个平台时，不能推断的命令需要明确指定。可分页命令接受 `--limit 1..100` 和 `--cursor <上一页游标>`。

| 命令 | 语义 |
| --- | --- |
| `platforms list` | 列出已注册平台及各项能力状态 |
| `catalog search <关键词>` | 平台目录搜索，返回带命名空间的精确曲目 ID |
| `tracks get <track-id>` | 精确版本详情，可用时返回同一作品的其他版本及平台标签 |
| `tags list` / `tags get <tag-id>` | 读取平台标签；没有修改、贴标签命令 |
| `tags search <tag-id>… --mode all\|any` | 同平台按标签 ID 匹配，逐条返回实际命中的标签 |
| `discover related <track-id> [--include-known]` | 从一个精确版本发现候选，不替用户保存 |
| `collections list --scope all\|mine\|saved\|likes` | 区分我创建、我收藏和喜欢；是否可写由平台决定 |
| `collections entries <collection-id>` | 查条目及其确切曲目版本 |
| `collections find-track <track-id> [--collection-id <id>]` | 用精确曲目 ID 查所在收藏，可限定单个集合 |
| `collections create <名称> [--dry-run]` | 显式创建自有集合 |
| `collections add\|remove <collection-id> <track-id> [--dry-run]` | 显式修改曲目是否存在，不自动替换同名版本 |
| `likes list` / `likes status <track-id>` | 读取喜欢列表或某个精确版本的状态 |
| `likes add\|remove <track-id> [--dry-run]` | 显式更新单曲喜欢状态 |
| `history recent\|top [--since <日期或 RFC3339>]` | 最近播放事件与排行分别建模，不用排行冒充历史 |
| `taste snapshot [--since <日期或 RFC3339>]` | 从可用真实信号生成口味摘要 |
| `auth status` / `auth begin` | 查询认证状态或启动平台授权交接；无凭据收集命令 |

## 接口契约

- `api/v1` 定义结果、错误、ID、分页和能力状态。`provider` 将目录、只读标签、收藏读取、显式写入、历史、发现、口味与认证定义为独立接口；可按需注册。
- 名称不作为操作键。ID 形如 `netease:track:123`，由平台、类型和原始 ID 组成。需要多个 ID 的命令拒绝跨平台输入。平台未知的曲目版本、日期、归并关系保持 `null`。
- 有效空结果用 `items: []`。嵌入详情的能力不支持或需授权时分别用 `status: "unsupported"`、`"requires_auth"`，且 `items: null`。顶层命令返回对应结构化错误，不把不可用说成没有结果。
- 分页结果为 `{items, next_cursor}`。游标为不透明字符串，仅适用于对应查询和平台；末页为 `null`。
- `--json` 成功响应只写 stdout，形如 `{"schema_version":1,"ok":true,"command":"platforms.list","data":{"items":[],"next_cursor":null}}`。失败只写 stderr，`ok:false` 及 `error:{code,message,details}`。
- 退出码：0 正常；2 输入问题；3 找不到；4 不支持、未配置、需授权或只读；5 上游、限流或内部错误。脚本应分支判断稳定的 `error.code`，不要匹配错误文本。
- 写入接口表达最终状态。同一确切目标的重复操作必须无副作用；`--dry-run` 不写。无法在不写的情况下确定结果时 `would_change` 为 `null`，不得猜测。

初始框架不配置任何音乐平台。`platforms list` 返回空配置；目录、标签和账号操作报 `NOT_CONFIGURED`，而非返回假数据。
