package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"kfupet-installer/internal/deploy"
	"kfupet-installer/internal/dotnet"
	"kfupet-installer/internal/fsx"
	"kfupet-installer/internal/progress"
	"kfupet-installer/internal/release"
	"kfupet-installer/internal/uifx"
	"kfupet-installer/internal/winapi"
)

// installPhase 表示界面当前处于安装流程的哪个位置。
type installPhase int

const (
	phaseIdle           installPhase = iota // 不在流程中，展示主界面
	phaseChooseDir                          // 向导第一步：选择安装位置
	phaseOptions                            // 向导第二步：安装选项
	phaseRunning                            // 正在安装
	phaseDone                               // 安装完成
	phaseFailed                             // 安装失败
	phaseUpgrading                          // 正在升级
	phaseUpgradeDone                        // 升级完成
	phaseUpgradeFailed                      // 升级失败
	phaseRepairChecking                     // 修复第一步：体检
	phaseRepairing                          // 正在修复
	phaseRepairDone                         // 修复完成
	phaseRepairFailed                       // 修复失败
)

// appState 是界面的全部可变状态；每次变化后整体重建界面。
// 它只描述"现在是什么样"，不含任何操作逻辑——操作都在 controller 的方法上。
type appState struct {
	rel      *release.Info // 远端发布信息；查询失败时为 nil
	checkErr error         // 版本查询失败原因
	st       deploy.State  // 本机安装状态
	env      dotnet.State  // 本机运行环境（.NET 桌面运行时）检测结果

	phase      installPhase
	targetDir  string                // 本次安装的目标目录
	opts       deploy.InstallOptions // 本次安装的选项
	progress   progress.Progress     // 最近一次进度汇报
	installErr error                 // 安装/升级/修复失败原因
	waitKfuPet bool                  // 升级是否由桌宠拉起：决定升级步骤清单是否含「等待退出」
	repair     deploy.RepairPlan     // 本次修复的体检结论与执行清单
	warnings   []string              // 本次流程中被降级为警告的问题，结果页据此多提示一句
}

// uiHandlers 是主界面各操作入口。
// 已安装状态下没有「升级」：升级要先把 KfuPet 关掉，而只有 KfuPet 自己知道
// 什么时候能退，因此升级只由它发起（`--action=update`）；手动入口提供的是「修复」——
// 补齐被杀软清掉或被误删的文件与安装信息（见 README「修复流程」）。
type uiHandlers struct {
	retryCheck func()
	install    func()
	repair     func()
	uninstall  func()
}

// flowHandlers 是安装向导各页面的操作入口。
type flowHandlers struct {
	browse       func()     // 第一步：自定义安装位置
	next         func()     // 第一步 → 第二步
	back         func()     // 第二步 → 第一步
	install      func()     // 第二步 → 开始安装
	retry        func()     // 安装失败后按当前选项重试
	backToMain   func()     // 安装失败后返回主界面
	launch       func()     // 安装完成后启动 KfuPet 并退出 updater
	quit         func()     // 安装完成后不启动，直接退出 updater
	setDesktop   func(bool) // 勾选/取消桌面快捷方式
	setStartMenu func(bool) // 勾选/取消开始菜单快捷方式
}

// controller 持有界面状态与各流程的启动逻辑。
//
// 这些逻辑原先全躺在 runGUI 的闭包里，靠闭包互相引用串联：改一条流程要在千行函数里
// 穿线，也看不清某个状态是在哪里被改的。收成方法后，界面只负责把状态渲染出来、
// 把用户操作转成一次方法调用，流程之间的分界由 render 的 phase 分派显式表达。
type controller struct {
	app     fyne.App
	win     fyne.Window
	cmd     command
	checker *release.Checker

	state appState

	// 进行中页面（安装/升级/修复）创建一次后原地更新，不随 render 重建：
	// 步骤清单的画勾、进度条流光等动画才能连续播放。
	installing *installingView

	lastPhase installPhase // 上次渲染的阶段：只有阶段变了才播放整页过渡

	upgradeDir        string // 本次升级的目标安装目录，失败重试时复用
	uninstallPrompted bool   // 标准卸载入口只自动弹一次确认框，避免重试查询时重复弹出
	logoFadePending   bool   // 闪屏 Logo 渐隐后，主界面 Logo 接着渐显
}

