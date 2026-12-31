package main

import (
	_ "embed"
	"errors"
	"fmt"
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"kfupet-installer/internal/appinfo"
	"kfupet-installer/internal/deploy"
	"kfupet-installer/internal/dotnet"
	"kfupet-installer/internal/fsx"
	"kfupet-installer/internal/progress"
	"kfupet-installer/internal/release"
	"kfupet-installer/internal/uifx"
	"kfupet-installer/internal/uitheme"
	"kfupet-installer/internal/winapi"
)

//go:embed icon/Startlogo.png
var startLogoPNG []byte

//go:generate windres -c 65001 app.rc -O coff -o app_windows_amd64.syso

type vfillLayout struct {
	width      float32 // 左侧栏整体宽度
	itemHeight float32 // 每个按钮的高度
	spacing    float32 // 按钮之间的间距
}

func (l *vfillLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	n := float32(len(objects))
	total := n*l.itemHeight + (n-1)*l.spacing
	bottomMargin := float32(16)
	y := size.Height - total - bottomMargin
	leftMargin := float32(16)
	for _, o := range objects {
		o.Resize(fyne.NewSize(size.Width-leftMargin, l.itemHeight))
		o.Move(fyne.NewPos(leftMargin, y))
		y += l.itemHeight + l.spacing
	}
}

func (l *vfillLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	n := float32(len(objects))
	h := n*l.itemHeight + (n-1)*l.spacing
	return fyne.NewSize(l.width, h)
}

type linkText struct {
	widget.BaseWidget
	text *canvas.Text
	url  *url.URL
}

func newLinkText(label string, u *url.URL) *linkText {
	t := canvas.NewText(label, theme.Color(theme.ColorNameHyperlink))
	t.TextStyle = fyne.TextStyle{Underline: true}
	t.TextSize = theme.CaptionTextSize()
	return &linkText{text: t, url: u}
}

func (l *linkText) CreateRenderer() fyne.WidgetRenderer {
	l.ExtendBaseWidget(l)
	return &linkTextRenderer{linkText: l}
}

func (l *linkText) Tapped(*fyne.PointEvent) {
	if l.url != nil {
		_ = fyne.CurrentApp().OpenURL(l.url)
	}
}

type linkTextRenderer struct {
	linkText *linkText
}

func (r *linkTextRenderer) Layout(size fyne.Size) {
	r.linkText.text.Resize(size)
}

func (r *linkTextRenderer) MinSize() fyne.Size {
	return r.linkText.text.MinSize()
}

func (r *linkTextRenderer) Refresh() {
	r.linkText.text.Refresh()
}

func (r *linkTextRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.linkText.text}
}

func (r *linkTextRenderer) Destroy() {}

func smallText(s string) *canvas.Text {
	t := canvas.NewText(s, theme.Color(theme.ColorNamePlaceHolder))
	t.TextSize = theme.CaptionTextSize()
	return t
}

// warnLabel 展示被降级为警告的问题（如快捷方式重试后仍未建出来）：
// 主题警示色 + 可换行，与正文区分得开，又不像错误页那样中断流程。
func warnLabel(s string) *widget.Label {
	l := widget.NewLabel("· " + s)
	l.Importance = widget.WarningImportance
	l.Wrapping = fyne.TextWrapWord
	l.Alignment = fyne.TextAlignCenter
	return l
}

// actionButtonSize 是各页面操作按钮的统一尺寸。
// 按钮宽度默认只由文字决定，单字按钮（如"是""否"）会窄得不好点，故统一给定尺寸。
var actionButtonSize = fyne.NewSize(100, 40)

// actionButton 生成统一尺寸的操作按钮。
func actionButton(label string, tapped func()) fyne.CanvasObject {
	return container.NewGridWrap(actionButtonSize, widget.NewButton(label, tapped))
}

