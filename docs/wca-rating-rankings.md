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
| `q` | 空 | 最多 32 个字符。完整 WCA ID 精确匹配，其他输入用 MySQL `LOCATE` 匹配姓名或 WCA ID 片段。 |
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

### 计算时机

启动服务时加 `-w` / `--sync-wca` 可启用自动同步，默认关闭。启动 15 分钟后首次同步，随后全天每小时检查一次。外部任务也可调用 `sync_wca` 立即执行一次。两种方式都执行 `SyncStatic()`，只需一个同步实例。WCA 原始数据导入并更新 `wca.txt` 后，[`syncStatics()`](../src/wca/sync_static.go) 通过 `syncFns` 调用 `setStaticRatingRankings`。该任务只依赖原始表，与历史排名、领奖台等静态任务的执行顺序无关。

每次同步都会检查 `static_sync_dones`。即便当天的导出已导入，也会补做未完成的静态任务。只有评分任务成功发布后才记录 `setStaticRatingRankings`。已完成的评分任务还会校验导出日、`rating.Version`、发布状态和五张表是否齐全。缺表、算法更新、失败或中断会在下次同步重建。评分异常写入日志，其他静态任务继续执行。

### 表和权限

同步任务直接在对应的 `wca_YYYYMMDD` 库建表。每批读取 512 人的单次、平均和历史成绩，按把次还原每轮尝试。MySQL 8 的 `RANK()` 预先计算三个标准榜的世界和国家或地区名次。

| 表名 | 用途 |
| --- | --- |
| `static_rating_scores` | 选手信息、三项总分及单项原始分 |
| `static_rating_details` | 压缩的雷达图分项明细 |
| `static_rating_rank_overview` | 综合能力排名 |
| `static_rating_rank_group_total` | 项目分组排名 |
| `static_rating_rank_all_events` | 全项目排名 |

同步账号沿用 WCA 导入和清理权限，需要能在 WCA 库中建表、改表、建索引、重命名和删表。排行榜 API 只需要对所用的 WCA 数据和评分表有 `SELECT` 权限。

### 自选项目查询

每个 API 进程首次查询某个快照的自选项目时，按 WCA ID 顺序从 `static_rating_scores` 读取选手 ID、国家或地区及单项原始分。行数与 `row_count` 一致后才启用这份数据。读取失败可在下次请求重试。三个标准榜直接读排名表，无需加载单项分数。

自选查询先限定排名范围，再按选中项目的平均分排序。每个进程按范围和规范化后的项目列表缓存最近使用的 8 份排名。同一组合的并发请求共享计算结果，每个快照最多同时计算两份排名。翻页和搜索复用已有排名，只向数据库取当前页的选手信息和明细。完整 WCA ID 在内存中二分查找，片段搜索另向数据库查询匹配的 ID。自选查询无需 MySQL 命名锁或写入缓存表。

### 发布和恢复

同步进程和 API 进程共享 `wca.txt`、`ratings.json` 所在目录及同一 MySQL 实例。每轮访问远端之前，先按 UTC 日期清理前天及更早的 `wca_YYYYMMDD` 库。`wca.txt` 指向的库、同步进程正在查询的库和 `ratings.json` 的 `wca_db` 始终受保护。即使新评分构建失败，API 仍能读取已发布的评分。`previous_wca_db` 仅记录发布历史，超过保留期后可回收对应的库。

如果磁盘已满，先核对两个指针和 MySQL 中的实际库名。缺少 `wca.txt` 时跳过旧库删除，首次导入也不会覆盖已有同名库。指针内容损坏、`wca.txt` 指向不存在的库或删库失败时，同步会报错并停止本轮导入。导入、建索引或写入 `wca.txt` 失败时会尝试删除本轮新建的库，保留原指针。

构建进程持有 `wca_rating_sync` 锁，在同一 WCA 库内写入 `_new` 表。完成后通过一条 `RENAME TABLE` 切换五张表，再原子替换 `ratings.json`。导出库、`score_version` 或 `built_at` 变化时，API 会切换到新快照并重新按需加载自选分数，覆盖同日重建的情况。状态文件发布失败时尝试将旧表改回原名。构建中和计算失败时继续使用已发布的排名。首次发布前可用 `/status` 查看进度。

从同库七张表的版本升级时，先更新所有 API 实例，再更新同步任务。新版 API 可直接读取原有快照，无需迁移或重算。旧版 API 仍依赖 `static_rating_rank_cache` 和 `static_rating_custom`，新版同步任务不再创建或更新这两张表。已有的旧表会随对应的 WCA 库一起清理。

从独立评分库版本升级时，旧的 `rating_db` 指针会被视为待初始化。升级后执行一次 `sync_wca` 或等待下一次自动同步，确认 `/status` 返回 `ready`、日期正确并且 `static_sync_dones` 包含 `setStaticRatingRankings`。首次同库构建完成前排行榜会返回 503。同步任务不会删除旧版单独创建的评分库。

改动评分规则时同步修改 `rating.Version`、前端算法和双方的 `rating-v1.json` 对照样本，样本文件名跟随版本。日期锚定导出日，避免仅因查询时间不同导致活跃度或进步分变化。

## 验证与容量参考

在隔离的 MySQL 8 测试实例上设置 `CUBING_TEST_MYSQL_DSN` 后执行下列命令。MySQL 测试会创建和删除测试库，未配置时跳过。

```sh
go test -mod=mod -race -count=1 ./src/wca/... ./src/api/app/wca ./src/api/app/statistics -run 'Test(Rating|DiyRating|DiyRanking)'
```

使用 2026-12-24 的 WCA 导出在 MySQL 8.0.33（缓冲池 2 GiB）上验证。样本包含 7,194,053 轮成绩和 33,185,145 次尝试。其他静态任务已完成，单次评分任务处理了 306,751 人，其中 305,378 人有综合排名。全量构建耗时 6 分 44 秒，同日再次检查耗时约 14 毫秒。

该次构建的评分表和索引约占 372 MiB。预留磁盘时还应计入保留的 WCA 库、重建期间的新旧两套表和临时排序。

使用同一日期导出的 306,751 人单项分数，在本地对比新旧后端的全球自选查询。下表为单次测量，首页每页 24 人，不含浏览器渲染和客户端网络耗时。测试数据准备时跳过了自选计分无需使用的历史维度计算。

| 查询场景 | 原 MySQL 缓存 | 进程内缓存 |
| --- | ---: | ---: |
| 首次查询 16 项（去掉多盲），含加载单项分数 | 2,221 ms | 363 ms |
| 再次查询相同 16 项 | 44 ms | 2.1 ms |
| 同一组合翻到第 2 页 | 46 ms | 2.6 ms |
| 单项分数已加载，首次查询正阶 | 1,934 ms | 45 ms |
| 单项分数已加载，首次查询异形 | 2,115 ms | 36 ms |

逐条比对 5 组全球排名和 1 组中国排名，共 1,564,278 条记录的 WCA ID、原始分和名次全部一致。单项分数及索引使每个 API 进程的常驻 Go 堆内存增加约 53 MiB，连同 8 份全球排名约增加 90 MiB。切换快照时旧请求可能仍在使用上一版数据，需为临时内存和并发请求留出余量。