func newController(cmd command, a fyne.App, w fyne.Window) *controller {
	return &controller{
		app:       a,
		win:       w,
		cmd:       cmd,
		checker:   release.NewChecker(),
		lastPhase: installPhase(-1),
	}
}

// run 启动界面并进入事件循环。
func (c *controller) run() {
	// 由桌宠拉起（--action=update）时跳过主界面与闪屏：用户是在桌宠里点的「立即更新」，
	// 再看一遍主界面没有意义。但动手前要先问一句——升级会重新下载安装包并整体替换
	// 安装目录，不该在用户没点头的情况下就开始。
	if c.cmd.Action == actionUpdate {
		dir := resolveInstallDir(c.cmd)
		c.win.SetContent(uifx.SlideFadeIn(buildUpdateReadyView(), 280*time.Millisecond))
		// 先让窗口可见再弹确认框，否则弹窗会挂在一个还没显示的窗口上。
		c.win.Show()
		confirmUpgrade(c.win, func(continueUpdate bool) {
			if !continueUpdate {
				// 用户改主意了：本次直接退出，不碰安装目录，也不去动桌宠。
				c.app.Quit()
				return
			}
			c.startUpgrade(dir)
		})
		c.app.Run()
		return
	}

	c.startVersionCheck()
	c.win.ShowAndRun()
}

// quit 退出本程序。
func (c *controller) quit() { c.app.Quit() }

// setContent 换页；阶段发生变化时整页上滑淡入，同一阶段内的重建不重复播放。
func (c *controller) setContent(obj fyne.CanvasObject) {
	if c.state.phase != c.lastPhase {
		obj = uifx.SlideFadeIn(obj, 300*time.Millisecond)
		c.lastPhase = c.state.phase
	}
	c.win.SetContent(obj)
}

// backToMain 回主界面。由桌宠拉起（--action=update）的升级没做过版本查询，
// 而主界面要展示版本信息，此时直接渲染是空的，得先补一次查询。
func (c *controller) backToMain() {
	if c.state.rel == nil {
		c.startVersionCheck()
		return
	}
	c.state.phase = phaseIdle
	c.render()
}

// returnToMain 直接回主界面，不补查询。用于安装向导里的「返回」——
// 那条路径上版本信息一定取过，重查只会让用户白等一次闪屏。
func (c *controller) returnToMain() {
	c.state.phase = phaseIdle
	c.render()
}

// render 按当前阶段渲染整页。
func (c *controller) render() {
	switch c.state.phase {
	case phaseIdle:
		c.renderMain()
	case phaseRepairChecking:
		// 体检页是静态的（转圈 + 文案），单独处理。
		c.setContent(buildRepairCheckingView())
	case phaseRunning, phaseUpgrading, phaseRepairing:
		c.renderProgress()
	case phaseUpgradeDone:
		c.renderUpgradeDone()
	case phaseUpgradeFailed:
		c.setContent(buildInstallFailedView("升级失败", c.state.installErr, c.upgradeDir,
			func() { c.startUpgrade(c.upgradeDir) }, c.backToMain))
	case phaseRepairDone:
		c.renderRepairDone()
	case phaseRepairFailed:
		// 重试重做一遍体检：失败后现场可能已变，按旧结论重跑并不安全。
		c.setContent(buildInstallFailedView("修复失败", c.state.installErr, c.state.st.Path,
			c.startRepair, c.backToMain))
	default:
		// 安装向导各页（选目录、选项、进行中之外的结果页）。
		c.setContent(buildInstallView(c.state, c.flowHandlers()))
	}
}

// renderMain 渲染主界面。
func (c *controller) renderMain() {
	main, logoCover := buildMainUI(c.state, c.mainHandlers())
	if c.logoFadePending {
		// 接在闪屏 Logo 渐隐之后：这里先遮住 Logo，切页后再让它渐显。
		// 这次切换不再整页淡入，观感由 Logo 的渐隐—渐显主导。
		c.logoFadePending = false
		logoCover.Conceal()
		c.lastPhase = c.state.phase
		c.win.SetContent(main)
		logoCover.FadeIn(logoFadeInDuration)
		return
	}
	c.setContent(main)
}

