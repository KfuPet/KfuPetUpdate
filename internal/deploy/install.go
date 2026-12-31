package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"kfupet-installer/internal/appinfo"
	"kfupet-installer/internal/archive"
	"kfupet-installer/internal/dotnet"
	"kfupet-installer/internal/download"
	"kfupet-installer/internal/fsx"
	"kfupet-installer/internal/progress"
	"kfupet-installer/internal/release"
	"kfupet-installer/internal/shortcut"
	"kfupet-installer/internal/version"
	"kfupet-installer/internal/winreg"
)

// InstallOptions 是安装向导第二页收集的选项。
type InstallOptions struct {
	Desktop    bool // 创建桌面快捷方式
	StartMenu  bool // 创建开始菜单快捷方式
	InstallEnv bool // 一并安装运行环境（缺少 .NET 桌面运行时时提供）
}

// wantsShortcuts 表示安装后是否需要创建快捷方式。
func (o InstallOptions) wantsShortcuts() bool {
	return o.Desktop || o.StartMenu
}

// shortcutTargets 返回本次安装要创建的快捷方式落点。
func (o InstallOptions) shortcutTargets() []shortcut.Target {
	var targets []shortcut.Target
	if o.Desktop {
		targets = append(targets, shortcut.Desktop)
	}
	if o.StartMenu {
		targets = append(targets, shortcut.StartMenu)
	}
	return targets
}

// InstallResult 是一次安装的产物。
type InstallResult struct {
	State      State    // 安装后的状态
	EnvSkipped bool     // 运行环境未能自动装好（下载地址均失败），需引导用户手动安装
	Warnings   []string // 降级处理的问题（如快捷方式重试后仍建不出来），供界面提示
}

// installerSource 是本次安装使用的安装包文件来源。
type installerSource struct {
	path     string            // 安装包在磁盘上的路径（临时文件）
	art      *release.Artifact // 用于校验的发布信息产物
	manifest *release.Manifest // 发布版附带的哈希清单；取不到时为 nil，退回发布信息校验
	cleanup  func()            // 用完后的清理动作（删除临时文件）
}

// resolveInstallerSource 准备本次安装要用的安装包：下载到临时文件，用完删除。
func resolveInstallerSource(ctx context.Context, rel *release.Info, report progress.Func) (installerSource, error) {
	if rel == nil {
		return installerSource{}, errors.New("缺少发布信息，无法安装")
	}

	art, err := rel.ArtifactFor()
	if err != nil {
		return installerSource{}, err
	}
	// art 只用于校验，固定取选定源的产物（其接口附带摘要时用它核对，镜像源没有摘要）；
	// 下载则按候选列表逐个尝试，可能最终来自镜像源。
	path, err := downloadArtifact(ctx, rel.ArtifactsFor(), kindPackage, report)
	if err != nil {
		return installerSource{}, err
	}
	// 清单以选定源为优先。镜像源（GitCode / Gitee）的接口不提供摘要，正是靠清单才能校验
	// 从它下到的包；取不到清单时退回原有的逐级降级校验。
	man, _ := release.FetchManifest(ctx, rel)
	return installerSource{path: path, art: art, manifest: man, cleanup: func() { os.Remove(path) }}, nil
}

// versionForInstall 返回本次安装要记录的版本号。
// 取自发布信息；缺失时记"未知"，不让安装因为一个展示用的版本号而失败。
func versionForInstall(rel *release.Info) string {
	if rel != nil && rel.Version != "" {
		return version.Normalize(rel.Version)
	}
	return "未知"
}