func bottomBar() fyne.CanvasObject {
	kfupetURL, _ := url.Parse("https://github.com/KfuPet")
	copyrightText := canvas.NewText("Copyright © 2025 - 2026 ", theme.Color(theme.ColorNamePlaceHolder))
	copyrightText.TextSize = theme.CaptionTextSize()
	copyrightLine := container.NewHBox(copyrightText, newLinkText("KfuPet", kfupetURL))
	return container.NewBorder(
		widget.NewSeparator(),              // 顶部细横线，横贯窗口宽度
		nil,                                // 底部
		nil,                                // 左侧
		nil,                                // 右侧
		container.NewCenter(copyrightLine), // 版权信息居中
	)
}

// buildVersionPanel 展示远端最新版本信息；已安装时补一行本地版本。
func buildVersionPanel(rel *release.Info, st deploy.State) fyne.CanvasObject {
	caption := smallText("KfuPet 最新版本")
	caption.TextStyle = fyne.TextStyle{}

	versionText := canvas.NewText(rel.Version, theme.Color(theme.ColorNameForeground))
	versionText.TextSize = 32
	versionText.TextStyle = fyne.TextStyle{Bold: true}

	rows := []fyne.CanvasObject{
		container.NewCenter(caption),
		container.NewCenter(versionText),
		container.NewCenter(smallText(publishLine(rel))),
	}
	if rel.ReleasePageURL != "" {
		if u, err := url.Parse(rel.ReleasePageURL); err == nil {
			rows = append(rows, container.NewCenter(newLinkText("前往 GitHub 查看发布说明", u)))
		}
	}
	// 已安装时补一行本地版本（取自注册表），便于确认升级方向。
	if st.Installed && st.Version != "" {
		rows = append(rows, container.NewCenter(smallText("当前已安装 "+st.Version)))
	}
	return container.NewCenter(container.NewVBox(rows...))
}

// publishLine 生成"发布于 yyyy-MM-dd"文本；时间为零值时提示未知。
func publishLine(rel *release.Info) string {
	if rel.PublishedAt.IsZero() {
		return "发布日期未知"
	}
	return "发布于 " + rel.PublishedAt.Local().Format("2006-01-02")
}

// buildMainUI 组装主界面。
// 可用操作由注册表安装状态决定：未安装只提供「安装」，
// 已安装提供「修复」「卸载」，「安装」不再出现。
// 返回内容连同左上角 Logo 的遮罩，供闪屏 Logo 渐隐后衔接渐显。
func buildMainUI(s appState, h uiHandlers) (fyne.CanvasObject, *uifx.Cover) {
	var actions []fyne.CanvasObject
	if s.st.Installed {
		actions = append(actions,
			widget.NewButton("修复", h.repair),
			widget.NewButton("卸载", h.uninstall),
		)
	} else {
		actions = append(actions, widget.NewButton("安装", h.install))
	}

	// 上方图标：从资源嵌入的 KfuPet Logo；外包一层遮罩，用于进入主界面时渐显。
	logoImage := canvas.NewImageFromResource(fyne.NewStaticResource("Startlogo.png", startLogoPNG))
	logoImage.FillMode = canvas.ImageFillContain
	logoArea, logoCover := uifx.NewCover(logoImage)
	logoBox := container.NewCenter(container.NewGridWrap(fyne.NewSize(120, 120), logoArea))

	// 左侧：上方图标 + 下方按钮（数量随安装状态变化）
	buttons := container.New(&vfillLayout{
		width:      180,
		itemHeight: 48,
		spacing:    20,
	}, actions...)
	left := container.NewBorder(logoBox, nil, nil, nil, buttons)

	// 右侧信息面板收进卡片：背景与内容之间要有层次，
	// 否则版本号、发布日期、链接全摊在同一个平面上，主次分不出来。
	right := container.NewPadded(uifx.NewCard(buildRightPanel(s, h)))
	return container.NewBorder(nil, bottomBar(), left, nil, right), logoCover
}

// pageFrame 把一页内容居中并留出外边距，与卡片配合形成「页面 → 卡片 → 内容」的层级。
func pageFrame(content fyne.CanvasObject) fyne.CanvasObject {
	return container.NewPadded(container.NewCenter(content))
}