// renderProgress 渲染进行中页面：创建一次后原地更新，不随状态变化整页重建。
func (c *controller) renderProgress() {
	if c.installing == nil {
		switch c.state.phase {
		case phaseUpgrading:
			c.installing = newUpgradingView(c.state)
		case phaseRepairing:
			c.installing = newRepairingView(c.state)
		default:
			c.installing = newInstallingView("KfuPet 安装中", deploy.InstallStages(c.state.opts), c.state)
		}
	}
	c.setContent(c.installing.root)
}

// renderUpgradeDone 渲染升级完成页。
func (c *controller) renderUpgradeDone() {
	if c.state.waitKfuPet {
		// 桌宠拉起的那条路径没人守着界面，升完自动把桌宠拉回来。
		c.setContent(buildUpgradeDoneView(c.state.st.Version, c.upgradeDir))
		return
	}
	// 手动升级：同安装一样问一句是否立即启动。
	c.setContent(buildDoneView("升级完成", c.state.st.Version, c.upgradeDir, c.state.warnings,
		func() {
			if err := deploy.Launch(c.upgradeDir); err != nil {
				dialog.ShowError(err, c.win)
				return
			}
			c.quit()
		},
		c.quit))
}

// renderRepairDone 渲染修复完成页。
func (c *controller) renderRepairDone() {
	c.setContent(buildRepairDoneView(c.state.st.Path, c.state.st.Version, c.state.repair.Summary(),
		c.state.warnings,
		func() {
			if err := deploy.Launch(c.state.st.Path); err != nil {
				dialog.ShowError(err, c.win)
				return
			}
			c.quit()
		},
		c.quit))
}

// mainHandlers 组装主界面的操作入口。
func (c *controller) mainHandlers() uiHandlers {
	return uiHandlers{
		retryCheck: c.startVersionCheck,
		install:    c.beginInstall,
		repair:     c.startRepair,
		uninstall:  func() { confirmUninstall(c.win, c.startUninstall) },
	}
}

// flowHandlers 组装安装向导的操作入口。
func (c *controller) flowHandlers() flowHandlers {
	return flowHandlers{
		browse:       c.browseInstallDir,
		next:         c.confirmInstallDir,
		back:         func() { c.state.phase = phaseChooseDir; c.render() },
		install:      c.startInstall,
		retry:        c.startInstall,
		backToMain:   c.returnToMain,
		launch:       c.launchInstalled,
		quit:         c.quit,
		setDesktop:   func(checked bool) { c.state.opts.Desktop = checked },
		setStartMenu: func(checked bool) { c.state.opts.StartMenu = checked },
	}
}

// beginInstall 从主界面进入安装向导：预填默认目录，快捷方式默认都勾选。
// 缺少运行环境（.NET 桌面运行时）时先询问是否一并安装，默认勾选；
// 用户取消则放弃本次安装，留在主界面。
func (c *controller) beginInstall() {
	begin := func(withEnv bool) {
		c.state.targetDir = deploy.DefaultDir()
		c.state.opts = deploy.InstallOptions{Desktop: true, StartMenu: true, InstallEnv: withEnv}
		c.state.phase = phaseChooseDir
		c.render()
	}
	if c.state.env.Present {
		begin(false)
		return
	}
	confirmInstallEnv(c.win, begin)
}

// browseInstallDir 让用户挑一个安装位置。
func (c *controller) browseInstallDir() {
	pickInstallDir(c.win, c.state.targetDir, func(dir string) {
		// 选完立刻整理：直接选了磁盘根目录时补成 <盘符>:\KfuPet，
		// 让用户在本页就看见最终会用的路径，而不是等点了「下一步」才变。
		c.state.targetDir = deploy.ResolveTarget(dir)
		c.render()
	})
}

// confirmInstallDir 校验安装位置并进入下一步。
func (c *controller) confirmInstallDir() {
	// 兜底再整理一次：路径也可能来自默认值或别处的赋值。
	c.state.targetDir = deploy.ResolveTarget(c.state.targetDir)
	if err := deploy.ValidateDir(c.state.targetDir); err != nil {
		dialog.ShowError(err, c.win)
		return
	}
	c.state.phase = phaseOptions
	c.render()
}