// ensureDesktopRuntime 下载并静默安装运行环境；本机已装好时直接返回。
// 下载失败时返回错误，由调用方决定跳过，不阻断主流程。
// 失败时把对应阶段标注为失败，界面据此画红叉，不再随流程推进画成对勾。
func ensureDesktopRuntime(ctx context.Context, report progress.Func) error {
	if dotnet.Detect().Present {
		return nil
	}

	path, err := downloadEnvInstaller(ctx, report)
	if err != nil {
		progress.Fail(report, StageEnvDownloading)
		return err
	}
	defer os.Remove(path)

	// 下载失败时可能落地一个 HTML 错误页；执行前先确认是可执行文件。
	if !dotnet.LooksLikeExecutable(path) {
		progress.Fail(report, StageEnvDownloading)
		return fmt.Errorf("下载到的运行环境安装包不可用")
	}

	progress.Report(report, StageEnvInstalling)
	if err := dotnet.InstallSilent(path); err != nil {
		progress.Fail(report, StageEnvInstalling)
		return err
	}
	return nil
}

// downloadEnvInstaller 从微软官方构建站下载运行环境安装包，返回落地的临时文件路径。
func downloadEnvInstaller(ctx context.Context, report progress.Func) (string, error) {
	req := download.Request{
		URL:    dotnet.DownloadURL,
		Suffix: ".exe",
		Label:  "运行环境",
		Stage:  StageEnvDownloading,
	}
	path, err := download.First(ctx, []download.Request{req}, report)
	if err != nil {
		return "", fmt.Errorf("运行环境下载失败：%w", err)
	}
	return path, nil
}

// Install 把发布版安装到 installDir（升级走同一套流程）：
// 安装运行环境 → 下载安装包 → 校验 → 解压 →
// 替换安装目录 → 创建快捷方式 → 写入注册表。
// 过程中任何一步失败都不会留下半成品安装：新文件先落在暂存目录，
// 全部就绪后才整体替换，替换失败会回滚旧目录。
func Install(ctx context.Context, rel *release.Info, installDir string, opts InstallOptions, report progress.Func) (InstallResult, error) {
	// 正在运行时安装目录内的文件被占用，无法替换，先让用户退出。
	// （优雅关闭协议尚未实现，这里只做拦截。）
	if KfuPetRunning(installDir) {
		return InstallResult{}, fmt.Errorf("KfuPet 正在运行，请先退出后再试")
	}

	// 自身就住在目标目录里时，整体替换会连自己一起搬走/覆盖，先拦下。
	// 正常流程中调用方已交棒给临时副本，这里只是兜底。
	if fsx.IsSelfWithin(installDir) {
		return InstallResult{}, fmt.Errorf("更新程序正运行于安装目录内，请更换安装位置")
	}

	// 运行环境排在最前：装好 KfuPet 才跑得起来。
	// 候选地址都拿不到时只记录待办、不阻断主流程，安装结束后由界面引导用户手动安装。
	envSkipped := false
	// 降级处理的提示：只影响界面最后多一句说明，不参与成功与否的判定。
	var warnings []string
	if opts.InstallEnv {
		if err := ensureDesktopRuntime(ctx, report); err != nil {
			envSkipped = true
		}
	}

	// 取到本次要用的安装包：下载到临时文件，校验后使用。
	src, err := resolveInstallerSource(ctx, rel, report)
	if err != nil {
		return InstallResult{}, err
	}
	defer src.cleanup()

	if err := release.VerifyArchive(src.path, src.art, src.manifest, report); err != nil {
		return InstallResult{}, err
	}

	// 暂存目录与安装目录同级，保证最后的 rename 在同一卷内，可以整体替换。
	stagingDir := installDir + ".new"
	if err := os.RemoveAll(stagingDir); err != nil {
		return InstallResult{}, err
	}
	defer os.RemoveAll(stagingDir)

	progress.Report(report, StageExtracting)
	if err := archive.ExtractZip(src.path, stagingDir); err != nil {
		return InstallResult{}, err
	}

	// 包结构校验：剥掉顶层目录后，程序应直接位于暂存目录根下。
	if info, err := os.Stat(filepath.Join(stagingDir, appinfo.ExeName)); err != nil || info.IsDir() {
		return InstallResult{}, fmt.Errorf("安装包结构异常：根目录下未找到 %s", appinfo.ExeName)
	}

	progress.Report(report, StageApplying)
	if err := fsx.ReplaceDir(stagingDir, installDir); err != nil {
		return InstallResult{}, err
	}

	// 放置常驻更新程序：卸载入口与 KfuPet 的「立即更新」都指向这个固定位置，
	// 用户删掉当初下载的 updater 也不影响后续卸载与升级。发布版带了更新的
	// 安装器时换成发布版这一份，否则复制自身；失败只降级为警告，
	// 不因为"顺带更新更新程序"没成而把整次安装判为失败。
	warn, err := PlaceUpdater(ctx, rel, src.manifest, installDir, report)
	if err != nil {
		return InstallResult{}, err
	}
	if warn != "" {
		warnings = append(warnings, warn)
	}

	if opts.wantsShortcuts() {
		progress.Report(report, StageShortcuts)
		// 快捷方式只是入口，建不出来不影响已经装好的程序本体，也不该把整次安装判为失败：
		// CreateAt 内部已重试过，仍失败就记一条提示继续装下去（可事后用「修复」补）。
		if err := shortcut.CreateAt(installDir, opts.shortcutTargets()); err != nil {
			warnings = append(warnings, "快捷方式创建失败："+err.Error()+"。可用主界面的「修复」重试。")
		}
	}

	progress.Report(report, StageRegistering)
	rec := winreg.InstallRecord{InstallPath: installDir, DisplayVersion: versionForInstall(rel)}

	// 先写标准卸载入口，再写自己的安装记录：后者是"已安装"的唯一依据，
	// 放在最后写，前面的失败就不会留下"记录已存在但安装未完成"的状态。
	if err := winreg.WriteUninstallEntry(UninstallEntry(installDir, rec.DisplayVersion)); err != nil {
		return InstallResult{}, fmt.Errorf("写入卸载入口失败：%w", err)
	}
	if err := winreg.WriteInstallRecord(rec); err != nil {
		return InstallResult{}, fmt.Errorf("写入安装信息失败：%w", err)
	}

	return InstallResult{
		State:      State{Installed: true, Path: rec.InstallPath, Version: rec.DisplayVersion},
		EnvSkipped: envSkipped,
		Warnings:   warnings,
	}, nil
}

