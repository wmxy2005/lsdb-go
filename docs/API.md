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

`items_match` 使用 `item_id`、`folder`、`files_inside`，索引为 `idx_items_match_item_id`。同一项目可对应多个文件夹；匹配表不存在时继续按未匹配处理，并在首次保存非空文件夹关联时创建表。关联文件夹由编辑页手动维护，不保存主项目标记。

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
| POST | `/api/items` | ✅ | 创建档案 |
| PUT | `/api/items/:id` | ✅ | 更新档案 |
| GET/PUT | `/api/settings/items-match` | ✅ | 读取/保存匹配视频根目录 |
| POST | `/api/items-match/scan` | ✅ | 扫描新文件夹与项目候选 |
| POST | `/api/items-match/import` | ✅ | 确认新增所选关联 |
| POST | `/api/items-match/open-folder` | ✅ | 打开配置目录下的文件夹 |
| GET | `/api/items-match` | ✅ | 搜索、分页读取已有匹配 |
| PUT/DELETE | `/api/items-match/:id` | ✅ | 修改/删除单条匹配 |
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
- `matchFolders` 为当前 item 的全部关联目录字符串数组，包括目录不存在或磁盘离线的关联；无关联时返回 `[]`。它与视频列表使用同一组关联目录。
- `videoList` 为 `[{"name":"folder/sub/demo.mp4","url":"/api/matched-video?..."}]`，无视频时返回 `[]`。扫描当前 item 的全部匹配 folder 与全部有效配置路径，包含子目录，按路径配置顺序、folder 和视频相对路径排序，同一实际路径去重；不同路径中的同名文件分别保留。不沿 `items_reference` 继承其他 item 的匹配记录。创建、更新后的详情响应同样返回该字段，列表接口不扫描视频。
- 失败：不存在 → HTTP **404**，`success: false`。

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

- 无需请求体。只扫描每个已保存根目录下一层文件夹，不递归查找待匹配 folder。
- 按 folder 名全局排除 `items_match` 已有记录，包含关联项目已不存在的记录；同名文件夹在多个根目录中合并，`sources` 保留来源。不可访问的目录跳过并返回警告。
- 主要匹配 `items.name` 中的名称或完整编号，兼容分隔符与常见名称别名；`category` 相符时提高候选排序，不作为强制分类过滤条件。返回全部候选供勾选，同一 folder 可选择多个项目；扫描本身不写入关联。
- 返回示例（`data`）：

