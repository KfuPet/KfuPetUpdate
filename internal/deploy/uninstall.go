package deploy

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kfupet-installer/internal/appinfo"
	"kfupet-installer/internal/fsx"
	"kfupet-installer/internal/shortcut"
	"kfupet-installer/internal/winapi"
	"kfupet-installer/internal/winreg"
)

// UninstallOptions 是卸载时用户的选择。
type UninstallOptions struct {
	KeepUserData bool // 保留个人数据
}

// userDataDirs 返回 KfuPet 可能写入的个人数据目录。
// KfuPet 是 .NET 应用，按惯例取 Roaming（%APPDATA%）与 Local（%LOCALAPPDATA%）下的同名目录；
// 若实际路径不同，改这一处即可。
func userDataDirs() []string {
	var dirs []string
	if base, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(base, "KfuPet"))
	}
	if base, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, filepath.Join(base, "KfuPet"))
	}
	return dirs
}

// TerminateKfuPet 强制终止正在运行的 KfuPet，并等它的映像释放。
// 只有用户在「KfuPet 正在运行」的询问里点了「强制终止」才会走到这里。
// 杀完必须确认进程真的退出：映像不释放，紧接着的删除安装目录仍会失败。
func TerminateKfuPet(installDir string) error {
	deadline := time.Now().Add(killWaitTimeout)
	for {
		pid := winapi.FindOtherProcessPID([]string{appinfo.ExeName})
		if pid == 0 {
			// 进程列表里没有 KfuPet：要么它刚好自己退了，要么占用来自别处（如杀软）。
			// 后者不能当成已解决，否则调用方会反复弹询问框。
			if KfuPetRunning(installDir) {
				return fmt.Errorf("未找到运行中的 KfuPet 进程，但安装目录仍被占用，请稍后再试")
			}
			return nil
		}
		if err := winapi.KillProcess(pid); err != nil {
			return fmt.Errorf("终止 KfuPet 进程失败：%w", err)
		}
		winapi.WaitProcessExitTimeout(pid, killWaitTimeout)
		if !KfuPetRunning(installDir) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("KfuPet 仍在运行，请手动退出后再卸载")
		}
	}
}

// Uninstall 卸载 KfuPet，返回被降级为警告的问题。
// 顺序很关键：先删程序文件，最后才删注册表记录。中间任何一步失败都保留注册表，
// 用户重试时才有据可依；反过来（先删记录）会留下"显示未安装、文件却还在"的状态，
// 用户以为卸干净了，比直接报错更糟。
// 例外是快捷方式与开机自启项：删不掉只是残留一个指向已删程序的死入口，不该把卸载判为失败
// （注册表记录仍要清，否则「应用和功能」里会留一条卸不掉的条目）。
func Uninstall(installDir string, opts UninstallOptions) ([]string, error) {
	// 程序正在运行时文件被占用，先让用户退出。
	if KfuPetRunning(installDir) {
		return nil, fmt.Errorf("KfuPet 正在运行，请先退出后再卸载")
	}

	// 自身就在安装目录里时删不掉自己，会留下删了一半的目录且注册表未清。
	// 正常流程中调用方已交棒给临时副本，这里只是兜底。
	if fsx.IsSelfWithin(installDir) {
		return nil, fmt.Errorf("更新程序正运行于安装目录内，无法删除该目录")
	}

	if err := os.RemoveAll(installDir); err != nil {
		return nil, fmt.Errorf("删除安装目录失败：%w", err)
	}
	// 顺带清掉安装过程中可能遗留的暂存与备份目录。
	for _, leftover := range []string{installDir + ".new", installDir + ".old"} {
		if err := os.RemoveAll(leftover); err != nil {
			return nil, fmt.Errorf("清理残留目录失败（%s）：%w", leftover, err)
		}
	}

	var warnings []string
	// shortcut.Remove 内部已重试过，仍失败就记一条提示继续往下清。
	if err := shortcut.Remove(); err != nil {
		warnings = append(warnings, "删除快捷方式失败："+err.Error()+"。可能有指向 KfuPet 的快捷方式残留，请手动删除。")
	}

	// KfuPet 的「开机自启动」开关会往 HKCU Run 写一项，程序文件删掉后它就指向死路径，
	// 必须一并清掉。与快捷方式同理：清不掉只是残留一条死启动项，不该把卸载判为失败。
	// 注意这一项与「保留个人数据」无关：数据留不留，启动项都得删。
	if err := winreg.ClearStartupEntry(); err != nil {
		warnings = append(warnings, "删除开机自启项失败："+err.Error()+"。请在「任务管理器 → 启动应用」中手动禁用。")
	}

	if !opts.KeepUserData {
		if err := removeUserData(); err != nil {
			return warnings, err
		}
	}

	if err := winreg.ClearInstallRecord(); err != nil {
		return warnings, fmt.Errorf("删除安装信息失败：%w", err)
	}
	if err := winreg.ClearUninstallEntry(); err != nil {
		return warnings, fmt.Errorf("删除卸载入口失败：%w", err)
	}
	return warnings, nil
}

// removeUserData 删除 KfuPet 的个人数据目录；目录本就不存在不算错误。
func removeUserData() error {
	for _, dir := range userDataDirs() {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("删除个人数据失败（%s）：%w", dir, err)
		}
	}
	return nil
}
