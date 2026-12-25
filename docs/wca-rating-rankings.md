# WCA 个人评分排行榜

排行榜、选手页和 DIY 榜的世界评分共用同一批 WCA 数据。评分规则见 [Go 评分模块](../src/wca/rating/) 和[前端说明](https://github.com/guojia99/cubing.pro/blob/main/docs/features/detail/wca-player-rating.md)。

## 查询

```text
GET /v3/cube-api/wca/ranks/ratings
GET /v3/cube-api/wca/ranks/ratings?view=groups&scope=country&country=CN&page=1&size=24
GET /v3/cube-api/wca/ranks/ratings?view=allEvents&events=333,222,444&q=2015DUYU01
GET /v3/cube-api/wca/ranks/ratings/status
```

| 参数 | 默认值 | 规则 |
| --- | --- | --- |
| `view` | `overview` | 综合能力 `overview`、项目分组 `groups`、全项目 `allEvents` |
| `scope`、`country` | `world` | `country` 范围必须指定 WCA 国家或地区 ID 或 ISO 代码，例如 `China` 或 `CN`。全球范围省略 `country`。 |
| `events` | 全选 | 仅 `allEvents` 允许。传一个逗号分隔的参数，从 `available_events` 中选至少 3 项且不能重复。传入全部项目等同于省略。 |
| `q` | 空 | 姓名或 WCA ID 片段，最多 32 个字符。完整 WCA ID 直接查主键。 |
| `page`、`size` | `1`、`24` | 页码 1 至 1,000,000，每页 1 至 50 人。 |

得分始终使用世界数据。国家或地区只限制参与排名的人群。自选项目按各项原始分等权平均，缺项计 0。按未取整的总分降序排名，同分并列并跳号，WCA ID 决定同分时的分页次序。搜索只过滤排名结果。未评级者仅在搜索时出现，`rank` 为 0。受限选手不进入快照。

接口直接返回 JSON。分页结果包含规范化的查询参数、`total`、`data` 和下表中的状态字段。每个 `data` 元素包含 `rank`、`wca_id`、`name`、`country_id`、`country_iso2`、`points`（0 到 27 的原始分）、`score`（等级序号）、`grade`（等级名称）、`display_points`（显示积分）和 `breakdown`。`breakdown.overview`、`groups`、`events` 分别给出 8 个维度、9 个分组和项目的 `key`、`points`、`score`。自选时 `events` 只返回选中的轴。标准全项目保留 FTO 展示轴，项目选择器以 `available_events` 为准。

## 数据日期与发布状态

| 字段 | 含义 |
| --- | --- |
| `status` | `pending` 等待首次同步，`building` 正在构建，`ready` 已发布，`failed` 更新失败 |
| `as_of`、`pending_as_of` | 已发布与待更新的 WCA 导出 UTC 日期。页面上的数据日期使用 `as_of`。 |
| `score_version`、`built_at` | 已发布算法版本和构建完成的 UTC 时间 |
| `row_count`、`available_events` | 快照人数（含未评级选手）和可选项目 ID 列表 |

`/status` 只返回状态字段。有可用快照时，构建中或更新失败仍返回 200 和上一版的日期。首次构建完成前，两个接口均返回 503 和状态，客户端可重试。查询参数不合法返回 400，数据库查询异常返回 503。

## 同步与维护

1. 使用已有的自动同步或 `sync_wca` 命令。同步进程先发布 `wca.txt`，随后在 MySQL 命名锁 `wca_rating_sync` 下检查评分表。导出日期、算法版本相同且六张固定表齐全的成功快照会直接复用。失败或中断后下次同步会重试。评分异常记录在日志中，普通 WCA 同步仍可成功。
2. 构建进程在独立库 `wca_rating_YYYYMMDD_ratingv1_<时间戳>` 中预载项目统计、比赛日期及锦标赛信息，一个工作线程按 WCA ID 每批处理 512 人。每批读单次、平均与历史成绩，按轮次读取有序尝试，批量写入 `scores` 和压缩的 `details`。MySQL 8 的 `RANK()` 生成三张总榜的世界和国家或地区名次。
3. 新库完成后原子替换与 `wca.txt` 同目录的 `ratings.json`。同步进程和 API 进程必须共享这个目录及同一台 MySQL。清理时保留当前和上一次成功的评分快照以及各自对应的 WCA 库。构建失败不会把未完成的库交给读者。诊断时先查 `/status` 和同步日志，再核对 `ratings.json` 中的库名。
4. 自选榜按快照、项目集合、范围和国家或地区缓存。每个快照最多 8 张自选排名表，访问时清理 24 小时未使用的表，满额后替换最久未使用的一张。自选查询通过该快照的命名锁串行读写，标准榜不等待这把锁。请给同步账号建库和清理权限，给 API 账号原始库读取权限及评分库查询、写入、建表、修改表、建索引和删表权限。

改动评分规则时同步修改 `rating.Version`、前端算法和双方的 `rating-v1.json` 对照样本，样本文件名跟随版本。日期锚定导出日，避免仅因查询时间不同导致活跃度或进步分变化。

## 验证与容量参考

在隔离的 MySQL 8 测试实例上设置 `CUBING_TEST_MYSQL_DSN` 后执行下列命令。MySQL 测试会创建和删除测试库，未配置时跳过。

```sh
go test -mod=mod -race -count=1 ./src/wca/... ./src/api/app/wca ./src/api/app/statistics -run 'Test(Rating|DiyRating|DiyRanking)'
```

2026-12-24 的 WCA 导出包含 719 万轮、3319 万次尝试。一次本地全量构建处理了 306,751 人，其中 305,378 人有综合排名。MySQL 8.0.33 使用 2 GiB 缓冲池，该次构建耗时 7 分 24 秒，Go 进程峰值常驻内存约 56.5 MiB，未计 MySQL。单版固定表和索引约 372 MiB。磁盘还需容纳保留版本、构建中的新库、临时排序及自选缓存。这些数字用于估算容量，实际耗时取决于数据库负载和磁盘性能。