// buildRightPanel 组装主界面右侧信息面板。
func buildRightPanel(s appState, h uiHandlers) fyne.CanvasObject {
	if s.checkErr != nil {
		return buildFailedPanel("无法获取线上版本", s.checkErr, "重试", h.retryCheck)
	}
	return buildVersionPanel(s.rel, s.st)
}

// buildInstallView 组装安装向导的全屏页面。
// 安装不再是主界面的一部分，而是独立成页；结束后由用户返回主界面。
// 进行中的页面（phaseRunning）不经过这里：它由 render 直接维护，以便原地更新。
func buildInstallView(s appState, h flowHandlers) fyne.CanvasObject {
	switch s.phase {
	case phaseOptions:
		return buildOptionsPage(s, h)
	case phaseDone:
		return buildDoneView("安装完成", s.st.Version, s.targetDir, s.warnings, h.launch, h.quit)
	case phaseFailed:
		return buildInstallFailedView("安装失败", s.installErr, s.targetDir, h.retry, h.backToMain)
	default:
		return buildChooseDirPage(s, h)
	}
}

// buildChooseDirPage 向导第一步：确认或自定义安装位置。
func buildChooseDirPage(s appState, h flowHandlers) fyne.CanvasObject {
	caption := smallText("KfuPet 安装向导")
	caption.TextStyle = fyne.TextStyle{}

	title := canvas.NewText("选择安装位置", theme.Color(theme.ColorNameForeground))
	title.TextSize = 20
	title.TextStyle = fyne.TextStyle{Bold: true}

	pathLabel := widget.NewLabel(s.targetDir)
	pathLabel.Alignment = fyne.TextAlignCenter
	pathLabel.Wrapping = fyne.TextWrapWord

	content := container.NewVBox(
		container.NewCenter(caption),
		container.NewCenter(title),
		container.NewCenter(smallText("程序将安装到下面的目录：")),
		pathLabel,
		container.NewCenter(container.NewHBox(
			actionButton("浏览…", h.browse),
			actionButton("下一步", h.next),
		)),
	)
	return pageFrame(uifx.NewCardWithWidth(content, pageWidth))
}

// pageWidth 是向导与结果页卡片的版心宽度，避免各页宽度来回跳。
const pageWidth = float32(430)

// buildOptionsPage 向导第二步：选择是否创建快捷方式。
func buildOptionsPage(s appState, h flowHandlers) fyne.CanvasObject {
	caption := smallText("KfuPet 安装向导")
	caption.TextStyle = fyne.TextStyle{}

	title := canvas.NewText("安装选项", theme.Color(theme.ColorNameForeground))
	title.TextSize = 20
	title.TextStyle = fyne.TextStyle{Bold: true}

	desktopCheck := widget.NewCheck("创建桌面快捷方式", h.setDesktop)
	desktopCheck.SetChecked(s.opts.Desktop)
	startMenuCheck := widget.NewCheck("创建开始菜单快捷方式", h.setStartMenu)
	startMenuCheck.SetChecked(s.opts.StartMenu)

	items := []fyne.CanvasObject{
		container.NewCenter(caption),
		container.NewCenter(title),
		container.NewCenter(desktopCheck),
		container.NewCenter(startMenuCheck),
	}
	// 运行环境缺失时会在进向导前询问是否一并安装，这里把结果如实列出。
	if s.opts.InstallEnv {
		items = append(items, container.NewCenter(smallText("将一并安装运行环境："+dotnet.DisplayName)))
	}
	items = append(items,
		container.NewCenter(smallText("安装位置："+s.targetDir)),
		container.NewCenter(container.NewHBox(
			actionButton("上一步", h.back),
			actionButton("安装", h.install),
		)),
	)

	return pageFrame(uifx.NewCardWithWidth(container.NewVBox(items...), pageWidth))
}

