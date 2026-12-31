package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kfupet-installer/internal/appinfo"
	"kfupet-installer/internal/fsx"
	"kfupet-installer/internal/winapi"
)

// processWaitTimeout 是等待目标进程退出的上限；超时仍继续，由后续占用检测兜底报错。
const processWaitTimeout = 60 * time.Second

// relayToTemp 把自身复制到临时目录并重启一个副本来继续执行 c，本进程随即退出。
// 临时副本位于安装目录之外，因此它能删除/替换安装目录；它会先等本进程退出
// （通过追加的 --wait-pid），以免本进程的映像仍占用安装目录内的文件。
func relayToTemp(c command) error {
	// 副本要接着干活，得先拿得到单实例锁，所以交棒前必须先让出去。
	winapi.ReleaseInstanceLock()

	tempDir, err := os.MkdirTemp("", appinfo.TempDirPrefix)
	if err != nil {
		return fmt.Errorf("创建临时目录失败：%w", err)
	}

	dst := filepath.Join(tempDir, appinfo.UpdaterName)
	if err := fsx.CopySelf(dst); err != nil {
		return fmt.Errorf("准备临时副本失败：%w", err)
	}

	c.WaitPIDs = append(c.WaitPIDs, os.Getpid())
	if err := winapi.StartDetached(dst, tempDir, c.args()); err != nil {
		return fmt.Errorf("启动临时副本失败：%w", err)
	}
	return nil
}

// waitForProcesses 依次等待给定进程退出，每个最多等 processWaitTimeout。
// 进程不存在或无权限打开时直接跳过，由后续占用检测兜底。
func waitForProcesses(pids []int) {
	for _, pid := range pids {
		if pid <= 0 || pid == os.Getpid() {
			continue
		}
		winapi.WaitProcessExit(pid, processWaitTimeout)
	}
}

// removeTempDirLater 安排在本进程退出后删掉临时副本目录。
// 只在自己确实位于临时副本目录内时才动手，避免误删安装目录。
func removeTempDirLater() {
	dir := fsx.SelfDir()
	if dir == "" || !strings.HasPrefix(filepath.Base(dir), appinfo.TempDirPrefix) {
		return
	}
	winapi.RemoveTempDirLater(dir)
}

// staleTempFileAge 是判定临时文件"陈旧"的年龄下限。
// 下载中途落地的临时文件（KfuPetUpdate-*.zip/.exe）正常会随流程删除（defer），
// 崩溃、被强杀时会残留；但删早了可能误删另一个实例正在写入的那份。
// 下载整体有 installTimeout（30 分钟）兜底，超过这个年龄的文件不可能还有活的写入者。
const staleTempFileAge = 1 * time.Hour

// cleanStaleTempDirs 清理遗留下来的临时副本目录与下载临时文件。
// 正常退出的副本会自删目录（见 removeTempDirLater），这里兜底的是崩溃、
// 被强杀等没走成清理的情况。仍被占用的（另一个实例正在用）删除会失败，忽略即可。
func cleanStaleTempDirs() {
	base := os.TempDir()
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	self := fsx.SelfDir()
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), appinfo.TempDirPrefix) {
			continue
		}
		path := filepath.Join(base, e.Name())
		if !e.IsDir() {
			// 只挑陈旧的删：年轻的文件可能正被另一个实例下载并写入。
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) < staleTempFileAge {
				continue
			}
			_ = os.Remove(path)
			continue
		}
		if fsx.SamePath(path, self) {
			continue // 正在就地运行，别把自己删了
		}
		_ = os.RemoveAll(path)
	}
}
