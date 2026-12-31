package release

import (
	"errors"
	"fmt"
	"os"

	"kfupet-installer/internal/archive"
	"kfupet-installer/internal/fsx"
	"kfupet-installer/internal/progress"
)

// VerifyArchive 校验安装包。
// 拿到哈希清单时以清单里的压缩包 sha256 为准——它不依赖发布接口是否给摘要，
// 因此从镜像源下到的包也能验证；其次是发布信息的 sha256 摘要，再次是文件大小；
// 三者都没有时（发布版没带清单、接口也不给摘要）退回最低限度校验——确认是可打开的 zip。
//
// art 是发布信息里选定源的产物，在线安装路径下必定非 nil；这里的 nil 判断只是
// 防御性写法，拿它当"发布信息可能缺失"的入口并不成立。
func VerifyArchive(path string, art *Artifact, man *Manifest, report progress.Func) error {
	progress.Report(report, StageVerifying)

	if man != nil && man.ZipSHA256 != "" {
		// 选定源同时给出摘要时交叉核对：两者不一致说明清单与包并非同一次发布，
		// 与其照着一份对不上的清单放行，不如直接报错。
		if art != nil {
			if digest := sha256Hex(art.Digest); digest != "" && digest != man.ZipSHA256 {
				return errors.New("安装包校验失败：哈希清单与发布信息不一致")
			}
		}
		got, err := fsx.FileSHA256(path)
		if err != nil {
			return err
		}
		if got != man.ZipSHA256 {
			return errors.New("安装包校验失败：sha256 与哈希清单不符")
		}
		return nil
	}

	if art != nil {
		if want := sha256Hex(art.Digest); want != "" {
			got, err := fsx.FileSHA256(path)
			if err != nil {
				return err
			}
			if got != want {
				return errors.New("安装包校验失败：sha256 与发布信息不符")
			}
			return nil
		}

		if art.Size > 0 {
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			if info.Size() != art.Size {
				return fmt.Errorf("安装包校验失败：大小不符（预期 %d 字节，实际 %d 字节）",
					art.Size, info.Size())
			}
		}
	}

	// 没有摘要可依据时，至少确认文件是可打开的 zip，把"选错文件"挡在解压之前。
	return archive.CheckReadable(path)
}