```json
{
  "folders": [{
    "folder": "032026_01-10MU",
    "sources": ["D:\\Videos"],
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

- `matchedBy` 为 `name`、`code` 或 `nameWords`。未匹配的 folder 返回空候选数组；`skipped` 是已忽略的不同 folder 数量。

#### POST /api/items-match/import（需鉴权）

- 请求体：`{"matches":[{"folder":"032026_01-10MU","itemId":3},{"folder":"032026_01-10MU","itemId":4}]}`。
- 返回 `data: {"added":2,"skipped":0}`。只新增关联，新记录的 `files_inside` 为 0；保留所有已有记录。
- 以本次导入开始时的已有 folder 集合排除记录，保证一个新 folder 可同时关联多个项目；重复选择或重复导入会跳过。导入前重新检查目录、项目和候选匹配；已失效的候选返回 **409** 并回滚整个批次。空列表、非法路径或 item ID 返回 **400**。

#### GET /api/items-match（需鉴权）

- 查询参数：`keyword` 搜索 folder、项目 name/title 或 item ID；`page` 默认 1，`pageSize` 默认 50、范围 1–200。
- 返回 `data: {"list":[{"id":7,"itemId":3,"folder":"032026_01-10MU","filesInside":0,"item":{"id":3,"base":"video","category":"10musume","name":"032026_01","title":"示例"}}],"total":1,"page":1,"pageSize":50}`。
- `id` 为匹配记录的 SQLite `rowid`，按倒序分页。历史空字段保留 `null`；关联项目不存在时 `item` 为 `null`，记录仍可显示、修改和删除。
- 两类匹配列表中，关联项目上方的 ID 和标题可点击进入详情页，下方分类和名称为普通文字；悬停或键盘聚焦该行时显示打开、编辑、删除图标，隐藏时保留占位，执行打开请求时其他行保持隐藏。触屏设备保持图标可用，已不存在的项目不提供详情链接。

#### POST /api/items-match/open-folder（需鉴权）

- 请求体：`{"folder":"032026_01-10MU"}`。按当前 `items_match_list` 配置顺序查找第一个存在的对应文件夹，复用详情页的 `opendir` 脚本在服务端打开，返回 `data: {"path":"D:\\Videos\\032026_01-10MU"}`。
- “扫描匹配”和“已有匹配”列表的文件夹名称后提供打开图标；未导入的候选和历史关联均可打开。空 folder 不显示图标。
- 只接受安全的相对 folder，解析实际路径并检查符号链接目标仍位于配置根目录内。不扩大原 `/api/cmd/opendir` 的资源根目录限制。
- 非法请求返回 **400**；未配置根目录、全部离线或对应文件夹不存在返回 **404**；打开脚本执行失败按现有命令接口返回错误。

#### PUT /api/items-match/:id（需鉴权）

- 请求体：`{"itemId":4,"folder":"offline-folder","original":{"itemId":3,"folder":"032026_01-10MU"}}`，返回更新后的匹配记录。
- 仅修改关联项目和 folder，`files_inside` 保留原值并在页面中只读。目标项目须存在；folder 为相对目录名，可暂时不存在或离线，禁止空路径、绝对路径和 `..` 段。
- `original` 必须包含读取时的 `itemId` 和 `folder`，允许历史值为 `null`。记录已变化或相同项目已有该 folder 时返回 **409**；记录不存在返回 **404**，非法请求返回 **400**。

#### DELETE /api/items-match/:id（需鉴权）

- 请求体：`{"original":{"itemId":3,"folder":"032026_01-10MU"}}`，返回 `data: {"deleted":1}`。使用与修改相同的原值校验。
- 只删除这一条数据库关联，保留磁盘目录和文件。folder 的最后一条关联删除后，下次扫描可再次发现该 folder。

#### GET /api/matched-video（需鉴权）

- 参数：`itemId`、`root`（配置数组从 0 开始的索引）、`folder`、`filename`（相对 folder 的视频路径）。客户端使用详情返回的 `url`，浏览器播放器需追加 `token`；同样支持 `Authorization: Bearer ...`。
- 返回原始文件流，支持 HTTP Range 与 206 响应；不压缩文件流。路径及关联在每次请求时重新验证，禁止访问无关目录及通过符号链接越界。
- 失败：缺失/无效鉴权 → **401**；非法参数或越界路径 → **400**；配置路径、关联或视频已失效 → **404**。

#### POST /api/items（需鉴权）
- 说明：创建档案，创建后返回详情。
- 可提交 `matchFolders` 字符串数组创建多个文件夹关联，与 item 和 `reference_id` 在同一事务保存。关联目录允许暂时不存在。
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
- 文件夹关联与其他字段在同一事务保存。已有目录记录保留 `files_inside`，新增记录初始化为 0；删除关联只修改数据库，不操作磁盘目录。成功详情包含最新的 `matchFolders`、`isMatched` 和 `videoList`。
- 编辑面板“关联文件夹”提供多行输入，支持添加、修改、移除和重置；空白输入行忽略，清空所有行解除全部关联，点击保存后生效。
- `reference_id` 支持三态：省略则保留原关联，正整数则设置或替换关联，`null` 则解除关联。可单独提交此字段；数值必须为正整数、目标存在且不等于当前项目 ID，否则返回 HTTP **400**。允许链式直接关联，不递归解析；创建接口同样禁止自身关联。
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
- 列出全部定时任务。

#### POST /api/cmd/schedules（需鉴权）
- 创建定时任务。JSON 体：
  - `name`：命令名
  - `description`：可选说明/备注
  - `enabled`：可选，默认 `true`
  - `kind`：`once` | `cron`
  - `runAt`：一次性 RFC3339 时间（`kind=once`）
  - `cronExpr`：标准 5 段 cron（`kind=cron`，如 `0 3 * * *`）
  - `path` / `base` / `category` / `item`：按命令可选参数
  - `extraArgs`：可选，额外脚本参数数组 `[{ "name": "Foo", "value": "bar" }, ...]`；`name` 非空时追加为 Windows `-Foo bar` / Unix `--foo bar`（`_`→`-`，小写），`name` 须匹配 `^[A-Za-z][A-Za-z0-9_-]*$`；`name` 为空且 `value` 非空时作为位置参数只追加 `value`；`name` 与 `value` 皆空则忽略；`value` 禁止 `..` 与 `/` `\`
- 创建时校验脚本存在与参数安全；成功返回任务对象。

#### PUT /api/cmd/schedules/:id（需鉴权）
- 更新任务；修改 `runAt` 会重置一次性任务的 `onceDone`。

#### DELETE /api/cmd/schedules/:id（需鉴权）
- 删除任务并取消调度。

#### POST /api/cmd/schedules/:id/run（需鉴权）
- 立即异步执行一次（不将一次性任务标为 `onceDone`）。
- 成功响应：`{ success: true, data: { processId, name }, errorCode: 0 }`
  - `processId`：异步任务 ID
  - `name`：命令名，用于订阅 SSE：`GET /api/cmd/:name/stream?processId=...&token=...`
- 任务结束后后端回写该 schedule 的 `lastRunAt` / `lastStatus` / `lastMessage`。

进程启动时加载 `enabled` 任务：周期任务注册到 cron；一次性未完成且 `runAt` 已过会补跑。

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