// installingView 是安装进行中的页面：创建一次后由进度回调原地更新，
// 步骤清单的画勾/脉冲、进度条流光等动画才不会被整页重建打断。
type installingView struct {
	root      fyne.CanvasObject
	stage     *canvas.Text
	stageFx   *uifx.TextPulse // 阶段文案切换时的脉冲过渡
	stageBox  *fyne.Container // 文案变长变短后靠 Refresh 重新居中
	detail    *canvas.Text
	detailBox *fyne.Container
	steps     *uifx.StepList
	deter     *uifx.ShineBar              // 下载阶段：确定进度条 + 流光
	indet     *widget.ProgressBarInfinite // 其余阶段：不确定进度条
	stages    []progress.Stage
}

// newInstallingView 组装进行中页面，并按当前进度初始化显示。
// 安装与升级共用这套页面，标题与步骤清单由调用方给出（两者步骤不同）。
func newInstallingView(title string, stages []progress.Stage, s appState) *installingView {
	v := &installingView{stages: stages}

	caption := smallText(title)

	v.stage = canvas.NewText(" ", theme.Color(theme.ColorNameForeground))
	v.stage.TextSize = 20
	v.stage.TextStyle = fyne.TextStyle{Bold: true}

	// 下载阶段总量已知：用确定进度条并展示速度与字节数；
	// 其余阶段无法量化，用不确定进度条表示"正在进行"。两条进度条叠放，按需切换。
	v.deter = uifx.NewShineBar()
	v.indet = widget.NewProgressBarInfinite()
	bars := container.NewGridWrap(fyne.NewSize(360, 26), container.NewStack(v.deter, v.indet))

	v.detail = canvas.NewText(" ", theme.Color(theme.ColorNamePlaceHolder))
	v.detail.TextSize = theme.CaptionTextSize()
	v.detail.Alignment = fyne.TextAlignCenter

	v.steps = uifx.NewStepList(stageNames(v.stages))

	v.stageBox = container.NewCenter(v.stage)
	v.detailBox = container.NewCenter(v.detail)

	// 阶段标题切换走脉冲过渡；换文案后新长度需要父容器重新居中
	v.stageFx = uifx.NewTextPulse(v.stage)
	v.stageFx.OnSwap = func() { v.stageBox.Refresh() }
	// 进度页内容最高（步骤清单最多九条），用紧凑卡片，避免在 650×470 下顶到窗口边缘。
	v.root = pageFrame(uifx.NewCardCompact(container.NewVBox(
		container.NewCenter(caption),
		v.stageBox,
		bars,
		v.detailBox,
		container.NewCenter(v.steps),
		container.NewCenter(smallText("安装位置："+s.targetDir)),
	)))
	v.update(s.progress)
	return v
}

// update 按一次进度汇报原地刷新页面。
func (v *installingView) update(p progress.Progress) {
	v.stageFx.Set(string(p.Stage), 200*time.Millisecond)
	if idx := progress.StageIndex(v.stages, p.Stage); p.Failed {
		// 失败阶段（流程可能继续）只画红叉，不推进当前步；后续阶段汇报时再往下走。
		v.steps.Fail(idx)
	} else {
		v.steps.SetCurrent(idx)
	}

	// 运行环境、安装包与更新程序的下载都带字节进度，用确定进度条展示；
	// 其余阶段无法量化，用不确定进度条表示"正在进行"。
	if (p.Stage == deploy.StageDownloading || p.Stage == deploy.StageEnvDownloading || p.Stage == deploy.StageUpdatingUpdater) && p.Total > 0 {
		v.indet.Stop()
		v.indet.Hide()
		v.deter.Show()
		v.deter.SetMax(float64(p.Total))
		v.deter.SetValue(float64(p.Done))
		v.detail.Text = fmt.Sprintf("%s / %s　%s/s",
			formatBytes(p.Done), formatBytes(p.Total), formatBytes(int64(p.Speed)))
	} else {
		v.deter.Hide()
		v.indet.Show()
		v.indet.Start()
		v.detail.Text = " "
	}
	v.detail.Refresh()
	v.detailBox.Refresh()
}

