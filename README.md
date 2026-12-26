# w3modmgr · 巫师3 模组管理器

Go 后端（零依赖，标准库）+ Svelte/Vite 前端 + Tauri 外壳（脚手架）。
专门针对「游戏补丁后 mod 覆盖脚本过期 → 脚本编译失败 → 游戏起不来」这个痛点设计。

## 快速开始

```bash
# 方式一：Web 版（后端已内嵌前端产物）
backend/w3modmgr.exe            # 打开 http://127.0.0.1:8787/

# 方式二：桌面版（Tauri 外壳，自动拉起 Go sidecar 并开窗口）
src-tauri/target/release/w3modmgr.exe

# 重新构建（前端 → 后端 → sidecar → 桌面外壳）
./build.sh        # 或 Windows 下 build.bat
```

首次启动后可以在「总览」页扫描 Steam 库并选择游戏目录（也可以 `--game <路径>` 指定）。
配置、备份、补丁记录都放在 `%APPDATA%\w3modmgr\`。

桌面外壳的行为：启动时找 `w3modmgr-server`（Go 服务）→ 端口优先 8787，被占用就自动换空闲端口 →
等服务就绪后把窗口导航过去并显示；关窗口时一并结束 sidecar。

## 功能

| 页签 | 能力 |
| --- | --- |
| 总览 | 自动扫描所有 Steam 库定位 `The Witcher 3`；校验目录；提示本体文件缺失等问题 |
| Mods | 每个 mod 一条记录：**id**（随机生成、不可修改）、**名称**（可改）、**备注**（可改）、**Nexus**（mod id / 已装版本 / 最新版本）、**状态**、**文件**（大小 / 脚本 / 覆盖本体）。操作：**更新、备份、回滚、停用/启用、详情** |
| 体检 | 逐个对比 mod 覆盖脚本与本体 `content0\scripts`：列出本体有、mod 缺的**函数与类级变量**；检索本体（及其它 mod）是否调用了缺失函数，调用即标**致命**；检测多 mod 覆盖同一文件的冲突、是否已有 `mod0000_MergedFiles` |
| 体检 → 修补 | 把本体缺失的函数/变量按类名定位插入 mod 覆盖文件；写前自动备份，可一键回滚；保留原文件编码（UTF-8 / UTF-16）与换行 |
| 备份 | 备份列表、还原（可选覆盖）、删除 |
| Nexus | API Key 配置、按关键词/链接/ID 查 mod、文件列表、下载并安装；本地压缩包（zip/7z/rar）安装；**nxm:// 协议**（免费账号下载） |
| 日志 | 操作日志（最近 300 行） |

### 没有 Nexus 会员怎么下载：nxm:// 协议

API 的 `download_link.json` 对非会员返回 403（"this is for premium users only"），所以「下载并安装」
需要会员。非会员走 **nxm:// 协议**，这也是 Vortex / MO2 用的通道：

1. 在 Nexus 页 → **nxm:// 协议** 面板点「注册 nxm:// 协议」（只写 `HKCU\Software\Classes\nxm`，不需要管理员）。
2. 打开 mod 的 Files 标签，点 **Mod Manager Download**（浏览器若询问用哪个程序打开，选 w3modmgr）。
3. 浏览器把 `nxm://witcher3/mods/<id>/files/<fid>?key=…&expires=…` 交给 w3modmgr：
   - 有实例在跑 → 直接转交（`%APPDATA%\w3modmgr\runtime.json` 记着端口）；
   - 没有 → 自己起一个服务处理。
4. 用链接里的 `key` + `expires` 调同一个 `download_link.json` 拿到 CDN 直链 → 下载 → 安装 → 自动绑定 Nexus ID。
   已装过同一个 mod 时走「更新」（保留 id / 名称 / 备注，旧版本自动备份）。
5. 界面每 3 秒轮询最近一次 nxm 事件并弹提示；取消注册会还原之前的处理器（比如 Vortex）。

限制：每个文件需要你手动点一次（Nexus 就是要这一下）；作者关掉 Mod Manager Download 的文件仍需手动下载。
Collections 链接暂不支持。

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
│  ├─ nxm.go           nxm:// 链接解析、签名直链、协议注册、实例转发
│  ├─ nxmapi.go        nxm 相关 HTTP 接口
│  ├─ install.go       压缩包 → Mods\ 安装
│  ├─ textfile.go      编码/换行保留
│  └─ web/             前端构建产物（embed）
├─ frontend/           Svelte 4 + Vite 5
├─ src-tauri/          Tauri v2 外壳
│  ├─ src/main.rs      拉起 Go sidecar → 等就绪 → 导航并显示窗口 → 退出时回收
│  ├─ tauri.conf.json  窗口声明（先隐藏）、externalBin、图标
│  ├─ capabilities/    权限（含 sidecar 执行许可）
│  ├─ icons/           应用图标
│  └─ binaries/        w3modmgr-server-<triple>.exe（构建时生成，不入库）
├─ build.sh / build.bat / run.bat
```

## 构建环境

- Go 1.16+（`go.mod` 在 `backend/`，命令要在该目录执行）
- Node 18+（前端）
- 桌面版另需：Rust（stable，`x86_64-pc-windows-msvc`）+ Visual Studio 2022 的
  「使用 C++ 的桌面开发」工作负载 + Windows 10/11 SDK。
- 国内网络建议给 cargo 配镜像（`~/.cargo/config.toml` 用 `sparse+https://rsproxy.cn/index/`），
  否则首次拉 400 个 crate 会非常慢。

## 已知限制

- **桌面外壳的窗口创建尚未在真实桌面会话里验证**：`cargo build` 已通过（400 个 crate），
  sidecar 拉起、端口自避让、退出回收都已验证；但在本机由自动化会话启动时，WebView2 建窗会失败
  （`HRESULT(0x80070578) 无效的窗口句柄`）或挂住 —— 同一台机器上其它应用的 WebView2 正常，
  判断是启动会话/桌面的限制而非代码问题。请手动双击
  `src-tauri\target\release\w3modmgr.exe` 确认；若窗口正常，忽略本条。
  在此之前直接跑 `backend/w3modmgr.exe` 用浏览器界面，功能完全一致。
- **sidecar 名字不能与外壳 exe 同名**：tauri-plugin-shell 的 `sidecar()` 按「当前 exe 同目录」
  解析，名字与外壳（`w3modmgr.exe`）相同会导致外壳反复启动自己。已改名为 `w3modmgr-server`。
- **Nexus 直接下载需要会员**：API 拿下载直链是会员功能。非会员走 **nxm:// 协议**（见上文），
  或用「浏览器打开」手动下载再用「本地压缩包安装」。nxm 路径每个文件仍需手动点一次。
- **nxm:// 协议注册只支持 Windows**，且注册的是 Go 服务 exe（`w3modmgr.exe` / `w3modmgr-server.exe`）——
  浏览器拉起它时，有实例就转交，没有就自己起一个服务处理。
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
POST /api/nxm              GET  /api/nxm/last        GET  /api/nxm/handler
POST /api/nxm/register     POST /api/nxm/unregister
```
