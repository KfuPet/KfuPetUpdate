// Package fsx 封装文件系统与自身路径相关的通用操作。
//
// 这里每个函数都带着"做错就留下半成品"的前提：正在运行的映像删不掉、
// 只停在系统缓存里的数据会随断电消失、替换到一半的目录不可用。
// 因此实现与取舍集中在一处，注释跟着代码走，不让各流程各写一份。
package fsx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SelfPath 返回当前进程的 exe 路径。
func SelfPath() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Clean(self), nil
}

// SelfDir 返回当前进程所在目录；取不到时返回空串。
func SelfDir() string {
	self, err := SelfPath()
	if err != nil {
		return ""
	}
	return filepath.Dir(self)
}

// IsSelfWithin 判断本程序是否正运行于 dir 内。
// 是则任何删除/替换 dir 的操作都会因自身映像被占用而失败，必须先交棒给临时副本。
func IsSelfWithin(dir string) bool {
	self, err := SelfPath()
	if err != nil {
		return false
	}
	return PathWithin(dir, self)
}

// PathWithin 判断 target 是否位于 base 之内；base 尚不存在也能判断。
// 先统一大小写，避免注册表里的路径与实际路径大小写不同导致漏判。
func PathWithin(base, target string) bool {
	base, target = strings.ToLower(base), strings.ToLower(target)
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// SamePath 判断两个路径是否指向同一个文件（大小写不敏感）。
func SamePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// CopySelf 把当前运行的程序复制到 dst。
// 运行中的 exe 映像允许以只读方式打开，所以读自己没有障碍；
// 写目标必须是别的路径，否则会撞上"自己占用自己"。
func CopySelf(dst string) error {
	self, err := SelfPath()
	if err != nil {
		return err
	}
	return CopyFile(self, dst)
}

// CopyFile 把 src 的内容复制到 dst，覆盖已有内容。
// 写目标必须是别的文件，否则会撞上"自己占用自己"（运行中的 exe 映像）。
func CopyFile(src, dst string) error {
	if SamePath(src, dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	// 写完先落盘再关闭：常驻副本是安装末尾写入的大文件，只停在系统缓存里时，
	// 紧接着断电（如虚拟机强制关机）会把数据截断，留下一个内容残缺的坏 exe。
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// IsDir 判断路径是否为已存在的目录。
func IsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// IsFileBusy 判断给定文件是否正被运行占用。
// Windows 上正在运行的 exe 映像不允许以写方式打开，据此判断。
// 文件不存在或本就打不开时按"未占用"处理，让后续步骤报出真实错误。
func IsFileBusy(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return true
	}
	f.Close()
	return false
}

// FileSHA256 计算文件的 sha256，返回小写十六进制串。
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ReplaceDir 用暂存目录整体替换安装目录。
// 先把旧目录改名为备份，再把暂存目录改名到位；第二步失败时回滚备份，
// 避免出现"新文件只替换了一半"的状态。
func ReplaceDir(stagingDir, installDir string) error {
	backupDir := installDir + ".old"
	if err := os.RemoveAll(backupDir); err != nil {
		return err
	}

	hasOld := false
	if _, err := os.Stat(installDir); err == nil {
		if err := os.Rename(installDir, backupDir); err != nil {
			return fmt.Errorf("备份原有安装目录失败：%w", err)
		}
		hasOld = true
	}

	if err := os.Rename(stagingDir, installDir); err != nil {
		if hasOld {
			if rbErr := os.Rename(backupDir, installDir); rbErr != nil {
				return fmt.Errorf("替换安装目录失败，且回滚未成功（原有文件仍保留在 %s）：%w",
					backupDir, err)
			}
		}
		return fmt.Errorf("替换安装目录失败：%w", err)
	}

	if hasOld {
		// 备份一般能删掉；若因文件仍被占用而残留，属于可接受的少量垃圾。
		_ = os.RemoveAll(backupDir)
	}
	return nil
}

// ReplaceFile 用 src 的内容覆盖 dst。
// 先在同目录下写临时文件再改名：同卷改名是原子操作，不会留下写了一半的文件。
func ReplaceFile(src, dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(dst)+".repair-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// 改名成功后这里什么都删不到，是正常情况。
	defer func() {
		tmp.Close()
		os.Remove(tmpName)
	}()

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if _, err := io.Copy(tmp, in); err != nil {
		return err
	}
	// 与安装同样的落盘要求：修复完成后若立刻断电，补上的文件也不该是残缺的。
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}
