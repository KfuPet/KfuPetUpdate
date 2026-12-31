# 发布与清单

## 一次发布要传三个附件

| 附件 | 来源 | 作用 |
| --- | --- | --- |
| KfuPet 安装包（zip） | KfuPet 仓库构建 | 安装/升级/修复的程序文件来源 |
| `KfuPet-manifest.json` | 发版流程产出（本仓库不含生成脚本） | 压缩包 sha256、根级文件逐个哈希、安装器自身信息 |
| `KfuPetInstall.exe` | `build.ps1` | 安装器本体，同时是用户机上常驻更新程序的新版本 |

三者必须上传到 GitHub、GitCode 与 Gitee 的**同一个 Release**。漏传 exe、或传了与清单 `installer.sha256` 对不上的那份，用户的更新程序就换不了。

## 清单要求

清单随 Release 一起上传。本仓库不再附带生成脚本，由发版流程自行产出，结构见下节；它必须包含三段内容：

- **zipSha256**：压缩包自身的 sha256，安装时用它校验安装包（镜像源的接口不提供摘要，只有清单能校验从镜像源下到的包）。
- **files**：随包发布的**根级**文件路径、sha256、大小，供「修复」逐文件校验。`Characters` 等子目录属于角色模型内容，用户可自行增删改，不收录。
- **installer**：本安装器的名字、sha256、大小与版本，供安装/升级/修复更新用户机上的常驻更新程序。

两条硬要求：

- 写成 UTF-8 无 BOM：Go 侧的 `encoding/json` 不认 BOM。
- `version` 与本次发布的 tag 归一后必须相同：镜像源可能挂着旧清单，版本对不上时安装器拒用该清单，否则会把版本不符的包判成"校验通过"。

清单与压缩包必须出自同一次发布：包内文件自证哈希不符时，修复会整体放弃，而不是把坏文件写进安装目录。

清单缺失时安装仍会继续，但校验退化为「发布接口摘要 → 文件大小 → 只确认是可读的 zip」；修复也只能查文件在不在，查不出"文件在但内容坏了"。

## 清单结构

```json
{
  "version": "0.0.10",
  "zipSha256": "<压缩包 sha256>",
  "files": [
    { "path": "KfuPet.exe", "sha256": "<文件 sha256>", "size": 123 }
  ],
  "installer": {
    "name": "KfuPetInstall.exe",
    "sha256": "<安装器 sha256>",
    "size": 123,
    "version": "4.0.0"
  }
}
```

`files` 只含根级文件；找不到安装器时不生成 `installer` 段，本次发布也就不会更新用户机上的常驻更新程序。安装器版本取自 exe 资源里的 `FILEVERSION`，与运行时的判定同源（见 `docs/internals.md`）。

## 构建

```powershell
.\build.ps1          # 资源有更新才重新生成 syso，然后打包到 dist/KfuPetInstall.exe
.\build.ps1 -Run     # 打包后立即启动（会弹 UAC）
```

- `app_windows_amd64.syso` 由 `app.rc`（图标 + 版本信息 + 清单）经 `windres` 编译而来，已随仓库提交。
- **只有修改了 `icon/app.ico`、`app.rc` 或 `app.manifest` 时才需要重新生成并提交**：`go generate ./...`（等价于 `windres -c 65001 app.rc -O coff -o app_windows_amd64.syso`）。`-c 65001` 指定 UTF-8 源，否则 `app.rc` 里的中文在 exe 属性里会乱码。
- 版本号在 `app.rc` 的 `FILEVERSION` 里；改动后必须重新生成 syso 并提交，否则清单里的 `installer.version` 与实际文件不符。哈希判定仍然有效，版本只影响"方向"判断与给人看的文案。

## CI

GitHub Actions 在 windows-latest 上跑 `go vet`、`go build`、`go test`，用 MSYS2 提供 gcc（Fyne 依赖 CGO）。仓库只面向 Windows，平台实现靠这个 job 覆盖编译。

## 发版前本地验证

`test-upgrade.bat` 把一份发布 zip 铺成"已安装"现场，用于测升级、修复与卸载，省去每次真装：

1. 把 KfuPet 的发布 zip 放到脚本同目录；
2. 直接运行脚本（会自动请求管理员权限）；
3. 打开 `dist\KfuPetInstall.exe`，主界面进入"已安装"状态。

脚本与真实安装一致的部分：解压到 `%ProgramFiles%\KfuPet`（含单一顶层目录上提）、放入常驻副本 `KfuPetUpdate.exe`、建公共桌面/开始菜单快捷方式、写 `HKLM\Software\KfuPet` 安装记录（并删掉 HKCU 旧记录）。

两点需要注意：

- 第一个参数可指定写入注册表的本地版本，**默认 `0.0.0`**——故意压低，让线上版本恒为"更新"；重跑一次即可重置现场。
- 它**不写标准卸载入口**，所以「应用和功能」里不会出现 KfuPet，且「修复」体检会把"卸载入口缺失"列为待修项——这是预期行为，不是故障。

脚本内容须保持纯 ASCII：cmd 解析含多字节字符的批处理会错位。

## 已知风险

- exe 未签名，可能触发 SmartScreen 与杀软误报。
- 三附件目前靠手工上传，容易漏传或传错版本。
