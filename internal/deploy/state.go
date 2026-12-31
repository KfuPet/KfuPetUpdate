package deploy

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"kfupet-installer/internal/appinfo"
	"kfupet-installer/internal/fsx"
	"kfupet-installer/internal/winreg"
)

// State 是本机 KfuPet 的安装状态，界面据此决定可用操作。
type State struct {
	Installed bool   // 是否已安装
	Path      string // 安装目录（Installed 为真时有效）
	Version   string // 本地版本号（Installed 为真时有效）
}

// Detect 读取注册表安装记录并校验其是否仍然有效。
// 若注册表存在记录但程序文件已不在（例如用户直接删了整个文件夹），
// 说明是残留记录：清理注册表并返回"未安装"，避免界面停留在已安装状态却无法操作。
func Detect() State {
	rec, err := winreg.ReadInstallRecord()
	if err != nil || rec == nil || rec.InstallPath == "" {
		return State{}
	}

	exePath := filepath.Join(rec.InstallPath, appinfo.ExeName)
	if info, err := os.Stat(exePath); err != nil || info.IsDir() {
		_ = winreg.ClearInstallRecord()
		_ = winreg.ClearUninstallEntry() // 标准卸载入口是成对写入的，一并清掉
		return State{}
	}

	return State{
		Installed: true,
		Path:      rec.InstallPath,
		Version:   rec.DisplayVersion,
	}
}

// DefaultDir 返回向导预填的默认安装目录。
// 装到 %ProgramFiles% 需要管理员权限，而本程序以 requireAdministrator 运行
// （见 app.manifest），因此这里的写入不会因权限不足失败。
func DefaultDir() string {
	if base := os.Getenv("ProgramFiles"); base != "" {
		return filepath.Join(base, appinfo.InstallDirName)
	}
	// 极少数取不到 ProgramFiles 的环境下退回用户目录。
	if base, err := os.UserCacheDir(); err == nil {
		return filepath.Join(base, "Programs", appinfo.InstallDirName)
	}
	return ""
}

// isVolumeRoot 判断路径是否就是文件系统根（如 F:\ 或 F:）。
// 判据是"去掉尾部分隔符后，除卷名外不剩任何内容"，而不是 filepath.Dir(dir) == dir ——
// 后者对 "F:\" 与 "F:" 给出不同结果，会漏判其中一种写法。
//
// 卷名为空时一律不算，这样也顺手挡住了光秃秃的盘符 "F"：它的 Dir 是 "."（而非它自己），
// 单看 Dir 会漏判，但它同样会把文件撒在整块盘根下。网络共享根（\\server\share）
// 也会被认出来，此处的调用方需按各自的方式处理。
func isVolumeRoot(dir string) bool {
	vol := filepath.VolumeName(dir)
	if vol == "" {
		return false
	}
	return strings.TrimRight(dir[len(vol):], `\/`) == ""
}

// ResolveTarget 把用户选定的位置整理成最终的安装目录。
// 直接选了磁盘根目录时自动在其下补一层 appinfo.InstallDirName：安装会把文件直接放进所选目录，
// 落在整块磁盘根下既乱又容易与别的目录混在一起，与其报错让用户自己再选一次，
// 不如直接给出 <盘符>:\KfuPet 让他确认或再改。
func ResolveTarget(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" || !isVolumeRoot(dir) {
		return dir
	}
	return filepath.Join(dir, appinfo.InstallDirName)
}

// ValidateDir 校验用户选定的安装目录。
// 安装会把程序文件直接放进所选目录，因此必须排除磁盘（或网络共享）根目录，
// 否则几百个文件会散落在整块磁盘的根下。调用方通常已用 ResolveTarget
// 做过自动填充（选了盘符根会补成 <盘符>:\KfuPet），这里兜的是它填不出来的情况：
// 网络共享根，以及所选位置恰好就叫 KfuPet 的磁盘根。
func ValidateDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("请先选择安装位置")
	}
	if filepath.Dir(dir) == dir {
		return errors.New("不能安装到磁盘根目录，请在根目录下新建一个文件夹后再选择")
	}
	return nil
}

// KfuPetRunning 判断安装目录内的 KfuPet 是否正在运行。
// 升级要整体替换安装目录，正在运行的 exe 映像替换不掉，因此动手前先拦住用户。
func KfuPetRunning(installDir string) bool {
	return fsx.IsFileBusy(filepath.Join(installDir, appinfo.ExeName))
}
