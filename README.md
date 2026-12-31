# KfuPetInstall

KfuPet 配套的安装、更新、卸载程序：Go + Fyne 的 Windows 桌面应用。负责把 KfuPet 装到本机、按需代装 .NET 桌面运行时、在桌宠发起时完成升级，以及修复与卸载；安装目录内始终维护一份常驻更新副本。

> 本工具为独立部署程序，仅通过网络获取并分发配套 KfuPet 程序。KfuPet 本体为独立作品，使用 AGPL-3.0 许可证，详见其独立仓库。

一次发布包含三个附件，必须上传到同一个 Release：KfuPet 的安装包（zip）、哈希清单 `KfuPet-manifest.json`、安装器 `KfuPetInstall.exe` 本身。

## 功能一览

| 能力 | 入口 | 要点 |
| --- | --- | --- |
| 安装 | 主界面「安装」 | 向导选位置与快捷方式，下载 → 校验 → 整目录替换 → 写注册表；缺 .NET 桌面运行时可一并静默安装 |
| 升级 | 仅由 KfuPet 发起 | 桌宠带 `--action=update --wait-pid` 拉起常驻副本，确认后等它退出、整体替换，完成后自动拉起 |
| 修复 | 主界面「修复」 | 体检常驻副本、快捷方式、安装信息、本体文件，只覆盖校验不通过的文件，不动 `Characters` 等个人内容 |
| 卸载 | 主界面「卸载」或「应用和功能」 | 先删文件、最后删注册表；可选保留个人数据；会清开机自启项 |
| 自更新 | 随安装/升级/修复进行 | 用发布版附带的安装器替换安装目录里的常驻副本，没有独立更新通道 |

各流程的完整行为见 `docs/usage.md`，多源与校验见 `docs/update-sources.md`，实现约束见 `docs/internals.md`。

## 环境要求

- Go 1.27+
- Windows，装有 MSYS2 / MinGW（含 `gcc`）：Fyne 桌面程序依赖 CGO 编译
- 图标、版本信息与应用程序清单已编译成 `cmd/KfuPetInstall/app_windows_amd64.syso` 并随仓库提交，clone 后无需额外工具链即可编译；仅当改动图标、`app.rc` 或 `app.manifest` 时才需要 `windres` 重新生成

## 构建与运行

```powershell
# 一键构建（推荐）：资源有更新才重新生成 syso → 打包到 dist/KfuPetInstall.exe
.\build.ps1

# 打包后立即启动（会弹 UAC）
.\build.ps1 -Run
```

手动执行等价命令：

```powershell
# 运行：启动即请求管理员权限 → 闪屏查询最新版本 → 主界面
# go run 的控制台会附在当前终端上，属正常现象
go run ./cmd/KfuPetInstall

# 打包：-H=windowsgui 必须带（否则双击会多出黑色控制台窗口）；
# -s -w 剥离符号表与调试信息，-trimpath 去掉编译机路径
New-Item -ItemType Directory -Force -Path dist | Out-Null
go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/KfuPetInstall.exe ./cmd/KfuPetInstall
```

`app.manifest` 声明 `requireAdministrator`：安装要写入 `%ProgramFiles%` 并创建快捷方式，因此 exe 每次启动都会弹 UAC。

资源对象只在图标、版本信息或清单变更后才需要重新生成（需 MSYS2 的 `windres`）：

```powershell
go generate ./...
# 等价于在 cmd/KfuPetInstall/ 下执行：
# windres -c 65001 app.rc -O coff -o app_windows_amd64.syso
```

`-c 65001` 指定源文件为 UTF-8；缺省时 `windres` 按本地代码页（GBK）解析，`app.rc` 里的中文（如「文件说明」）会在 exe 属性中显示为乱码。

## 发版

1. 构建 `dist/KfuPetInstall.exe`（`build.ps1`）；
2. 用 `gen-manifest.ps1` 生成 `KfuPet-manifest.json`（zip 不存在时会自动打包，已存在的包不覆盖）；
3. 把 zip、清单、`KfuPetInstall.exe` 三个附件传到 GitHub、GitCode 与 Gitee 的同一个 Release。

