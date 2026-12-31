// Package archive 负责安装包的读取、校验与解压。
//
// 安装包来自网络，其中的条目名不可信：任何写到目标目录之外的路径都必须拒绝。
// 解压出来的文件还要能经受"装完立刻断电"这种场景，因此每个文件写完都会落盘。
package archive

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CheckReadable 确认文件是可打开的 zip，供拿不到发布信息时做最低限度校验。
func CheckReadable(path string) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("安装包不可用：%w", err)
	}
	defer r.Close()
	if len(r.File) == 0 {
		return errors.New("安装包为空")
	}
	return nil
}

// ExtractZip 把 zip 包解压到 dstDir，兼容两种打包结构：
//   - 扁平：条目直接位于包根；
//   - 带单一顶层目录：所有条目都位于同一个顶层目录之下（如全部在 KfuPet/ 内），
//     此时自动剥掉这层，使内容落到 dstDir 根下。
//
// 同时拒绝任何写到 dstDir 之外的条目（zip slip）。
func ExtractZip(zipPath, dstDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开安装包失败：%w", err)
	}
	defer r.Close()

	prefix := RootDir(r.File)

	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}

	for _, f := range r.File {
		name := strings.TrimPrefix(f.Name, prefix)
		if name == "" {
			continue // 顶层目录自身
		}

		target := filepath.Join(dstDir, filepath.FromSlash(name))
		if !withinDir(dstDir, target) {
			return fmt.Errorf("安装包内路径越界：%s", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := extractFile(f, target); err != nil {
			return err
		}
	}
	return nil
}

// RootDir 返回需要剥掉的顶层目录前缀（形如 "KfuPet/"）。
// 仅当所有条目都位于同一个顶层目录之下时才剥掉；只要有条目直接位于包根
// （说明包本身已是扁平结构），就返回空串。
// "."、".." 与空段不算合法的顶层目录，否则会把越界条目"洗白"进目标目录。
func RootDir(files []*zip.File) string {
	root := ""
	for _, f := range files {
		seg, _, ok := strings.Cut(f.Name, "/")
		if !ok || seg == "" || seg == "." || seg == ".." {
			return ""
		}
		if root == "" {
			root = seg
			continue
		}
		if seg != root {
			return ""
		}
	}
	if root == "" {
		return ""
	}
	return root + "/"
}

// withinDir 判断 target 是否位于 baseDir 之内。
func withinDir(baseDir, target string) bool {
	rel, err := filepath.Rel(baseDir, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func extractFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	// 落盘后再关：安装完成后若立刻断电（如虚拟机强制关机），只留在系统缓存里的
	// 数据会丢，文件会以"大小正常、内容残缺"的形态留下来。
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
