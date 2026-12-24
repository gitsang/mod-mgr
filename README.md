# w3modmgr · 巫师3 模组管理器

Go 后端（零依赖，标准库）+ Svelte/Vite 前端 + Tauri 外壳（脚手架）。
专门针对「游戏补丁后 mod 覆盖脚本过期 → 脚本编译失败 → 游戏起不来」这个痛点设计。

## 快速开始

```bash
# 直接运行（后端已内嵌前端产物）
backend/w3modmgr.exe            # 打开 http://127.0.0.1:8787/

# 重新构建
./build.sh        # 或 Windows 下 build.bat
```

首次启动后可以在「总览」页扫描 Steam 库并选择游戏目录（也可以 `--game <路径>` 指定）。
配置、备份、补丁记录都放在 `%APPDATA%\w3modmgr\`。

## 功能

| 页签 | 能力 |
| --- | --- |
| 总览 | 自动扫描所有 Steam 库定位 `The Witcher 3`；校验目录；提示本体文件缺失等问题 |
| Mods | 每个 mod 一条记录：**id**（随机生成、不可修改）、**名称**（可改）、**备注**（可改）、**Nexus**（mod id / 已装版本 / 最新版本）、**状态**、**文件**（大小 / 脚本 / 覆盖本体）。操作：**更新、备份、回滚、停用/启用、详情** |
| 体检 | 逐个对比 mod 覆盖脚本与本体 `content0\scripts`：列出本体有、mod 缺的**函数与类级变量**；检索本体（及其它 mod）是否调用了缺失函数，调用即标**致命**；检测多 mod 覆盖同一文件的冲突、是否已有 `mod0000_MergedFiles` |
| 体检 → 修补 | 把本体缺失的函数/变量按类名定位插入 mod 覆盖文件；写前自动备份，可一键回滚；保留原文件编码（UTF-8 / UTF-16）与换行 |
| 备份 | 备份列表、还原（可选覆盖）、删除 |
| Nexus | API Key 配置、按关键词/链接/ID 查 mod、文件列表、下载并安装；本地压缩包（zip/7z/rar）安装 |
| 日志 | 操作日志（最近 300 行） |

### mod 数据模型与 Nexus 绑定

每个 mod 在 `%APPDATA%\w3modmgr\registry.json` 里有一条记录，按游戏目录分组：

| 字段 | 说明 |
| --- | --- |
| `id` | 随机生成（`m_` + 12 位十六进制），**分配后永不改变**，所有操作都按 id 走 |
| `name` / `note` | 显示名称与备注，随时可改（只写注册表，不动磁盘） |
| `dirName` | 磁盘目录名（不含 `off_` 前缀），启用/停用/重命名时自动同步 |
| `nexus` | `modId` / `fileId` / 已装 `version` / `latestVersion` / 绑定方式 / 上次检查时间 |
| `health` | 最近一次体检的结论缓存（fatal / warn / ok） |
| `source` | `install`（本工具装的）/ `scan`（扫描发现的旧 mod） |

绑定 Nexus ID 的四条路径：

1. **安装时自动绑定**：从 Nexus 页「下载并安装」的 mod 自动写入 `modId` + 文件版本。
2. **包内链接识别**：扫描 mod 目录里的小文本文件（README / ini / json 等）里的 nexus 链接。
3. **名称匹配**：用目录名生成多组搜索词（原样、去 `mod` 前缀、驼峰拆词、词典分词）搜 Nexus，
   规范化后名字完全相等且候选唯一，或强前缀匹配且无并列候选时才自动绑定。
4. **手动绑定**：详情里填 Nexus 链接或 mod ID；自动识别给出候选列表时也可以一键采用。

绑定后即可「检查更新」（比较已装版本与最新主文件版本），「更新」会先备份再下载替换目录内容，
id / 名称 / 备注保持不变；出问题用「回滚」还原。

### 启用/停用怎么做的

游戏只加载 `Mods\` 下**以 `mod` 开头**的目录，所以：

- 停用：`modXxx` → `off_modXxx`（可逆，不动文件内容）
- 启用：`off_modXxx` → `modXxx`；若 `mods.settings` 里被游戏内菜单禁用，会顺手改成启用（改前备份）

### 过期检测为什么能定位到「谁坏了」

巫师3 的脚本 mod 常常整文件覆盖本体脚本。游戏打补丁后，本体新增了函数（例如
`GetIsLastUsedSignTimerFinished`），而旧版覆盖文件里没有 → 本体其它脚本一调用就编译失败。
工具会：

1. 解析本体与 mod 两份 `.ws`，提取类、函数、类级变量；
2. 求差集得到缺失项；
3. 在本体脚本与所有已启用 mod 脚本里检索 `名字(` 的调用点，排除定义行本身；
4. 有调用点 → 致命（游戏起不来），没有 → 警告（可能是死代码）。

## 目录结构

```
w3modmgr/
├─ backend/            Go 后端（go:embed 打包前端）
│  ├─ main.go          启动/参数
│  ├─ server.go        HTTP 路由 + 静态资源
│  ├─ steam.go         Steam 库扫描、目录校验
│  ├─ mods.go          mod 扫描、启用停用、备份还原
│  ├─ registry.go      mod 注册表（id/名称/备注/nexus/体检缓存）与状态派生
│  ├─ detect.go        Nexus ID 自动识别（包内链接 + 名称搜索匹配）
│  ├─ update.go        检查更新、更新安装、手动绑定/解绑
│  ├─ ops.go           详情、按 id 回滚、目录重命名
│  ├─ wsparse.go       WitcherScript 解析（类/函数/变量块定位）
│  ├─ analyze.go       过期覆盖检测、冲突与合并检测、调用点索引
│  ├─ patch.go         自动修补与回滚
│  ├─ nexus.go         Nexus API、下载、解压
│  ├─ install.go       压缩包 → Mods\ 安装
│  ├─ textfile.go      编码/换行保留
│  └─ web/             前端构建产物（embed）
├─ frontend/           Svelte 4 + Vite 5
├─ src-tauri/          Tauri v2 外壳（脚手架，见下）
├─ build.sh / build.bat / run.bat
```

## 已知限制

- **Tauri 外壳尚未验证编译**：本机没有 Rust/cargo。`src-tauri/` 是按 v2 写的脚手架
  （sidecar 启动 Go 服务 + 窗口指向 `127.0.0.1:8787`）。装好 Rust 与 MSVC 后可执行
  `cargo tauri build`（需先把 `backend/w3modmgr.exe` 复制为
  `src-tauri/binaries/w3modmgr-x86_64-pc-windows-msvc.exe`，`build.sh` 会自动做）。
  在此之前，直接跑 `backend/w3modmgr.exe` 用浏览器界面功能完全一致。
- **Nexus 直接下载需要会员**：API 拿下载直链是会员功能。非会员可用「浏览器打开」手动下载，
  再用「本地压缩包安装」。
- **自动修补是实验性**：它只做「把本体缺失的函数/变量块插进 mod 文件的对应类」。
  如果 mod 与本体的差异不只是「缺函数」（比如改了函数体、删了本体逻辑），仍需用
  Remastered 版 Script Merger 或等作者更新。修补前会自动备份，随时可回滚。
- 备份与补丁记录存在 `%APPDATA%\w3modmgr\`，不在游戏目录里（避免被游戏或 Steam 校验波及）。
- Nexus API Key 以明文存在 `config.json`，请勿外传。

## 常用命令

```bash
backend/w3modmgr.exe --port 8787 --game "Z:\...\The Witcher 3"   # 指定目录
backend/w3modmgr.exe --open=false                                # 不自动开浏览器
```

调试可直接打 API：

```
GET  /api/state            GET  /api/mods           GET  /api/mods/detail?id=
POST /api/mods/meta        POST /api/mods/toggle    POST /api/mods/backup
POST /api/mods/rollback    POST /api/mods/update    POST /api/mods/bind
POST /api/mods/unbind      POST /api/mods/detect    POST /api/mods/check-updates
POST /api/mods/rename-dir  POST /api/mods/forget
GET  /api/analysis         POST /api/patch/plan     POST /api/patch/apply
GET  /api/patch/backups    POST /api/patch/rollback GET  /api/backups
POST /api/backups/restore  POST /api/install/local  POST /api/install/upload
GET  /api/nexus/mod?q=     GET  /api/nexus/files?modId=
```