// stageNames 把阶段枚举转成步骤清单的展示文案（带序号）。
func stageNames(stages []progress.Stage) []string {
	names := make([]string, len(stages))
	for i, s := range stages {
		names[i] = fmt.Sprintf("%d. %s", i+1, s)
	}
	return names
}

// buildDoneView 展示安装/升级结果，并询问是否立即启动 KfuPet。
// 两个选项都会退出 updater：流程已经走完，没有留在界面上的必要。
// warnings 是本次被降级为警告的问题（如快捷方式没建成），列在版本号下方。
func buildDoneView(doneTitle, version, installDir string, warnings []string, onLaunch, onQuit func()) fyne.CanvasObject {
	title := canvas.NewText(doneTitle, theme.Color(theme.ColorNameForeground))
	title.TextSize = 24
	title.TextStyle = fyne.TextStyle{Bold: true}

	versionText := " "
	if version != "" {
		versionText = "KfuPet " + version
	}

	question := widget.NewLabel("是否立即启动 KfuPet？")
	question.Alignment = fyne.TextAlignCenter

	items := []fyne.CanvasObject{
		container.NewCenter(container.NewGridWrap(fyne.NewSize(72, 72), uifx.NewResultMark(true))),
		container.NewCenter(title),
		container.NewCenter(smallText(versionText)),
	}
	for _, line := range warnings {
		items = append(items, container.NewCenter(warnLabel(line)))
	}
	items = append(items,
		container.NewCenter(smallText("安装位置："+installDir)),
		container.NewCenter(question),
		container.NewCenter(container.NewHBox(
			actionButton("是", onLaunch),
			actionButton("否", onQuit),
		)),
	)

	// 彩带层盖在整页之上，流程成功时炸开一次庆祝。
	return container.NewStack(pageFrame(uifx.NewCardWithWidth(container.NewVBox(items...), pageWidth)), uifx.NewConfetti())
}

// buildInstallFailedView 展示流程失败原因与重试、返回入口；安装与升级共用。
func buildInstallFailedView(failTitle string, failure error, installDir string, onRetry, onBack func()) fyne.CanvasObject {
	title := widget.NewLabelWithStyle(failTitle, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})

	reason := "未知错误"
	if failure != nil {
		reason = failure.Error()
	}
	detail := widget.NewLabel("原因：" + reason)
	detail.Alignment = fyne.TextAlignCenter
	detail.Wrapping = fyne.TextWrapWord

	return pageFrame(uifx.NewCardWithWidth(container.NewVBox(
		container.NewCenter(container.NewGridWrap(fyne.NewSize(72, 72), uifx.NewResultMark(false))),
		title,
		detail,
		container.NewCenter(smallText("安装位置："+installDir)),
		container.NewCenter(container.NewHBox(
			actionButton("重试", onRetry),
			actionButton("返回", onBack),
		)),
	), pageWidth))
}

// pickerStartDir 返回目录选择对话框的起始位置：
// 优先当前目标目录，其次其父目录；都不存在时返回空串。
// 目标目录通常尚未创建，因而实际会停在它的父目录上。
func pickerStartDir(target string) string {
	if fsx.IsDir(target) {
		return target
	}
	if parent := filepath.Dir(target); fsx.IsDir(parent) {
		return parent
	}
	return ""
}

// pickInstallDir 让用户选择安装目录；取消或选择失败时不回调。
// startDir 用于定位对话框的初始位置。
func pickInstallDir(w fyne.Window, startDir string, onPicked func(string)) {
	d := dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil || uri == nil {
			return // 用户取消，或选择过程中出错：保持当前页面不变
		}
		// Fyne 返回的路径在 Windows 上是正斜杠形式，需转回本地分隔符。
		onPicked(filepath.Clean(filepath.FromSlash(uri.Path())))
	}, w)

	if start := pickerStartDir(startDir); start != "" {
		if loc, err := storage.ListerForURI(storage.NewFileURI(start)); err == nil {
			d.SetLocation(loc)
		}
	}
	d.Show()
}