```powershell
.\gen-manifest.ps1 -Dir ..\dit\KfuPet-windows-amd64 -Zip ..\dit\KfuPet-windows-amd64.zip -Version v0.0.10
```

清单规范、自动打包与逐文件核对、发版前本地验证，见 `docs/release.md`。

## 仓库地图

- `build.ps1`：一键构建（按需重生成 syso → 打包 exe）；须保持 UTF-8 with BOM
- `gen-manifest.ps1`：生成发布清单；须保持 UTF-8 with BOM
- `test-upgrade.bat`：本地伪造一次安装，用于测升级/修复/卸载；须保持纯 ASCII（cmd 解析多字节字符会错位）
- `cmd/KfuPetInstall/`：主程序，唯一编译入口，只保留界面与装配
  - `main.go` 界面与状态机；`installer.go` 安装流程编排；`upgrade.go` / `upgrade_ui.go` 升级
  - `repair.go` / `repair_ui.go` 修复；`uninstall.go` 卸载；`cli.go` 命令行
  - `selfcopy.go` 临时副本交棒与残留清理；`install.go` 安装状态检测；`updater.go` 常驻副本自身的更新
  - `shortcut_windows.go` 快捷方式；`app.rc` / `app.manifest` / `app_windows_amd64.syso` 资源；`icon/` 图标素材
- `internal/appinfo/`：跨包共用的固定名称（本体、常驻副本、清单文件名等）
- `internal/progress/`：进度契约——阶段类型、进度结构与汇报回调
- `internal/release/`：三个更新源、发布信息、哈希清单与安装包校验
- `internal/download/`：下载重试、多候选探测与字节进度
- `internal/archive/`：安装包解压、顶层目录剥壳与 zip-slip 防护
- `internal/fsx/`：自身路径判断、原子替换、落盘复制与占用检测
- `internal/version/`：版本号归一与比较
- `internal/winapi/`：单实例锁与忙闲标记、系统弹窗、进程启动/等待/终止、临时副本自删、PE 版本资源读取、系统地区判定
- `internal/winreg/`：安装记录与标准卸载入口（HKLM 为主、兼容 HKCU，固定 64 位视图，写后落盘）
- `internal/dotnet/`：.NET 桌面运行时检测、静默安装与手动下载引导
- `internal/uifx/`：动效组件——滑入淡入 `slide.go`、遮罩渐隐渐显 `cover.go`、缓动 `easing.go`、跳动省略号 `dots.go`、步骤清单 `steps.go`、结果标记 `mark.go`、彩带 `confetti.go`、流光进度条 `progress.go`、阶段标题淡出换字 `textpulse.go`
- `docs/`：流程、多源、实现与发版文档
- `dist/`：打包输出目录（已在 `.gitignore` 忽略）

## 已知限制

- exe 未签名，可能触发 SmartScreen 或杀软误报；临时副本的自删、修复时"写临时文件再改名"都属于杀软敏感动作。
- 每次启动都会弹 UAC（清单要求管理员权限）。
- 安装、升级与修复的程序文件部分依赖发布信息可获取：拿不到就没有可信哈希，此时宁可装不上，也不按不明来源写盘。取舍理由见 `docs/usage.md`。
- 三个 Release 附件目前靠手工上传，容易漏传或传错版本。

## 文档

- `docs/usage.md`：安装、升级、修复、卸载的完整行为，命令行参数与单实例约定
- `docs/update-sources.md`：三个更新源、地区优先级、版本比较、安装包校验与下载重试
- `docs/internals.md`：单实例与临时副本、落盘与原子替换、注册表视图、自更新判定等实现约束
- `docs/release.md`：发布清单规范、自动打包与校验、发版前本地验证

## License

本仓库代码采用 MIT 许可证开源，全文见仓库根目录的 LICENSE。

> 本仓库是 KfuPet 组织下的独立仓库，与 KfuPet 主仓库分别授权：MIT 仅覆盖本仓库的代码；本工具运行时从 KfuPet 发布版下载并安装其本体，那部分仍按 AGPL-3.0 授权，其源码与二进制不在本仓库中。
