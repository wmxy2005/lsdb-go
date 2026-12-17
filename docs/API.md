# 接口文档 / 数据模型

> 返回 [README](../README.md) ｜ 相关：[部署文档](DEPLOY.md) ｜ [开发文档](DEVELOPMENT.md)
>
> 文中标注「根据代码推测」为依据源码推断，「项目中未明确发现」表示现有代码无对应依据。

## 目录
- [1. 数据模型 / 数据库设计](#1-数据模型--数据库设计)
- [2. 接口文档](#2-接口文档)

---

## 1. 数据模型 / 数据库设计

数据库为 **SQLite**，路径由环境变量 `LSDB_DB_PATH` 配置（在 `backend/` 下运行时默认 `data/test.db`，见 `.env.example`）。数据访问层使用 **GORM**（纯 Go 驱动 `github.com/glebarez/sqlite`，无 CGO 依赖）。
四张表（`user`、`items`、`itemfavi`、`role`）均由 GORM `AutoMigrate` 在启动时自动创建。旧版 camelCase 列名或需补齐 `itemfavi` 唯一索引时，在 `backend/` 执行 `go run scripts/migrate_test_db.go`（默认读取 `.env` 中的 `LSDB_DB_PATH`）。以下字段含义结合 `model.go` 整理。

后端启动迁移还会创建 `items_reference`，并将旧版复合主键升级为 `item_id` 单列主键；同一 `item_id` 的旧关联保留最小 `reference_id`。
schema v14 将关联表统一为 snake_case：`items_match.itemId→item_id`，`items_reference.itemId→item_id`、`referenceId→reference_id`，并删除 `items_match.is_primary` 及旧名称 `isPrimary`。需要重命名的旧列与新列并存时迁移失败并回滚；重复迁移保留记录及其他字段。

schema v15 为已存在的 `items_match` 增加可空 `folder_modified_at TEXT`，并为缺少文件数的旧表补齐可空 `files_inside INTEGER`。历史值、行 ID、重复关联和索引保留；没有匹配表时不创建。启动及关联写入兼容外部重新导入的旧结构。

### 1.1 user（迁移创建，结构明确）
| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | INTEGER PK AUTOINCREMENT | 用户 ID |
| username | TEXT UNIQUE NOT NULL | 用户名（唯一） |
| password_hash | TEXT NOT NULL | bcrypt 哈希 |
| created_at | TEXT | 创建时间（本地时间） |
| updated_at | TEXT | 更新时间 |

### 1.2 items
| 字段 | 类型(推断) | 说明 |
| --- | --- | --- |
| id | INTEGER PK | 档案 ID |
| base / category / subcategory | TEXT | 三级分类 |
| name | TEXT | 资源目录名 |
| created_at / updated_at | TEXT | 创建/更新时间 |
| title | TEXT | 标题 |
| date | TEXT | 业务日期（用于排序/筛选） |
| thumbnail | TEXT | 缩略图文件名 |
| roll / trailer | TEXT | 关联文件/预告片（视频） |
| tag / tag2 / tag3 | TEXT | 标签，`;a;b;` 包裹格式 |
| extra | TEXT | 附加信息 |
| content | TEXT | 正文内容 |
| images | TEXT | 图片列表，`;` 分隔 |
| type | INTEGER | 类型 |

### 1.3 itemfavi（收藏）
| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | INTEGER PK AUTOINCREMENT | 收藏记录 ID |
| item_id | INTEGER | 关联 `items.id` |
| user_id | INTEGER | 关联 `user.id` |
| expired | INTEGER | 0=有效，1=已取消（软删除） |
| created_at | TEXT | 收藏创建时间 |
| updated_at | TEXT | 收藏更新时间（排序用；恢复收藏时更新） |

> 唯一性：数据库层强制 `UNIQUE(user_id, item_id)`，索引名 `idx_itemfavi_user_item`（GORM `AutoMigrate` 自动创建）。取消收藏仅设 `expired=1`，不新增行。

### 1.4 role
| 字段 | 类型(推断) | 说明 |
| --- | --- | --- |
| id | INTEGER PK | 角色 ID |
| date | TEXT | 日期 |
| title | TEXT | 标题 |
| name | TEXT | 角色名集合，`;` 分隔 → `nameList` |
| images | TEXT | `name@image.jpg;...` → `imageList` |
| remark | TEXT | 备注 |
| base | TEXT | 所属 base |

### 1.5 items_reference（项目关联）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| item_id | INTEGER PRIMARY KEY NOT NULL | 关联 `items.id`，每个项目仅有一条主项目关联 |
| reference_id | INTEGER NOT NULL | 主项目 ID，关联 `items.id`；不同项目可共享同一个主项目 |

`reference_id` 建有索引 `idx_items_reference_reference_id`。旧表迁移在事务中完成，保留外键和该索引；迁移失败时回滚关联表变更。

`items_match` 使用 `item_id`、`folder`、`files_inside`、`folder_modified_at`，索引为 `idx_items_match_item_id`。修改时间保存为 UTC RFC3339 字符串，历史未知值为 `NULL`。同一项目可对应多个文件夹；匹配表不存在时继续按未匹配处理，并在首次保存非空文件夹关联时创建表。关联文件夹由编辑页手动维护，不保存主项目标记。

**关系图（推断）：**

```mermaid
erDiagram
  user ||--o{ itemfavi : "user_id"
  items ||--o{ itemfavi : "item_id"
  items }o..o{ role : "按 tag 文本匹配 role.name（非外键）"

  user { int id PK; string username; string password_hash }
  items { int id PK; string base; string category; string subcategory; string tag }
  itemfavi { int id PK; int item_id FK; int user_id FK; int expired }
  role { int id PK; string name; string images; string base }
```

> `items` 与 `role` 之间**没有外键**，而是通过标签文本（`role.name` 的分号标签是否出现在查询 tag/keyword 中）进行匹配。

---

## 2. 接口文档

**基础约定**
- 基础路径前缀：`/api`
- 鉴权：除「公开」接口外，均需请求头 `Authorization: Bearer <token>`
- 成功响应：`{ "success": true, "data": <any>, "errorCode": 0 }`
- 失败响应：`{ "success": false, "message": "...", "errorCode": <int> }`；HTTP 状态码与语义一致（如 401/400/404/409/500）。
- 前端 `apiRequest` 在 4xx/5xx 时解析上述 JSON 并返回，页面仍以 `success` 字段判断业务成败。

**HTTP 状态码对照**

| HTTP | 典型场景 | `errorCode` |
| --- | --- | --- |
| 400 | 参数无效、路径非法、命令不支持 | 400 |
| 401 | 缺少/无效 Token、登录失败 | 401 |
| 404 | 档案/角色/资源不存在 | 404 |
| 409 | 用户名重复、资源已存在 | 409 |
| 500 | 未知内部错误（`message` 为 `internal server error`） | 500 |

`errorCode` 通常与 HTTP 状态码相同；前端可同时参考两者，业务判断以 `success` 为准。

### 路由总览

| 方法 | 路径 | 鉴权 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/auth/register` | 公开 | 注册 |
| POST | `/api/auth/login` | 公开 | 登录 |
| GET | `/api/resource` | 公开 | 读取资源文件 |
| GET | `/api/auth/current` | ✅ | 当前用户 + Token 续期 |
| POST | `/api/auth/logout` | ✅ | 登出 |
| GET | `/api/items` | ✅ | 档案列表 |
| GET | `/api/items/:id` | ✅ | 档案详情 |
| GET | `/api/system-player/availability` | ✅ | 判断本次请求是否可使用服务器系统播放器 |
| POST | `/api/items/:id/system-play` | ✅ | 使用系统播放器打开项目本地视频 |
| POST | `/api/items` | ✅ | 创建档案 |
| PUT | `/api/items/:id` | ✅ | 更新档案 |
| GET/PUT | `/api/settings/items-match` | ✅ | 读取/保存匹配视频根目录 |
| POST | `/api/items-match/scan` | ✅ | 扫描新文件夹与项目候选 |
| POST | `/api/items-match/folder-stats` | ✅ | 只读获取文件夹文件数和修改时间 |
| POST | `/api/items-match/import` | ✅ | 确认新增所选关联 |
| POST | `/api/items-match/open-folder` | ✅ | 打开配置目录下的文件夹 |
| GET | `/api/items-match` | ✅ | 搜索、分页读取已有匹配 |
| PUT/DELETE | `/api/items-match/:id` | ✅ | 修改/删除单条匹配 |
| POST | `/api/items-match/batch-delete` | ✅ | 校验原关联并批量删除匹配记录 |
| GET | `/api/favorites` | ✅ | 收藏列表 |
| POST | `/api/items/:id/favorite` | ✅ | 收藏 |
| DELETE | `/api/items/:id/favorite` | ✅ | 取消收藏 |
| GET | `/api/role/:roleId` | ✅ | 角色详情 |
| POST | `/api/resource` | ✅ | 上传资源 |
| DELETE | `/api/resource` | ✅ | 删除资源 |
| POST | `/api/cmd/:name` | ✅ | 系统命令（同步） |
| POST | `/api/cmd/:name/start` | ✅ | 系统命令（异步启动） |
| POST | `/api/cmd/:name/cancel` | ✅ | 中止异步命令 |
| GET | `/api/cmd/:name/stream` | ✅ | 系统命令 SSE |
| GET/POST/PUT/DELETE | `/api/cmd/schedules` | ✅ | 定时命令 CRUD |
| POST | `/api/cmd/schedules/:id/run` | ✅ | 立即异步执行定时任务（返回 processId） |
| GET | `/api/cmd/schedules/:id/result` | ✅ | 获取计划任务最新一次的完整执行结果 |
| GET | `/api/pc` | ✅ | CPU/网络监控缓存（兼容轮询） |
| GET | `/api/pc/stream` | ✅ | CPU/网络监控 SSE 流 |
| GET | `/api/speedtest/ping` | ✅ | 测速 Ping |
| GET | `/api/speedtest/download` | ✅ | 测速下载 |
| POST | `/api/speedtest/upload` | ✅ | 测速上传 |

### 2.1 认证

#### POST /api/auth/register（公开）
- 说明：注册用户。用户名唯一，密码长度 ≥ 6。
- 请求体：
```json
{ "username": "alice", "password": "secret123" }
```
- 成功响应：
```json
{ "success": true, "errorCode": 0, "data": { "id": 1, "username": "alice" } }
```
- 失败：用户名重复 → HTTP **409**；校验失败 → HTTP **400**；`success:false`。

#### POST /api/auth/login（公开）
- 说明：登录，返回 JWT。
- 请求体：`{ "username": "alice", "password": "secret123" }`
- 成功响应：
```json
{ "success": true, "errorCode": 0,
  "data": { "token": "<jwt>", "user": { "id": 1, "username": "alice" } } }
```

#### GET /api/auth/current（需鉴权）
- 说明：返回当前用户；若 Token 签发已超过 `LSDB_JWT_REFRESH_DAYS`，返回新 `token`（滑动续期）。
- 成功响应：`{ "success": true, "data": { "id": 1, "username": "alice", "token": "<可选新token>" } }`

#### POST /api/auth/logout（需鉴权）
- 说明：JWT 无状态登出，服务端返回空对象。
- 成功响应：`{ "success": true, "data": {} }`

### 2.2 档案 Item

#### GET /api/items（需鉴权）
- 说明：档案列表查询。
- 每条档案返回布尔字段 `isMatched`：`items_match.item_id` 存在对应档案 ID 时为 `true`，否则为 `false`；数据库尚未创建 `items_match` 表时为 `false`。
- 每条档案返回数值字段 `isPrimary` 和 `primaryId`：当前档案 `id` 存在于 `items_reference.item_id` 时，`isPrimary=0`，`primaryId` 为对应的 `reference_id`；否则 `isPrimary=1`，`primaryId` 为当前档案 `id`。两个字段均按查询实时计算，不存储在 `items` 表中。
- 同时返回 `reference_id: number | null`：存在直接关联时为关联 ID，无关联时为 `null`，供编辑面板回填；与无关联时回退到自身 ID 的 `primaryId` 区分。
- 后端数据库中每个 `item_id` 仅有一条关联；旧表迁移时保留最小 `reference_id`。`primaryId` 不递归查找最终主项目。历史自身关联仍返回 `isPrimary=0`，可读取和解除，但接口禁止新写入自身关联。例如关联 `(item_id=1, reference_id=2)`，项目 1 返回 `isPrimary=0, primaryId=2`；项目 2 若没有自己的关联，则返回 `isPrimary=1, primaryId=2`。
- 查询参数（均可选）：

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| base | string | base 精确匹配 |
| category | string/数组 | 支持逗号/分号多值 |
| subcategory | string | 精确匹配 |
| keyword | string/数组 | 模糊匹配 name/title/content/extra |
| tag | string/数组 | 匹配 tag/tag2/tag3（`%;v;%`） |
| dateFrom / dateTo | string | 日期区间（`a.date >= / <=`） |
| matchMode | string | 文本条件匹配模式：`or` 时 keyword / tag / category 之间用 OR 连接，默认（空）用 AND；base/subcategory/type/日期等标量条件始终 AND |
| favi | bool | true 仅返回已收藏 |
| matched | bool | true 仅返回已关联本地文件夹的档案；缺省或 false 不限制关联状态，可与 favi=true 取交集 |
| primary | bool | 默认 true，仅返回主项目（isPrimary=1，即 items_reference 中不存在对应 item_id）；false 返回所有项目 |
| type | string | 类型过滤 |
| sort | string | `date`/`dateAsc`/`idAsc`/默认(id desc) |
| page / current | int | 页码（默认 1） |
| pageSize | int | 每页（默认 20，最大 100） |

`matched=true` 始终与其他筛选条件取交集，不受 `matchMode=or` 影响。数据库尚未创建 `items_match` 表时，开启此筛选返回空结果。列表响应中的 `matched` 布尔字段回显筛选是否开启。

`primary=true` 同样与其他筛选条件取交集，并在统计总数和分页之前应用。列表响应中的 `primary` 布尔字段回显筛选状态；`items_reference` 为空或尚未创建时，所有项目均为主项目。

- 成功响应（节选关键字段）：
```json
{
  "success": true,
  "data": {
    "page": 1, "current": 1, "pageSize": 20, "pages": 5, "total": 92,
    "matched": false,
    "primary": true,
    "costTime": 0.0123,
    "roleList": [],
    "title": "...", "message": "92 record(s), 5 page(s)",
    "list": [
      {
        "id": 1, "base": "wallpaper", "category": "...", "name": "...",
        "title": "...", "tag": ";a;b;", "isFavi": false, "isMatched": false, "isPrimary": 1, "primaryId": 1, "reference_id": null,
        "avatar": "WAL", "avatarSrc": "/api/resource?...logo.png",
        "tagList": [{"type":"base","tagIndex":0,"value":"wallpaper"}],
        "thumbnailW": 320, "thumbnailH": 200
      }
    ]
  }
}
```

#### GET /api/items/:id（需鉴权）
- 说明：档案详情，相比列表额外返回 `imgList`、`imgList1`(宽图≥200)、`imgList2`(窄图)、`fileList`、`videoThumbnail`、`videoList`。
- 同样返回布尔字段 `isMatched`，判断规则与列表一致。
- 同样返回数值字段 `isPrimary` 和 `primaryId`，判断规则与列表一致；详情查询不受主项目筛选限制。创建、更新后的详情响应同样包含这两个字段。
- 同样返回可为空的 `reference_id` 字段。
- 详情页的主项目展示复用“关联匹配”的 96×64 横向缩略图摘要，包含标题、可点击复制的名称，以及 ID、base、category 和首个普通标签。封面和标题可进入主项目详情；加载时显示占位，缺失或请求失败时保留 ID 和提示。主项目查询使用 `noTrack=1`，历史自关联复用当前详情数据。
- `matchFolders` 为当前 item 的全部关联目录字符串数组，包括目录不存在或磁盘离线的关联；无关联时返回 `[]`。它与视频列表使用同一组关联目录。
- `videoList` 为 `[{"name":"folder/sub/demo.mp4","url":"/api/matched-video?..."}]`，无视频时返回 `[]`。扫描当前 item 的全部匹配 folder 与全部有效配置路径，包含子目录，按路径配置顺序、folder 和视频相对路径排序，同一实际路径去重；不同路径中的同名文件分别保留。主子项目在关联写入时同步为各自的匹配记录，详情仍读取当前 item 的记录。创建、更新后的详情响应同样返回该字段，列表接口不扫描视频。
- 仅 `videoList` 非空时，前端才查询系统播放器能力，并在视频列表中为支持的本地视频、本地预告片显示独立系统播放图标；仅有预告片、没有找到关联视频时不查询、不显示。关联视频消失后立即隐藏图标，即使能力缓存曾为可用。
- 失败：不存在 → HTTP **404**，`success: false`。

#### 项目关联管理（需鉴权）

独立页面 `/settings/items-reference` 从侧栏和顶部用户菜单的“关联匹配”进入，管理 `items_reference`。提供来源项目、主项目和跨页连续序号；双方项目可进入详情，支持搜索、20/50 条分页、刷新、手动新增、修改主项目及确认删除。

#### 主子项目文件夹同步

- 文件夹写入沿 `items_reference` 链找到最终主项目，并同步它与所有层级的子项目，使规范化后的文件夹集合、`files_inside` 和 `folder_modified_at` 一致。列表和详情的 `primaryId` 继续表示直接关联项目。
- 文件夹新增、修改、解除和档案保存，以被操作项目变更后的完整列表为准覆盖整组；跨组修改关联时，旧组解除原文件夹并同步剩余列表，新组新增目标文件夹并同步目标项目的完整列表。同组切换关联项目会合并同路径副本，保留被编辑记录 ID；跨组目标已有该文件夹仍返回 **409**。
- 新增、更换主子关系时，移入项目和所有后代采用目标最终主项目的完整列表；原组剩余成员采用原主项目列表。解除关系时，各新组保留原主项目的列表和统计。档案同时提交关系与 `matchFolders` 时，先调整关系，再以显式列表同步新组。删除项目导致子项独立时，同样保留原主项目的列表。
- 原始操作、关联同步及组内项目 `updated_at` 更新在同一事务完成，任何失败全部回滚。保留未变记录的 ID；历史重复行可以保留，但统计同步一致。关联操作不修改磁盘文件夹或文件。
- 批量操作在任何变更前校验全部快照，再按组汇总。多个选中来源属于同组但原文件夹集合不同，返回 **409**，需先保存一个项目的列表完成同步。`added`、`skipped`、`deleted` 按提交候选或记录计数，不包含同步副本。
- 新增、更换关系禁止循环，返回 **400**。文件夹操作遇到循环或缺失主项目返回 **409**；历史异常关系仍可修复、解除，孤儿关联仍可清理。同步复制来源已有统计，不额外探测离线目录；扫描继续只刷新成功发现的可访问目录。

#### 项目关联接口

| 接口 | 输入与行为 |
| --- | --- |
| `GET /api/items-reference` | `keyword` 搜索双方 ID、name/title；`page` 默认 1，`pageSize` 默认 20，范围 1–200。按 `item_id` 倒序分页。 |
| `POST /api/items-reference` | `{"item_id":1,"reference_id":2}`，仅新增，不覆盖来源已有的关联。 |
| `PUT /api/items-reference/:itemId` | `{"reference_id":3,"original_reference_id":2}`，来源保持不变，按原主项目 ID 修改。 |
| `DELETE /api/items-reference/:itemId` | `{"original_reference_id":2}`，仅解除关联，保留项目和文件。 |
| `POST /api/items-reference/batch-delete` | `{"records":[{"item_id":1,"original_reference_id":2}]}`，在同一事务中删除全部选中关联，成功返回 `{deleted:N}`。 |

- 列表响应为 `data: {list,total,page,pageSize}`；记录为 `{item_id,reference_id,item,reference_item}`，两个项目对象包含 `id,base,category,subcategory,name,title,thumbnail,tags`。`thumbnail` 为项目自身的封面文件名，可为 `null`；`tags` 为项目 `tag` 字段按分号拆分、去除首尾空白和重复后的字符串数组，保留原顺序，无标签时为 `[]`，不包含 `tag2`、`tag3`。新增、修改响应同样返回这些字段。缺失项目返回 `null`，历史关联仍包含在列表内。
- 表格中的双方项目使用固定 96×64 横向封面和摘要显示，图片地址由各自的目录字段生成；缺失或加载失败显示占位图标。封面和标题可进入详情；标题下方显示名称，按内容宽度显示，可点击复制且不显示复制图标，悬停显示手形鼠标及完整名称原文。封面与摘要下方依次显示 ID、base、category 和第一个 tag，tag 使用详情页标签配色，无标签时不显示；空名称不显示复制按钮，项目缺失或分类为空时仍显示 ID。图片及标签字段通过列表连接查询返回，不逐条查询详情或扫描图片尺寸；修改关联弹窗的来源项目复用同样摘要，来源保持固定，主项目选择器保持原有行为。
- 新增、修改返回完整关联记录，删除返回 `{deleted:1}`。非法输入、项目不存在或自身关联返回 **400**；来源已有的关联、修改或删除时原值已变化返回 **409**；修改或删除不存在的关联返回 **404**。
- 每个来源仅一条关联，不同来源可以共享同一主项目；允许直接关联链，不递归解析。修改、删除校验原 `reference_id`，在事务内执行；历史自身关联、项目缺失的关联仍可删除，缺失主项目可更换为存在的项目。
- 视图条件 `keyword/page/pageSize` 存入 URL，默认值省略；关键词延迟 300ms 生效并回到第一页。返回列表恢复分页及滚动位置，删除导致页码越界时回到有效页码。
- 项目选择查询使用 `noTrack=1`；关联页、档案详情和编辑面板共用现有关联数据，保存后刷新相关缓存。无需改变数据库结构。
- 关联匹配、目录匹配和项目编辑页的项目选择器统一使用上述摘要样式，已选内容和候选项均显示封面、标题、name、ID、base、category 和第一个 tag。选择器内点击摘要打开下拉或选中项目，不提供详情跳转和 name 复制。每次打开下拉均为空；输入非空关键词并等待 300ms 后查询，清空输入立即隐藏结果，不发起空关键词搜索。保留数字 ID 精确查询、分页、重试及清空选择。
- 批量删除拒绝空列表、重复来源 ID 和缺失或无效 ID，返回 **400**。任一选中关联已变化或不存在返回 **409**，整批回滚；数据库执行失败同样回滚，保留所有选中关联。
- “批量删除”进入选择模式，表头全选只影响当前页；翻页和切换每页条数保留勾选，搜索或主动刷新清空勾选。确认窗口列出全部选中记录，取消确认保留选择；页面“取消”退出模式并清空选择，成功删除后退出模式并刷新列表。

#### 匹配视频路径配置

- `settings` 表使用键 `items_match_list`，`value` 保存 JSON 字符串数组。无需增加表字段或修改 schema 版本；缺省或空数组表示关闭匹配视频扫描。
- 每条路径下查找 `items_match.folder` 对应目录，支持绝对路径、Windows 网络共享路径；相对路径按后端工作目录解析。配置只供服务端使用，不在公开的 `/api/config` 中返回。
- 前端侧栏底部用户菜单和顶部用户头像弹出菜单中，“访问统计”下方的“目录匹配”（`/settings/items-match`）提供目录添加、移除和保存，以及扫描匹配、已有匹配管理。目录更改保存后生效；删除根目录配置保留已有关联。
- 也可通过 SQL 配置（在实际服务数据库中执行）：

```sql
INSERT INTO settings (key, value, updated_at)
VALUES ('items_match_list', '["D:\\Videos","E:\\Videos","\\\\NAS\\Videos"]', CURRENT_TIMESTAMP)
ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at;
```

- 修改后下次详情请求立即生效。无匹配表、无匹配记录、目录不存在或不可读时跳过；非法 JSON 配置记录日志并按空配置处理。扫描支持 MP4、WebM、MOV、MKV、AVI、M4V、WMV、FLV、MPG、MPEG、TS、MTS、M2TS、OGV、3GP，扩展名不区分大小写。浏览器能否播放仍取决于容器与编码，不提供转码。

#### 目录匹配页视图状态

`/settings/items-match` 使用 URL 保存视图条件，默认值省略：

| 参数 | 用途 | 默认值 |
| --- | --- | --- |
| tab | `paths` / `scan` / `existing` | `paths` |
| page / pageSize | 已有匹配页码、每页条数 | 1 / 20 |
| keyword | 已有匹配搜索词 | 空 |
| scanPage / scanPageSize | 扫描结果页码、每页条数 | 1 / 20 |

- 两个列表独立保留分页条件；每页条数支持 20、50。tab 和分页变更新增历史条目，关键词延迟 300ms 写入并替换当前历史条目，同时回到已有匹配第一页。
- 从详情或浏览器历史返回时，恢复 tab、关键词、页码和滚动位置；新导航、主动翻页或搜索回到顶部。非法 URL 条件回退到默认值，结果页码越界时替换 URL 为有效页码。
- 当前浏览器标签页的内存保留扫描结果、勾选候选和目录草稿，返回不重复扫描；刷新只恢复 URL 条件，清空这些临时状态和滚动缓存。重新扫描、目录配置变化及关联维护会按操作结果更新或清除扫描缓存。

#### GET /api/settings/items-match（需鉴权）

- 返回 `data: {"paths":["D:\\Videos","\\\\NAS\\Videos"]}`；未配置时 `paths` 为 `[]`。

#### PUT /api/settings/items-match（需鉴权）

- 请求体：`{"paths":["D:\\Videos","E:\\Videos"]}`，返回保存后的 `{paths}`。
- 去除首尾空白、规范化路径并去重；允许目录暂时不存在或离线。`[]` 清空配置，缺省、`null`、非字符串数组或空白路径返回 **400**。

#### POST /api/items-match/scan（需鉴权）

- 无需请求体。递归扫描每个已保存根目录下的子目录，仅将直接包含普通视频文件的目录列为待匹配 folder；无视频、已匹配或已生成候选的目录仍继续扫描子目录，不跟随符号链接。视频扩展名复用详情视频列表规则，不区分大小写。配置根目录自身不生成匹配记录。例如 `A/B/video.mp4` 只生成 `A/B`，不生成 `A`。
- `folder` 为相对于配置根目录的完整路径，统一使用 `/`。按完整相对路径全局排除 `items_match` 已有记录，包含关联项目已不存在的记录；不同父目录下的同名子目录分别处理。多个根目录中的相同相对路径合并，任一来源直接含视频即可生成结果，`sources` 保留全部实际发现且可读的来源。不可访问的目录跳过并返回警告，继续处理其他目录。
- 使用当前目录名（完整相对路径的末级名称）匹配 `items.name` 中的名称或完整编号，父目录名称不参与匹配；兼容分隔符与常见名称别名。`category` 相符时提高候选排序，不作为强制分类过滤条件。返回全部候选供勾选，同一 folder 可选择多个项目；扫描本身不写入关联。
- 返回示例（`data`）：

```json
{
  "folders": [{
    "folder": "032026_01-10MU",
    "sources": ["D:\\Videos"],
    "modifiedAt": "2026-12-13T02:30:00Z",
    "filesInside": 12,
    "candidates": [{
      "id": 3, "base": "video", "category": "10musume",
      "name": "032026_01", "title": "示例",
      "matchedBy": "code", "categoryMatched": true
    }]
  }],
  "warnings": [{"path": "E:\\Videos", "message": "unavailable"}],
  "skipped": 2
}
```

- `matchedBy` 为 `name`、`code` 或 `nameWords`。候选同时包含 `subcategory`、可为 `null` 的 `thumbnail` 和 `tags` 字符串数组，供摘要显示；这些字段随扫描项目查询一次读取，不逐候选查询详情。未匹配的 folder 返回空候选数组；`skipped` 是本次实际发现且已有匹配记录的不同完整相对路径数量，不受是否直接含视频影响。扫描匹配 tab 仅提供候选勾选和新增，不提供批量删除。
- `modifiedAt` 为文件夹自身的文件系统修改时间，使用 UTC RFC3339 格式；同名文件夹取各来源目录时间的最新值，不递归计算内部文件时间。`filesInside` 递归统计全部普通文件，不计目录、不跟随符号链接，多来源按实际路径去重。某个来源遍历不完整时，不使用部分统计，返回警告。
- 扫描只处理本次实际发现的可读目录，统计仅使用已发现的来源，不逐条探测数据库中的失效或不可访问路径，也不对每个 folder 重试离线根目录。已有嵌套目录只有在本次遍历中实际发现后才刷新；未发现的关联保留文件数和修改时间，不额外生成目录警告。根目录首次读取失败仍返回一次警告。
- 扫描同时刷新并保存已发现目录的已有匹配统计，包括没有视频文件的已有目录，同一 folder 的重复关联均刷新。新增候选只返回统计，不创建关联；扫描结果统计成功收集后在事务中更新已有记录，取消请求不提交统计。编辑预览、导入和编辑保存仍按当前根目录配置重新检查。
- 扫描结果支持仅按文件夹名搜索：忽略首尾空白、不区分大小写，先过滤全部结果再分页。URL 参数 `scanKeyword` 与已有匹配的 `keyword` 独立；搜索变化清空勾选，全选作用于过滤结果的全部分页。
- 扫描列表提供“全部 / 已匹配 / 未匹配”筛选，默认全部。“已匹配”表示已有自动或手动候选项目，“未匹配”表示没有候选，均为待导入的扫描结果。状态与文件夹名搜索叠加，保留符合条件文件夹的全部候选；切换状态清空勾选并回到第一页。URL 参数 `scanStatus` 支持 `all`、`matched`、`unmatched`，默认值省略，非法值回退全部；返回页面恢复状态。手动选择项目后，文件夹立即归入“已匹配”。
- 扫描结果的操作列提供手动选择项目，包括未匹配行。保存替换当前行候选，刷新当前文件夹统计，保留其他候选；选择同一文件夹已有候选时合并去重，清除受影响行的勾选，并显示“手动选择”依据。编辑只更新前端扫描会话，勾选后通过“确认新增”导入；返回页面保留修改，重新扫描重置候选。

#### POST /api/items-match/folder-stats（需鉴权）

- 请求体：`{"folder":"032026_01-10MU"}`，接受配置根目录下的安全相对路径，包括已有关联的嵌套路径；非法输入返回 **400**。
- 返回 `data: {"folder":"032026_01-10MU","filesInside":12,"modifiedAt":"2026-12-13T02:30:00Z","sources":["D:\\Videos"],"warnings":[]}`。目录无法读取时返回 **200**，两个统计字段均为 `null`，并包含 `unavailable` 警告。
- 仅预览，不创建表或更新关联。“已有匹配”弹窗打开及修改目录后刷新统计；请求使用 300ms 防抖并忽略过期结果。相同目录离线时显示保存值，新的不可读取目录显示未知；保存时服务端重新统计，不采用客户端预览值。

#### POST /api/items-match/import（需鉴权）

- 请求体：`{"matches":[{"folder":"032026_01-10MU","itemId":3},{"folder":"032026_01-10MU","itemId":4}]}`。
- `folder` 接受配置根目录下的安全多层相对路径，例如 `合集/032026_01-10MU`；规范化后保存完整路径，自动候选校验仅使用末级目录名。直接含视频的条件仅用于扫描候选发现，导入和目录编辑保留目录可访问及安全路径等原有校验。
- 每条记录可包含 `manual: true`，表示用户手动选择的项目。省略或 `false` 时保留自动候选匹配校验；`true` 仅跳过名称匹配校验，仍检查项目存在、目录可访问和安全路径。该标记不保存到数据库；前端本地候选可使用 `matchedBy: "manual"`，扫描接口仍只返回自动匹配依据。
- 返回 `data: {"added":2,"skipped":0}`。新增所选关联，并以被操作项目的完整列表同步主项目及所有后代，保存服务端重新读取的 `files_inside` 和 `folder_modified_at`，不使用客户端统计值；同一批次同一 folder 复用统计快照。
- 以本次导入开始时的已有 folder 集合排除记录，保证一个新 folder 可同时关联多个项目；重复选择或重复导入会跳过。导入前重新检查目录、项目和自动候选匹配；已失效的候选、项目或目录返回 **409** 并回滚整个批次，包括混合手动和自动条目的批次。空列表、非法路径、item ID 或无效字段类型返回 **400**。

#### GET /api/items-match（需鉴权）

- 查询参数：`keyword` 搜索 folder、项目 name/title 或 item ID；`page` 默认 1，`pageSize` 默认 50、范围 1–200。
- 返回 `data: {"list":[{"id":7,"itemId":3,"folder":"032026_01-10MU","filesInside":12,"modifiedAt":"2026-12-13T02:30:00Z","item":{"id":3,"base":"video","category":"10musume","name":"032026_01","title":"示例"}}],"total":1,"page":1,"pageSize":50}`。文件数和修改时间可为 `null`；“已有匹配”在文件夹名称下显示修改时间，未知或无效值显示 `—`。
- 列表及“刷新”只读取已保存统计，不访问磁盘。点击“扫描目录”或编辑保存才刷新数据库统计。
- `id` 为匹配记录的 SQLite `rowid`，按倒序分页。历史空字段保留 `null`；关联项目不存在时 `item` 为 `null`，记录仍可显示、修改和删除。
- 项目对象还包含 `subcategory`、可为 `null` 的 `thumbnail` 和 `tags`。标签按项目 `tag` 字段拆分、去除首尾空白和重复，保留原顺序，无标签为 `[]`，不包含 `tag2`、`tag3`；列表和修改响应一致。
- 两类匹配列表复用关联匹配页摘要：96×64 横向封面、标题、主题色粗体 name，以及底部 ID、base、category 和第一个 tag。封面与标题可进入详情并保存滚动位置，name 可点击复制原文；缺失图片显示占位，缺失项目保留 ID 且不提供详情链接。字段随列表连接查询返回。悬停或键盘聚焦行显示打开、编辑、删除图标；触屏设备保持图标可用。

#### POST /api/items-match/open-folder（需鉴权）

- 请求体：`{"folder":"032026_01-10MU"}`。按当前 `items_match_list` 配置顺序查找第一个存在的对应文件夹，复用详情页的 `opendir` 脚本在服务端打开，返回 `data: {"path":"D:\\Videos\\032026_01-10MU"}`。
- “扫描匹配”和“已有匹配”列表的文件夹名称后提供打开图标；未导入的候选和历史关联均可打开。空 folder 不显示图标。
- 只接受安全的相对 folder，解析实际路径并检查符号链接目标仍位于配置根目录内。不扩大原 `/api/cmd/opendir` 的资源根目录限制。
- 非法请求返回 **400**；未配置根目录、全部离线或对应文件夹不存在返回 **404**；打开脚本执行失败按现有命令接口返回错误。

#### PUT /api/items-match/:id（需鉴权）

- 请求体：`{"itemId":4,"folder":"offline-folder","original":{"itemId":3,"folder":"032026_01-10MU"}}`，返回更新后的匹配记录。
- 修改关联项目和 folder 时重新统计，并将关联、`files_inside`、`folder_modified_at` 在同一事务保存。目标项目须存在；folder 为相对目录名，可暂时不存在或离线，禁止空路径、绝对路径和 `..` 段。目录不可读取时，同目录保留旧统计；改到新的不可读取目录时两个统计字段置为 `null`。统计字段在页面中只读。
- `original` 必须包含读取时的 `itemId` 和 `folder`，允许历史值为 `null`。记录已变化或目标项目已有其他该 folder 关联时返回 **409**；同组切换项目时合并同路径副本。记录不存在返回 **404**，非法请求返回 **400**。

#### DELETE /api/items-match/:id（需鉴权）

- 请求体：`{"original":{"itemId":3,"folder":"032026_01-10MU"}}`，返回 `data: {"deleted":1}`。使用与修改相同的原值校验。
- 从被操作项目的完整列表中解除该文件夹，并同步主项目和所有后代，保留磁盘目录和文件。folder 的最后一条关联删除后，下次扫描可再次发现该 folder；历史空值、孤儿记录按选中的行删除。

#### POST /api/items-match/batch-delete（需鉴权）

- 请求体：`{"records":[{"id":7,"original":{"itemId":3,"folder":"032026_01-10MU"}}]}`，成功返回 `data: {"deleted":N}`。
- `original` 必须显式包含 `itemId` 和 `folder`，允许历史值为 `null`，原值不做目录规范化。空列表、重复或无效记录 ID、缺失或类型错误的原值返回 **400**。
- 在同一事务中精确校验每条记录的项目和文件夹并删除。任一记录已被修改或删除返回 **409**，整批回滚；数据库错误也回滚，所有选中记录保持原状。记录文件数不参与快照校验。只删除匹配记录，保留项目、目录和文件。
- “已有匹配”通过“批量删除”进入选择模式，表头全选仅影响当前页；翻页和切换每页条数保留勾选，修改搜索或主动刷新清空勾选。确认窗口列出全部选中记录，取消确认保留勾选；页面取消、切换 tab 或离开页面退出模式。提交期间禁用操作并防止重复提交，失败保留窗口和勾选；成功退出模式、刷新列表并恢复有效页码，清空旧扫描结果。

#### GET /api/matched-video（需鉴权）

- 参数：`itemId`、`root`（配置数组从 0 开始的索引）、`folder`、`filename`（相对 folder 的视频路径）。客户端使用详情返回的 `url`，浏览器播放器需追加 `token`；同样支持 `Authorization: Bearer ...`。
- 返回原始文件流，支持 HTTP Range 与 206 响应；不压缩文件流。路径及关联在每次请求时重新验证，禁止访问无关目录及通过符号链接越界。
- 失败：缺失/无效鉴权 → **401**；非法参数或越界路径 → **400**；配置路径、关联或视频已失效 → **404**。

#### GET /api/system-player/availability（需鉴权）

- 返回 `data: {"available":true}`；使用 `Cache-Control: private, no-store`，不持久化客户端能力。
- 仅实际连接地址为回环地址或服务器启用网卡的 IPv4/IPv6 地址，且本平台播放脚本存在时可用。其他局域网设备不属于同机。
- `X-Forwarded-For`、`X-Real-IP` 和 `Forwarded` 的所有客户端/代理地址必须同样属于本机；转发头只能限制本机连接，不能把远程连接改判为本机。代理需正确转发真实 IP。

#### POST /api/items/:id/system-play（需鉴权）

- 关联视频请求体：`{"source":"matched","root":0,"folder":"folder","filename":"sub/demo.mp4"}`。`root`、`folder` 和 `filename` 从详情视频 URL 读取，按当前项目的关联、配置及实际路径重新校验。
- 本地预告片请求体：`{"source":"trailer"}`。服务端从数据库读取该项目的预告片和资源路径；客户端不能指定预告片绝对路径或替代文件。
- 两种来源均要求视频文件存在，实际路径位于对应配置根目录内，禁止外部网址、非法路径、目录和通过符号链接越界。
- 每次播放重新判断同机条件；非本机请求返回 **403**，无鉴权返回 **401**。非法输入返回 **400**，项目、关联或文件失效返回 **404**，启动失败返回 **500**。
- 成功返回 `data: {"started":true}`，表示已发起系统打开请求，不等待视频结束。Windows 使用默认文件关联，macOS 使用 `open`，Linux 使用 `xdg-open`；未配置播放脚本时不可用。
- 系统播放图标与网页播放按钮并列，不触发网页选中或播放；启动成功后暂停未发生切换的网页播放，保留选中项。提交期间禁用系统播放图标，并提示结果。
- `playvideo` 只能经此接口调用，通用 `/api/cmd/playvideo` 和计划任务不能绕过同机限制。

#### POST /api/items（需鉴权）
- 说明：创建档案，创建后返回详情。
- 可提交 `matchFolders` 字符串数组创建多个文件夹关联，并同步同组主项目和所有后代，与 item 和 `reference_id` 在同一事务保存。关联目录允许暂时不存在。
- 请求体（`ItemWrite`，字段均可选，标签支持字符串或数组）：
```json
{
  "base": "wallpaper", "category": "nature", "name": "sunset",
  "title": "日落", "date": "2025-01-01",
  "tag": ["风景", "日落"], "images": "a.jpg;b.jpg", "type": 0
}
```
- 成功响应：`{ "success": true, "data": { ...item detail... } }`
- 可提交 `reference_id` 正整数以设置直接关联，省略或 `null` 表示不设置关联。目标必须存在；项目与关联在同一事务创建，失败不保留新项目。
- 请求只接受 `reference_id`；出现旧字段 `referenceId` 时返回 HTTP **400**，提示 `referenceId is no longer supported; use reference_id`。同时提交新旧字段也拒绝，其他项目字段不会被写入。

#### PUT /api/items/:id（需鉴权）
- 说明：部分更新，未提供字段不更新；无任何可更新字段时返回 HTTP **400**，`success: false`。
- 请求体：同 `ItemWrite` 子集。
- `matchFolders` 支持单独更新：省略则保留原关联，`[]` 清除全部关联，非空字符串数组替换关联集合；`null` 或非字符串数组返回 HTTP **400**。路径去除首尾空白、统一分隔符并去重，拒绝空路径、绝对路径及 `..` 段；不要求目录当前存在。
- 提交 `matchFolders` 时重新统计新增和保留目录的文件数、修改时间，并将完整列表和统计同步同组主项目及所有后代，与其他档案字段在同一事务保存。已有目录离线时保留旧统计，新增不可读取目录的统计为 `null`；保留重复关联并同步刷新。省略 `matchFolders` 不重新统计磁盘；主子关系变更仍会同步来源列表及已有统计。删除关联只修改数据库，不操作磁盘目录。成功详情包含最新的 `matchFolders`、`isMatched` 和 `videoList`。
- 编辑面板“关联文件夹”提供多行输入，支持添加、修改、移除和重置；空白输入行忽略，清空所有行解除全部关联，点击保存后生效。
- `reference_id` 支持三态：省略则保留原关联，正整数则设置或替换关联，`null` 则解除关联。可单独提交此字段；数值必须为正整数、目标存在且不等于当前项目 ID，否则返回 HTTP **400**。允许链式直接关联，禁止形成循环；文件夹同步递归定位最终主项目，创建接口采用同样规则。
- 项目字段与关联在同一事务保存，任一写入失败都会回滚。成功响应为完整档案详情，包含更新后的 `reference_id`、`isPrimary` 和 `primaryId`。
- 编辑面板通过全项目搜索及 ID 精确查询选择关联，结果排除当前项目，支持分页加载和清空，点击保存后生效；搜索与回填查询使用 `noTrack=1`。

**前后端契约（已对齐）**

| 操作 | 前端（`LsdbController.ts`） | 后端路由 |
| --- | --- | --- |
| 创建 | `newItem` → `POST /api/items/` | `POST /api/items` |
| 更新 | `updateItem(id)` → `PUT /api/items/:id` | `PUT /api/items/:id` |

`EditItem` 组件在 `itemData.id > 0` 时调用 `updateItem`，否则调用 `newItem`。

### 2.3 收藏 Favorite

#### GET /api/favorites（需鉴权）
- 说明：等价于列表接口并强制 `favi=true`，返回结构同 `GET /api/items`。
- 支持 `matched=true`，仅返回当前用户已收藏且已关联本地文件夹的档案。
- 默认启用 `primary=true`，仅返回主项目；设置 `primary=false` 可查看所有收藏项目。

#### POST /api/items/:id/favorite（需鉴权）
- 说明：收藏；若存在过期记录则恢复为 `expired=0`。
- 成功响应：`{ "success": true, "data": { "item_id": "1", "isFavi": true } }`

#### DELETE /api/items/:id/favorite（需鉴权）
- 说明：取消收藏（软删除 `expired=1`）。
- 成功响应：`{ "success": true, "data": { "item_id": "1", "isFavi": false } }`

### 2.4 角色 Role

#### GET /api/role/:roleId（需鉴权）
- 说明：角色详情，返回 `nameList`、`imageList`（含 `imageSrc`）。
- 成功响应（节选）：
```json
{ "success": true, "data": {
  "id": 1, "title": "...", "name": "甲;乙", "base": "wallpaper",
  "nameList": [{"nameIndex":1,"name":"甲"},{"nameIndex":2,"name":"乙"}],
  "imageList": [{"nameIndex":0,"name":"甲","image":"a.jpg","imageSrc":"/api/resource?force=true&..."}]
}}
```

### 2.5 资源 Resource

#### GET /api/resource（公开）
- 说明：按 `base/category/subcategory/name/filename` 从 `LSDB_FILE_ROOT` 读取文件并流式返回（`http.ServeFile`，支持图片/视频 Range）。空路径段跳过；防路径穿越。
- 查询参数：`base, category, subcategory, name, filename, force`
- `force=true`：文件不存在时回退到 `image-not-found.jpg`（若存在）。
- 响应：文件二进制流（HTTP **200**）；不存在且未命中 `force` 回退 → HTTP **404**，`success: false`。

#### POST /api/resource（需鉴权，上传）
- 说明：`multipart/form-data` 上传文件到指定资源路径，字段名 `file`。`force=true` 允许覆盖。
- 查询参数同上（`filename` 必填）。
- 失败：已存在且非 force → 409（body 体现）。

#### DELETE /api/resource（需鉴权）
- 说明：删除指定资源文件。

### 2.6 系统命令 Command（需鉴权）

命令按 `name` 调用 `LSDB_CMD_SCRIPT_DIR/{GOOS}/{name}{.ps1|.sh}` 下的脚本（默认 `./scripts`）。Windows 使用 PowerShell，Linux/macOS 使用 `/bin/sh`。缺少对应 OS 子目录或脚本 → HTTP **400**。

内置 name：`shutdown` / `restart` / `opendir` / `sync`。每个 name 均支持同步与异步。

#### POST /api/cmd/:name（同步，需鉴权）
- 阻塞等待脚本结束，成功时 `data` 为脚本输出文本。
- `opendir` 需查询参数 `path`（相对 `LSDB_FILE_ROOT`，禁止 `..`/绝对路径，须为已存在目录）。
- `sync` 需 `base`、`item`；`category` 可选。

#### POST /api/cmd/:name/start（异步启动，需鉴权）
- 立即返回 `{ processId }`，后台执行脚本。
- 查询参数与同步接口相同（`opendir`/`sync` 等）。

#### POST /api/cmd/:name/cancel（中止异步任务，需鉴权）
- 查询参数：`processId`（必填）。
- 终止仍在运行的异步任务；已结束的任务幂等返回成功。
- 成功：`{ success: true, data: true, errorCode: 0 }`。
- 中止后 SSE 推送 `error` 事件，`message` 为 `cancelled`。

#### GET /api/cmd/:name/stream（异步流，需鉴权）
- SSE 推送任务输出。查询参数：`processId`（必填）。
- 浏览器 `EventSource` 需通过 `?token=<jwt>` 传 Token（`LSDB_CMD_SKIP_AUTH=true` 时可省略）。
- 事件：`log` / `done` / `error`（JSON：`time`、`text`/`message`）。
- `/api/cmd/sync/start` 与 `/api/cmd/sync/stream` 仍可用（`:name=sync`）。

#### GET /api/cmd/schedules（需鉴权）
- 列出全部定时任务，包含 `running`、`processId`、`lastStartedAt` 和最近执行摘要。
- `intervalHours` 为最小自动执行间隔，整数 0–24 小时；0 表示不限制。
- `notifyEnabled` 表示是否在 Windows 后端所在电脑显示任务开始和结束的系统通知。
- `running` / `processId` 表示当前执行，`processId` 仅在运行中非空。`lastStatus` 为最近已完成结果的 `ok` / `error`，尚无已完成结果时为空；`lastStartedAt` 和 `lastRunAt` 分别为该结果的开始、结束时间。
- 列表不包含完整输出；新执行期间保留上一份完成结果，运行期间可通过当前执行 ID 继续订阅输出，结束后才覆盖保存结果。

#### POST /api/cmd/schedules（需鉴权）
- 创建定时任务。JSON 体：
  - `name`：命令名
  - `description`：可选说明/备注
  - `enabled`：可选，默认 `true`
  - `notifyEnabled`：可选布尔值，默认 `false`。勾选后，实际启动的手动、一次性、周期和启动执行均发送开始、结束提醒；重复请求和被跳过的触发不提醒。
  - `intervalHours`：可选，整数 0–24，默认 0；限制一次性、周期和启动任务的自动执行，手动执行不受限制。
  - `kind`：`once` | `cron` | `startup`；页面中 `startup` 对应“按周期 → 启动时”
  - `runAt`：一次性 RFC3339 时间（`kind=once`）
  - `cronExpr`：标准 5 段 cron（`kind=cron`，如 `0 3 * * *`）
  - `kind=startup` 不要求固定时间，后端将 `runAt` / `cronExpr` 清空。创建、编辑和重新启用任务不会立即自动执行。
  - `path` / `base` / `category` / `item`：按命令可选参数
  - `extraArgs`：可选，额外脚本参数数组 `[{ "name": "Foo", "value": "bar" }, ...]`；`name` 非空时追加为 Windows `-Foo bar` / Unix `--foo bar`（`_`→`-`，小写），`name` 须匹配 `^[A-Za-z][A-Za-z0-9_-]*$`；`name` 为空且 `value` 非空时作为位置参数只追加 `value`；`name` 与 `value` 皆空则忽略；`value` 禁止 `..` 与 `/` `\`
- 创建时校验脚本存在与参数安全；成功返回任务对象。

#### PUT /api/cmd/schedules/:id（需鉴权）
- 更新任务；修改 `runAt` 会重置一次性任务的 `onceDone`。
- 更新时省略 `intervalHours` 保留原值；提交 0 取消间隔限制。运行期间禁止修改间隔，返回 HTTP 409。
- 省略 `notifyEnabled` 保留原值，传入 `false` 关闭提醒。运行期间禁止修改此配置，返回 HTTP 409；启用开关不会改变当前执行的提醒配置。
- 运行期间禁止编辑配置，返回 HTTP 409；启用开关允许修改，仅影响后续定时触发，也支持仅提交 `{ "enabled": false }`。

#### DELETE /api/cmd/schedules/:id（需鉴权）
- 删除任务并取消调度。
- 运行期间返回 HTTP 409；删除成功后同时移除该任务的最近执行结果缓存。

#### POST /api/cmd/schedules/:id/run（需鉴权）
- 立即异步执行一次（不将一次性任务标为 `onceDone`）。
- 按计划任务 ID 限制并发。同一任务运行中重复请求返回当前执行 ID，不会新建执行；不同计划任务可以并行。
- 成功响应：`{ success: true, data: { processId, name }, errorCode: 0 }`
  - `processId`：异步任务 ID
  - `name`：命令名，用于订阅 SSE：`GET /api/cmd/:name/stream?processId=...&token=...`
- 任务结束后后端保存完整输出、完成时间、最终状态及摘要；失败和取消也保留已输出内容。
- 系统提醒异步发送，结束提醒区分成功、失败和取消，在结果保存尝试完成后发出。通知失败不影响执行、实时输出或结果保存；后端重启不补发旧执行提醒。
- 系统提醒需后端运行于已登录的 Windows 桌面会话，显示遵循 Windows 通知和勿扰设置。非 Windows 后端保留配置但不发送系统通知。

#### GET /api/cmd/schedules/:id/result（需鉴权）
- 默认优先获取当前执行，无当前执行时获取最近已完成结果：`{ processId, name, status, startedAt, finishedAt, output, message }`。
- 查询参数 `completed=true` 仅获取已保存的完成结果，供列表“上次执行时间”入口使用；没有已完成结果时返回 `data: null`，即使任务正在执行也是如此。默认或 `completed=false` 供执行按钮和运行状态入口查看实时输出。
- `status` 为 `running` / `ok` / `error`；`output` 是完整 stdout/stderr 输出，`message` 是终止摘要，取消时为 `cancelled`。
- `output` 按实时日志事件顺序保存，保留重复日志；没有实时日志时回退到最终输出。`message` 成功时为 `Command complete`，失败时为实际错误原因，不再包含截断后的日志开头。
- 未执行过返回 `{ success: true, data: null, errorCode: 0 }`；任务不存在返回 HTTP 404。
- 每个任务只保存最近一份已结束结果，成功、失败和取消均在执行结束后保存；当前运行信息单独管理。已完成结果不受命令流缓存过期影响，后端重启后仍可读取。
- 后端启动仅清除遗留运行标记，保留已完成结果和最近执行开始时间，不保存新的中断结果，不恢复旧进程或实时日志。
- 运行中使用返回的 `name` 和 `processId` 连接现有命令 SSE。计划任务保留完整事件，并支持 `Last-Event-ID` 续读；关闭执行窗口只断开订阅，不取消任务。

进程启动时加载 `enabled` 任务：周期任务注册到 cron；一次性未触发且 `runAt` 已过会补跑。后端完成初始化并成功开始监听后，已启用的 `startup` 任务异步执行一次；每次后端启动都会重新触发，重复调用启动触发入口不会重复执行，监听失败不触发。启动前再次检查任务类型和启用状态，单个任务失败不影响其他任务及 HTTP 服务，本次启动不自动重试。

定时、启动和手动执行共用执行流程及最近结果存储：同一任务 ID 不并发执行，周期重叠触发跳过；一次性到点已有执行则跳过并标记 `onceDone`，不排队、不补跑。启动任务仍支持手动执行。

配置执行间隔后，自动触发时从独立保存的最近执行开始时间计算间隔，不足间隔则跳过，达到或超过间隔允许执行。首次执行允许；旧记录回退到已完成结果的 `lastStartedAt` / `lastRunAt`，没有有效时间按首次执行处理。手动执行、失败、取消及重启前已经启动的执行均计入，不受最终结果保存时机影响。

间隔跳过不创建新执行 ID，不覆盖最近结果或更新执行时间，仅记录跳过日志。一次性任务被跳过后标记 `onceDone` 且不补跑；周期和启动任务等待下一次原有触发再判断。修改间隔仅影响后续自动触发。

#### GET /api/pc（需鉴权）
- 说明：返回整机 CPU 占用率与网络速度缓存，保留为监控调试与兼容接口。
- 成功：`{ success: true, data: { time, cpu, uploadSpeed, downloadSpeed }, errorCode: 0 }`
  - `time`：采样时间，格式 `HH:MM:SS`
  - `cpu`：整机 CPU 占用百分比（0~100）
  - `uploadSpeed` / `downloadSpeed`：上传/下载速度，单位 MB/s
- 语义：HTTP 请求只读上一采样周期写入的缓存；goroutine 在收到请求后按需启动（每 1s 采样），超过 `LSDB_MONITOR_IDLE_TIMEOUT`（默认 30s）无新请求则自动停止。
- 首次调用（或采样重启后尚无新样本）返回 `cpu: 0`。

#### GET /api/pc/stream（需鉴权）
- 说明：SSE 实时监控流，供 `/tool` 页监控图表使用。
- 鉴权：浏览器 `EventSource` 无法设置 `Authorization` 头，需通过查询参数传 token：`/api/pc/stream?token=<jwt>`。`LSDB_CMD_SKIP_AUTH=true` 时可不传。
- 事件：默认 `message` 事件，每 1s 推送一次 JSON：`{ time, cpu, uploadSpeed, downloadSpeed }`。
- 连接关闭后停止刷新活跃时间；超过 `LSDB_MONITOR_IDLE_TIMEOUT` 后后端采样自动停止。

### 2.7 网络测速 SpeedTest（需鉴权）

供前端 `/speedTest` 页使用。`LSDB_CMD_SKIP_AUTH=true` 时上述三个端点可免鉴权（与 `/api/cmd`、`/api/pc` 相同，仅限可信环境）。

#### GET /api/speedtest/ping（需鉴权）
- 说明：返回服务器时间戳，用于计算 Ping/抖动。
- 成功：`{ "success": true, "data": { "time": <unix_ms> }, "errorCode": 0 }`

#### GET /api/speedtest/download（需鉴权）
- 说明：返回指定大小的零字节流，用于测量下载速度。
- 查询参数：`bytes`（可选，默认 128MB，最大 512MB）
- 成功：HTTP **200**，`Content-Type: application/octet-stream`，响应体为二进制流（非 JSON 信封）。
- 失败：`bytes` 非法 → HTTP **400**，`success: false`。

#### POST /api/speedtest/upload（需鉴权）
- 说明：接收请求体并丢弃，用于测量上传速度。
- 查询参数：`bytes`（可选，默认 128MB，最大 512MB；请求体不得超过该值）
- 成功：`{ "success": true, "data": { "bytes": <received> }, "errorCode": 0 }`
- 失败：请求体超限或无效 → HTTP **400**，`success: false`。