// confirmUninstall 弹出卸载确认框，并让用户选择是否保留个人数据。
func confirmUninstall(w fyne.Window, onConfirmed func(keepUserData bool)) {
	note := widget.NewLabel("将删除 KfuPet 的程序文件、快捷方式与安装信息。")
	note.Wrapping = fyne.TextWrapWord

	keepData := widget.NewCheck("保留个人数据（配置、角色等）", nil)
	keepData.SetChecked(true) // 默认保留，避免误删

	dialog.ShowCustomConfirm("卸载 KfuPet", "卸载", "取消",
		container.NewVBox(note, keepData),
		func(confirmed bool) {
			if confirmed {
				onConfirmed(keepData.Checked)
			}
		}, w)
}

// confirmKillKfuPet 询问是否强制终止正在运行的 KfuPet，以便继续卸载。
// 不在未经同意时强杀：桌宠可能有还没落盘的状态。
func confirmKillKfuPet(w fyne.Window, onConfirmed func()) {
	note := widget.NewLabel("KfuPet 正在运行，卸载前需要先关闭它。\n是否强制终止进程并继续卸载？未保存的内容可能丢失。")
	note.Wrapping = fyne.TextWrapWord

	dialog.ShowCustomConfirm("KfuPet 正在运行", "强制终止", "取消", note,
		func(confirmed bool) {
			if confirmed {
				onConfirmed()
			}
		}, w)
}

// confirmInstallEnv 在缺少运行环境时询问是否一并安装，默认勾选。
// 「继续」带着勾选结果进入安装向导，「取消」则放弃本次安装、留在主界面。
func confirmInstallEnv(w fyne.Window, onChoice func(withEnv bool)) {
	note := widget.NewLabel("未检测到 KfuPet 所需的运行环境（" + dotnet.DisplayName + "），缺少它 KfuPet 无法启动。")
	note.Wrapping = fyne.TextWrapWord

	withEnv := widget.NewCheck("一并安装运行环境（推荐）", nil)
	withEnv.SetChecked(true)

	dialog.ShowCustomConfirm("缺少运行环境", "继续", "取消",
		container.NewVBox(note, withEnv),
		func(confirmed bool) {
			if confirmed {
				onChoice(withEnv.Checked)
			}
		}, w)
}

// showEnvManualDownload 在运行环境自动安装失败（候选下载地址均不可用）时，
// 引导用户自行下载安装：官网与蓝奏云二选一，或稍后自行处理。
func showEnvManualDownload(w fyne.Window) {
	note := widget.NewLabel("运行环境未能自动下载安装，请手动安装后再启动 KfuPet。")
	note.Wrapping = fyne.TextWrapWord
	code := smallText("蓝奏云提取码：" + dotnet.LanzouCode + "（点「蓝奏云」自动复制）")

	var d *dialog.CustomDialog
	// 三个选项都会关掉本弹窗：前两个再拉起浏览器。
	open := func(raw string) {
		d.Hide()
		if u, err := url.Parse(raw); err == nil {
			_ = fyne.CurrentApp().OpenURL(u)
		}
	}
	buttons := container.NewHBox(
		widget.NewButton("微软官网", func() { open(dotnet.OfficialURL) }),
		widget.NewButton("蓝奏云", func() {
			// 提取码随打开页面一起复制：用户切到蓝奏云页面直接粘贴即可，不必手抄。
			w.Clipboard().SetContent(dotnet.LanzouCode)
			open(dotnet.LanzouURL)
		}),
		widget.NewButton("稍后自行安装", func() { d.Hide() }),
	)
	d = dialog.NewCustomWithoutButtons("需要手动安装运行环境",
		container.NewVBox(note, code, container.NewCenter(buttons)), w)
	d.Show()
}

// formatBytes 把字节数格式化为便于阅读的形式，如 "67.4 MB"。
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value, exp := float64(n), 0
	for value >= unit && exp < 4 {
		value /= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", value, "KMGT"[exp-1])
}

