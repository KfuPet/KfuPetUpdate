// Package appinfo 汇总跨包共用的固定名称。
//
// 这些名字同时出现在安装、升级、修复、卸载与快捷方式里：写死在各处时，
// 改一个名字要满仓库搜，漏掉一处就是一个只在特定路径上才暴露的 bug。
package appinfo

const (
	// ExeName 是安装目录内 KfuPet 本体的文件名，也是判断"是否已安装"的依据。
	ExeName = "KfuPet.exe"
	// UpdaterName 是本程序在安装目录内的常驻副本名。
	// 安装完成后会把自身复制成这个名字，卸载入口与 KfuPet 的「检查更新」都指向它。
	UpdaterName = "KfuPetUpdate.exe"
	// InstallDirName 是安装目录在所选位置下使用的文件夹名。
	// 默认位置与"选了磁盘根目录时的自动填充"共用这一个名字，两处才不会各起一个名字。
	InstallDirName = "KfuPet"
	// InstallerAssetName 是发布版里安装器附件的缺省名。
	// 清单里的 installer.name 优先，缺名时用它兜底（GitHub / GitCode / Gitee 三处同名）。
	InstallerAssetName = "KfuPetInstall.exe"
	// ShortcutName 是快捷方式的文件名（不含 .lnk）。
	ShortcutName = "KfuPet"
	// TempDirPrefix 是临时副本目录的固定前缀，用于启动时清理历史残留。
	TempDirPrefix = "KfuPetUpdate-"
	// ManifestName 是随发布版一起上传的哈希清单文件名（由 gen-manifest.ps1 生成）。
	ManifestName = "KfuPet-manifest.json"
)