// Launch 启动安装目录内的 KfuPet。
// 本进程以管理员身份运行，子进程会继承同样的权限（不会再弹 UAC）。
// 只负责拉起，不等它退出。
func Launch(installDir string) error {
	cmd := exec.Command(filepath.Join(installDir, appinfo.ExeName))
	cmd.Dir = installDir
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 KfuPet 失败：%w", err)
	}
	return nil
}

// artifactKind 描述一类发布产物的下载特征：临时文件后缀、所属阶段与出错文案里的名字。
type artifactKind struct {
	suffix string         // 临时文件后缀（如 ".zip" / ".exe"）
	stage  progress.Stage // 汇报进度时使用的阶段
	label  string         // 出错文案里的产物名（如「安装包」「更新程序」）
}

var (
	kindPackage = artifactKind{suffix: ".zip", stage: StageDownloading, label: "安装包"}
	kindUpdater = artifactKind{suffix: ".exe", stage: StageUpdatingUpdater, label: "更新程序"}
)

// requests 把一组候选产物转成下载请求，保持原有顺序。
func (k artifactKind) requests(arts []release.Artifact) []download.Request {
	out := make([]download.Request, 0, len(arts))
	for _, a := range arts {
		out = append(out, download.Request{
			URL:      a.DownloadURL,
			Expected: a.Size,
			Suffix:   k.suffix,
			Label:    k.label,
			Stage:    k.stage,
		})
	}
	return out
}

// downloadArtifact 把发布产物下载到临时文件，返回其路径。
// candidates 是同一个产物的候选直链（选定源在前，镜像源在后），
// 探测排序、换源与重试都在 internal/download 里完成。
func downloadArtifact(ctx context.Context, candidates []release.Artifact, kind artifactKind, report progress.Func) (string, error) {
	return download.First(ctx, kind.requests(candidates), report)
}