const minSplashDuration = 2 * time.Second

// 闪屏收尾的 Logo 衔接：闪屏 Logo 先渐隐，切到主界面后左上角 Logo 再渐显。
const (
	logoFadeOutDuration = 260 * time.Millisecond
	logoFadeInDuration  = 450 * time.Millisecond
)

// checkingView 组装查询中的全屏闪屏：Logo + 跳动省略号。
// 返回内容连同 Logo 的遮罩，供查询结束后播放 Logo 渐隐。
func checkingView() (fyne.CanvasObject, *uifx.Cover) {
	logoImage := canvas.NewImageFromResource(fyne.NewStaticResource("Startlogo.png", startLogoPNG))
	logoImage.FillMode = canvas.ImageFillContain
	logoArea, logoCover := uifx.NewCover(logoImage)
	logoBox := container.NewCenter(container.NewGridWrap(fyne.NewSize(96, 96), logoArea))

	label := widget.NewLabelWithStyle("正在查询当前版本信息", fyne.TextAlignCenter, fyne.TextStyle{})
	dots := uifx.NewDots()
	appName := smallText("KfuPetInstall")

	return container.NewCenter(container.NewVBox(
		logoBox,
		container.NewCenter(container.NewHBox(label, dots)),
		container.NewCenter(appName),
	)), logoCover
}

// buildFailedPanel 组装右侧的失败面板，用于查询失败与安装失败两种情形。
// 不整屏报错，使左键的可用操作不受影响。
func buildFailedPanel(title string, failure error, retryLabel string, onRetry func()) fyne.CanvasObject {
	titleLabel := widget.NewLabelWithStyle(title, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})

	// 透出真实失败原因
	detail := widget.NewLabel("原因：" + failure.Error())
	detail.Alignment = fyne.TextAlignCenter
	detail.Wrapping = fyne.TextWrapWord

	retry := actionButton(retryLabel, onRetry)

	return container.NewVBox(
		layout.NewSpacer(),
		titleLabel,
		detail,
		container.NewCenter(retry),
		layout.NewSpacer(),
	)
}

// instanceLockTimeout 是抢单实例锁的最长等待。
// 交棒时原进程会先放锁，通常毫秒级就能拿到，这个窗口只是覆盖那点空档；
// 也不能太长——用户重复双击图标时要尽快得到"已在运行"的结论。
// 结束掉闲着的旧实例后重抢一次时，也用这个时长等它真正退出。
const instanceLockTimeout = 3 * time.Second

// otherInstanceNames 是本程序可能以之运行的文件名。
// 分发名是 KfuPetInstall.exe；装进安装目录的常驻副本、以及交棒用的临时副本都叫 KfuPetUpdate.exe。
var otherInstanceNames = []string{appinfo.InstallerAssetName, appinfo.UpdaterName}

// acquireInstanceLock 抢单实例锁。同一时刻只允许一个实例改动安装目录：
// 两个实例同时安装/卸载会争抢同一个安装目录，而且常驻副本正在运行时，
// 别的实例既替换不了也删不掉安装目录。
//
// 拿不到锁且对方闲着时，直接把那个实例结束掉——它就是个开着没干活的窗口
// （用户手动打开后晾在一边），没有进行中的工作可丢，比"请求它自己退出"省掉一整套协议。
// 对方正在安装/修复/卸载/升级（见 winapi.MarkBusy）时必须收手：强杀会把安装目录留在半成品状态。
func acquireInstanceLock() error {
	if err := winapi.AcquireInstanceLock(instanceLockTimeout); err == nil {
		return nil
	}
	if !winapi.IsOtherInstanceIdle() {
		return errors.New("KfuPet 更新程序正在安装或修复中，请等它完成后再试")
	}

	pid := winapi.FindOtherProcessPID(otherInstanceNames)
	if pid == 0 {
		// 进程找不到却抢不到锁：可能是句柄残留，交回原来的提示让用户自己处理。
		return errors.New("另一个 KfuPet 更新程序正在运行，请先关闭它再试")
	}
	if err := winapi.KillProcess(pid); err != nil {
		return fmt.Errorf("结束旧的更新程序失败：%w", err)
	}
	// 强杀后映像与它占的资源还要一点时间释放，等它退出再抢锁。
	winapi.WaitProcessExitTimeout(pid, instanceLockTimeout)
	return winapi.AcquireInstanceLock(instanceLockTimeout)
}