// launchInstalled 启动刚装好的 KfuPet 并退出。
func (c *controller) launchInstalled() {
	if err := deploy.Launch(c.state.targetDir); err != nil {
		// 启动失败就留在完成页，用户可以再点一次或直接选「否」
		dialog.ShowError(err, c.win)
		return
	}
	c.quit()
}

// startVersionCheck 打开后先显示转圈圈闪屏查询当前版本信息，
// 完成后切到主界面展示最新版本；查询失败时同样进主界面，
// 只在右侧面板展示失败原因与重试，不整屏报错。
func (c *controller) startVersionCheck() {
	c.state.phase = phaseIdle
	c.state.checkErr = nil
	splash, splashLogo := checkingView()
	c.win.SetContent(uifx.SlideFadeIn(splash, 280*time.Millisecond))
	c.lastPhase = -1 // 闪屏之后的首次渲染也要淡入

	shownAt := time.Now() // 记录闪屏开始时刻，用于保证最短展示时长
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), release.CheckTimeout)
		defer cancel()

		// 本地注册表与运行环境检查都很快，与远端查询一并在后台完成，避免阻塞界面。
		st := deploy.Detect()
		env := dotnet.Detect()
		rel, err := c.checker.Check(ctx)

		// 查询提前完成时，补足剩余时长再切换，避免闪屏一闪而过
		if remain := minSplashDuration - time.Since(shownAt); remain > 0 {
			time.Sleep(remain)
		}

		fyne.Do(func() {
			c.state.st = st
			c.state.env = env
			c.state.rel = rel
			c.state.checkErr = err
			// 闪屏 Logo 先渐隐，落幕后切主界面，左上角 Logo 接着渐显。
			splashLogo.FadeOut(logoFadeOutDuration, func() {
				c.logoFadePending = true
				c.render()
				// 由标准卸载入口拉起时，直接进卸载确认，省得用户在主界面再点一次。
				if c.cmd.Action == actionUninstall && c.state.st.Installed && !c.uninstallPrompted {
					c.uninstallPrompted = true
					confirmUninstall(c.win, c.startUninstall)
				}
			})
		})
	}()
}

// startInstall 把当前发布版按向导选定的目录与选项安装。
// 安装包从发布版下载，因此依赖发布信息。
func (c *controller) startInstall() {
	rel := c.state.rel
	if c.state.phase == phaseRunning {
		return
	}
	// 安装包一律从发布版下载，因此没有发布信息就无从安装；
	// 主界面此时展示的是"无法获取线上版本"与重试，这里静默返回即可。
	if rel == nil {
		return
	}
	installDir, opts := c.state.targetDir, c.state.opts

	// 运行环境可能在本次会话里已被装好（例如用户刚手动装过），不必重复下载。
	if opts.InstallEnv && dotnet.Detect().Present {
		opts.InstallEnv = false
		c.state.opts.InstallEnv = false
	}

	c.state.phase = phaseRunning
	c.state.installErr = nil
	c.state.warnings = nil
	// 声明"正在干活"：这期间别的实例不许把本进程结束掉。
	winapi.MarkBusy()
	// 进度起点：要先装运行环境就从它开始，否则从下载安装包起步。
	firstStage := deploy.StageDownloading
	if opts.InstallEnv {
		firstStage = deploy.StageEnvDownloading
	}
	c.state.progress = progress.Progress{Stage: firstStage}
	c.installing = nil // 强制重建安装中页面（步骤数随选项变化）
	c.render()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), deploy.Timeout)
		defer cancel()

		res, err := deploy.Install(ctx, rel, installDir, opts, func(p progress.Progress) {
			fyne.Do(func() {
				c.state.progress = p
				// 原地更新，不整页重建：步骤画勾、流光等动画才能连续播放
				if c.installing != nil {
					c.installing.update(p)
				}
			})
		})

		fyne.Do(func() {
			// 流程结束（不论成败）就撤回"正在干活"，回到可以被结束的空闲状态。
			winapi.MarkIdle()
			if err != nil {
				c.state.phase = phaseFailed
				c.state.installErr = err
			} else {
				c.state.phase = phaseDone
				c.state.st = res.State
				c.state.warnings = res.Warnings
			}
			c.installing = nil
			c.render()
			// 运行环境没能自动装好（下载地址均不可用）时，安装结束引导用户手动下载。
			if err == nil && res.EnvSkipped {
				showEnvManualDownload(c.win)
			}
		})
	}()
}

