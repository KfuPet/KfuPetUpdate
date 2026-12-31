// Package deploy 负责 KfuPet 在本机的生命周期：安装、升级、修复、卸载，
// 以及安装目录里那份常驻更新程序。
//
// 四条流程操作的是同一个安装目录、同一批注册表项与同一份常驻副本，
// 因此放在同一个包里：它们共享"先暂存再整体替换""先写卸载入口再写安装记录"
// 这类顺序约束，拆开反而要靠导入关系去表达耦合。
package deploy

import (
	"time"

	"kfupet-installer/internal/progress"
)

// Timeout 是安装/升级/修复允许的最长时间。
// 安装包为 70 MB 量级，远大于版本查询，因此不复用 release.CheckTimeout。
// 它兜底整次流程，不适合用来快速发现"地址不可用"——连接类超时见 internal/download。
const Timeout = 30 * time.Minute

// 各流程的阶段常量。取值本身就是界面上的文案（见 internal/progress），
// 界面直接拿步骤清单渲染，不需要另维护一份映射。
const (
	StageEnvDownloading  progress.Stage = "正在下载运行环境"
	StageEnvInstalling   progress.Stage = "正在安装运行环境"
	StageDownloading     progress.Stage = "正在下载安装包"
	StageVerifying       progress.Stage = "正在校验安装包"
	StageExtracting      progress.Stage = "正在解压安装包"
	StageApplying        progress.Stage = "正在安装文件"
	StageUpdatingUpdater progress.Stage = "正在更新更新程序"
	StageShortcuts       progress.Stage = "正在创建快捷方式"
	StageRegistering     progress.Stage = "正在写入安装信息"

	StageWaitingKfuPet   progress.Stage = "正在等待 KfuPet 退出"
	StageCheckingVersion progress.Stage = "正在检查新版本"

	StageRepairChecking progress.Stage = "正在检查安装完整性"
	StageRepairCore     progress.Stage = "正在修复程序文件"
	StageRepairLocal    progress.Stage = "正在修复安装信息"
)

// installStages 是安装步骤的固定顺序：运行环境排在最前，装好 KfuPet 才能启动。
// 其中 StageShortcuts 只在勾选了快捷方式时才真正执行，见 InstallStages。
var installStages = []progress.Stage{
	StageEnvDownloading, StageEnvInstalling,
	StageDownloading, StageVerifying, StageExtracting, StageApplying,
	StageUpdatingUpdater,
	StageShortcuts, StageRegistering,
}

// InstallStages 返回本次安装实际会执行的步骤序列，供界面展示进度。
func InstallStages(opts InstallOptions) []progress.Stage {
	stages := make([]progress.Stage, 0, len(installStages))
	for _, s := range installStages {
		if s == StageShortcuts && !opts.wantsShortcuts() {
			continue
		}
		// 不需要装运行环境时，跳过对应的两个阶段。
		if (s == StageEnvDownloading || s == StageEnvInstalling) && !opts.InstallEnv {
			continue
		}
		stages = append(stages, s)
	}
	return stages
}

// UpgradeStages 返回升级流程的步骤清单。
// 由桌宠拉起（要等它让位）时多一步等待；从主界面直接升级时本就没有别的进程在跑，
// 不需要这一步。其余步骤与安装共用，且升级不装运行环境、不建快捷方式，会自动跳过。
func UpgradeStages(waitKfuPet bool) []progress.Stage {
	stages := make([]progress.Stage, 0, len(installStages)+2)
	if waitKfuPet {
		stages = append(stages, StageWaitingKfuPet)
	}
	stages = append(stages, StageCheckingVersion)
	return append(stages, InstallStages(upgradeInstallOptions())...)
}

// RepairStages 返回本次修复的步骤清单。
// 只修本地项时没有下载/校验/解压这几步，步骤清单也就不该把它们列出来；
// 补回或更新常驻副本只是放置一个 exe、不需要解压，单独列一步。
func RepairStages(needCoreDownload, updater bool) []progress.Stage {
	stages := []progress.Stage{StageRepairChecking}
	if needCoreDownload {
		stages = append(stages, StageDownloading, StageVerifying, StageExtracting, StageRepairCore)
	}
	if updater {
		stages = append(stages, StageUpdatingUpdater)
	}
	return append(stages, StageRepairLocal)
}