func main() {
	os.Exit(run())
}

// run 是真正的入口，返回进程退出码。
// 用返回值而不是就地 os.Exit，是为了让 defer（放锁、安排临时副本自删）都能执行。
func run() int {
	cmd := parseArgs(os.Args[1:])
	cleanStaleTempDirs() // 兜底清理崩溃/被强杀留下的临时副本目录

	// 同一时刻只允许一个实例：两个实例同时安装/卸载会争抢同一个安装目录，
	// 而且常驻副本正在运行时，别的实例既替换不了也删不掉安装目录。
	// 占着锁的旧实例若只是个闲着没干活的窗口，会在这里被结束掉（见 acquireInstanceLock）。
	if err := acquireInstanceLock(); err != nil {
		winapi.NotifyError("KfuPet 无法启动", err.Error())
		return 1
	}
	defer winapi.ReleaseInstanceLock()
	// 带活来的实例（升级、静默卸载）从进来到退出都在干活，先声明出去：
	// 否则别的实例会把它当成"闲着的窗口"结束掉，正在等它的桌宠就再也等不到结果。
	// （普通打开的界面这一步不声明，界面开着不动就一直是"闲着"。）
	if cmd.Action != "" {
		winapi.MarkBusy()
		defer winapi.MarkIdle()
	}
	// 若自身是交棒过来的临时副本，退出后把自己的目录也删掉。
	defer removeTempDirLater()

	// 要删除/替换安装目录的动作，若自身正运行于该目录内（常驻副本），
	// 先交棒给临时副本：运行中的 exe 映像被占用，不搬走就会卡住整个操作。
	// （relayToTemp 内部会先放锁，副本才拿得到。）
	if cmd.modifiesInstallDir() {
		if dir := resolveInstallDir(cmd); dir != "" && fsx.IsSelfWithin(dir) {
			if err := relayToTemp(cmd); err != nil {
				winapi.NotifyError("KfuPet 无法继续", err.Error())
				return 1
			}
			return 0
		}
	}

	// 升级（--action=update）走图形界面：进界面后直接进升级流程（见 runGUI）。
	// 安装位置取不到就没得升，此时还没有窗口可用，只能弹系统提示。
	if cmd.Action == actionUpdate && resolveInstallDir(cmd) == "" {
		winapi.NotifyError("KfuPet 升级失败", "未找到 KfuPet 的安装位置，无法升级。")
		return 1
	}

	// 静默卸载：不带界面，直接删程序文件、快捷方式与安装信息。
	if cmd.Action == actionUninstall && cmd.Yes {
		if err := runSilentUninstall(cmd); err != nil {
			winapi.NotifyError("KfuPet 卸载失败", err.Error())
			return 1
		}
		return 0
	}

	runGUI(cmd)
	return 0
}

// runGUI 启动图形界面。
// 传 --action=uninstall 时会直接弹出卸载确认框，省去在主界面再点一次。
func runGUI(cmd command) {
	a := app.New()
	// 主题必须在建窗口之前装上：窗口创建时会按当前主题算一次布局与配色。
	a.Settings().SetTheme(uitheme.New())
	// 窗口图标交给 exe 里由 app.rc 链入的多尺寸图标（含 16/20/24/32 等）。
	// 这里若再设单张位图，Fyne 会按原图尺寸交给系统，标题栏/任务栏要 16/32 时
	// 只能把它缩小，反而变糊。

	w := a.NewWindow("KfuPetInstall")
	w.Resize(fyne.NewSize(650, 470))
	w.SetFixedSize(true)
	w.CenterOnScreen()

	newController(cmd, a, w).run()
}