// startUpgrade 执行升级：等桌宠让位（由 --wait-pid 指定）→ 查最新版本 → 版本比较 → 需要时整体安装。
// 目录沿用注册表记录，不问位置与选项；完成后自动拉起新版 KfuPet 并退出。
func (c *controller) startUpgrade(dir string) {
	if c.state.phase == phaseUpgrading {
		return
	}
	c.upgradeDir = dir
	c.state.waitKfuPet = len(c.cmd.WaitPIDs) > 0
	c.state.phase = phaseUpgrading
	c.state.installErr = nil
	// 升级不建快捷方式，正常不会有警告；清一下是为了不把上一轮流程的提示带过来。
	c.state.warnings = nil
	// 声明"正在干活"：升级期间别的实例不许把本进程结束掉。
	winapi.MarkBusy()
	c.state.progress = progress.Progress{Stage: deploy.UpgradeStages(c.state.waitKfuPet)[0]}
	c.installing = nil // 强制重建进行中页面（步骤清单与安装不同）
	c.render()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), deploy.Timeout)
		defer cancel()

		out, err := deploy.Upgrade(ctx, c.checker, dir, c.cmd.WaitPIDs, killConfirm(c.win), func(p progress.Progress) {
			fyne.Do(func() {
				c.state.progress = p
				// 原地更新，不整页重建：步骤画勾、流光等动画才能连续播放
				if c.installing != nil {
					c.installing.update(p)
				}
			})
		})

		fyne.Do(func() {
			// 流程结束（不论成败）就撤回"正在干活"。
			winapi.MarkIdle()
			c.installing = nil
			switch {
			case err != nil:
				c.state.phase = phaseUpgradeFailed
				c.state.installErr = err
				c.render()
			case !out.Check.NeedUpgrade():
				// 没有可升级的版本：先说清是「已是最新」还是「本机比线上新」，
				// 再回主界面（重新检测安装状态，避免残留旧值）。
				c.state.st = deploy.Detect()
				c.backToMain()
				showUpgradeSkipped(c.win, out.Check)
			default:
				c.state.st = out.Result.State
				c.state.phase = phaseUpgradeDone
				c.render()
				// 只有桌宠拉起的那条路径自动重启桌宠；手动升级停在完成页让用户自己选。
				if c.state.waitKfuPet {
					scheduleRelaunch(c.app, c.win, c.state.st.Path)
				}
			}
		})
	}()
}

// startRepair 修复：体检 → 报告并确认 → 缺什么补什么。
// 与安装/升级不同，修复不替换整个安装目录，只覆盖校验不通过的文件，
// 因此不需要交棒临时副本，也不会动用户自己加进安装目录的内容。
func (c *controller) startRepair() {
	installDir, localVer := c.state.st.Path, c.state.st.Version
	if installDir == "" {
		return
	}
	c.state.phase = phaseRepairChecking
	c.state.installErr = nil
	c.render()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), deploy.Timeout)
		defer cancel()

		plan := deploy.Inspect(ctx, c.checker, installDir, localVer, nil)

		fyne.Do(func() {
			// 要覆盖 KfuPet 的程序文件时它必须先退出：正在运行的映像替换不掉。
			// 只补常驻副本/快捷方式/安装信息时不碰这些文件，不必拦下用户。
			if plan.NeedsKfuPetClosed() && deploy.KfuPetRunning(installDir) {
				c.state.phase = phaseIdle
				c.render()
				dialog.ShowError(fmt.Errorf("KfuPet 正在运行，请先退出后再修复"), c.win)
				return
			}
			if !plan.NeedsWork() {
				c.state.phase = phaseIdle
				c.render()
				// 本地项都正常、只是程序文件没校验成（无网等）时，别说成"无需修复"。
				if len(plan.CoreMissing) > 0 || plan.CoreSkipReason != "" {
					showRepairIncomplete(c.win, plan)
				} else {
					showNothingToRepair(c.win, plan)
				}
				return
			}
			confirmRepair(c.win, plan, func(start bool) {
				if !start {
					c.returnToMain()
					return
				}
				c.runRepair(plan)
			})
		})
	}()
}

// runRepair 执行体检结论：缺什么补什么。
func (c *controller) runRepair(plan deploy.RepairPlan) {
	c.state.repair = plan
	c.state.phase = phaseRepairing
	c.state.installErr = nil
	c.state.warnings = nil
	// 声明"正在干活"：修复期间别的实例不许把本进程结束掉。
	winapi.MarkBusy()
	c.state.progress = progress.Progress{Stage: deploy.RepairStages(plan.NeedsCoreDownload(), plan.NeedsUpdater())[0]}
	c.installing = nil // 强制重建进行中页面（步骤清单按是否需要下载而定）
	c.render()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), deploy.Timeout)
		defer cancel()

		res, err := deploy.Repair(ctx, plan, func(p progress.Progress) {
			fyne.Do(func() {
				c.state.progress = p
				// 原地更新，不整页重建：步骤画勾、流光等动画才能连续播放
				if c.installing != nil {
					c.installing.update(p)
				}
			})
		})

		fyne.Do(func() {
			// 流程结束（不论成败）就撤回"正在干活"。
			winapi.MarkIdle()
			c.installing = nil
			if err != nil {
				c.state.phase = phaseRepairFailed
				c.state.installErr = err
				c.render()
				return
			}
			// 重新检测：修复可能改过版本号，主界面要如实反映现状。
			c.state.repair = res.Plan
			c.state.st = deploy.Detect()
			c.state.warnings = res.Warnings
			c.state.phase = phaseRepairDone
			c.render()
		})
	}()
}

// startUninstall 卸载：确认之后删除程序文件、快捷方式与注册表记录。
func (c *controller) startUninstall(keepUserData bool) {
	installDir := c.state.st.Path
	if installDir == "" {
		return
	}

	// KfuPet 正在运行时它的 exe 映像被占用，安装目录删不掉。
	// 先问用户是否强杀，同意后等它真正退出，再接着走下面流程。
	if deploy.KfuPetRunning(installDir) {
		confirmKillKfuPet(c.win, func() {
			go func() {
				err := deploy.TerminateKfuPet(installDir)
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, c.win)
						return
					}
					c.startUninstall(keepUserData)
				})
			}()
		})
		return
	}

	// 本程序就住在安装目录里时（常驻副本），它删不掉自己正在运行的文件：
	// 交棒给临时副本静默卸载，本界面随即退出；结果由副本弹窗告知。
	if fsx.IsSelfWithin(installDir) {
		err := relayToTemp(command{
			Action:    actionUninstall,
			Dir:       installDir,
			Yes:       true,
			PurgeData: !keepUserData,
			Notify:    true,
		})
		if err != nil {
			dialog.ShowError(err, c.win)
			return
		}
		c.quit()
		return
	}

	// 卸载期间用模态框挡住主界面，避免重复触发。
	// 同时声明"正在干活"：删到一半被别的实例结束掉，会留下卸了一半的目录。
	winapi.MarkBusy()
	busyLabel := widget.NewLabel("正在卸载 KfuPet")
	modal := dialog.NewCustomWithoutButtons("正在卸载",
		container.NewCenter(container.NewVBox(
			container.NewCenter(container.NewHBox(busyLabel, uifx.NewDots())),
		)), c.win)
	modal.Show()

	go func() {
		warnings, err := deploy.Uninstall(installDir, deploy.UninstallOptions{KeepUserData: keepUserData})

		fyne.Do(func() {
			// 流程结束（不论成败）就撤回"正在干活"。
			winapi.MarkIdle()
			modal.Hide()
			// 重新检测：成功则主界面回到"仅安装"，失败也如实反映磁盘现状。
			c.state.st = deploy.Detect()
			c.render()
			if err != nil {
				dialog.ShowError(err, c.win)
				return
			}
			// 降级为警告的问题（如快捷方式没删掉）一并说明，别让用户以为清理得很干净。
			msg := "KfuPet 已卸载。"
			if len(warnings) > 0 {
				msg += "\n\n" + strings.Join(warnings, "\n")
			}
			dialog.ShowInformation("卸载完成", msg, c.win)
		})
	}()
}
