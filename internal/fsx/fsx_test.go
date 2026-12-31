package fsx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathWithin(t *testing.T) {
	tests := []struct {
		name   string
		base   string
		target string
		want   bool
	}{
		{"子路径在目录内", `C:\App`, `C:\App\x.exe`, true},
		{"目录自身算在目录内", `C:\App`, `C:\App`, true},
		{"同前缀的兄弟目录不算", `C:\App`, `C:\App2\x.exe`, false},
		{"上跳到父目录不算", `C:\App`, `C:\x.exe`, false},
		{"大小写不同也认得出是子路径", `C:\APP`, `c:\app\x.exe`, true},
		{"不同盘符不算", `C:\App`, `D:\App\x.exe`, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PathWithin(tt.base, tt.target); got != tt.want {
				t.Errorf("PathWithin(%q, %q) = %v，期望 %v", tt.base, tt.target, got, tt.want)
			}
		})
	}
}

func TestSamePath(t *testing.T) {
	if !SamePath(`C:\App\KfuPet.exe`, `c:\app\kfupet.exe`) {
		t.Error("只有大小写不同的路径应视为同一路径")
	}
	if !SamePath(`C:\App\.\KfuPet.exe`, `C:\App\KfuPet.exe`) {
		t.Error("带 . 段的同一路径应视为同一路径")
	}
	if SamePath(`C:\App\a.exe`, `C:\App\b.exe`) {
		t.Error("不同文件不应视为同一路径")
	}
}

func TestCopyFileWritesContent(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dst := filepath.Join(dir, "sub", "dst.txt")

	if err := os.WriteFile(src, []byte("payload"), 0o644); err != nil {
		t.Fatalf("准备源文件失败：%v", err)
	}
	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("复制失败：%v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("读取目标文件失败：%v", err)
	}
	if string(got) != "payload" {
		t.Errorf("目标文件内容是 %q，期望 %q", string(got), "payload")
	}
}

func TestCopyFileToSelfIsNoop(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("keep"), 0o644); err != nil {
		t.Fatalf("准备文件失败：%v", err)
	}

	// 复制到自身不能把文件截断成空——运行中的 exe 映像尤其不能被这样动。
	if err := CopyFile(path, path); err != nil {
		t.Fatalf("复制到自身不应报错：%v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取文件失败：%v", err)
	}
	if string(got) != "keep" {
		t.Errorf("复制到自身后内容变成 %q，期望原文 %q", string(got), "keep")
	}
}

func TestReplaceFileAtomic(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "new.txt")
	dst := filepath.Join(dir, "target", "old.txt")

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("准备目录失败：%v", err)
	}
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatalf("准备目标文件失败：%v", err)
	}
	if err := os.WriteFile(src, []byte("new"), 0o644); err != nil {
		t.Fatalf("准备源文件失败：%v", err)
	}

	if err := ReplaceFile(src, dst); err != nil {
		t.Fatalf("替换失败：%v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("读取目标文件失败：%v", err)
	}
	if string(got) != "new" {
		t.Errorf("替换后内容是 %q，期望 %q", string(got), "new")
	}

	// 临时文件不能残留在目标目录里。
	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatalf("读取目录失败：%v", err)
	}
	for _, e := range entries {
		if e.Name() != "old.txt" {
			t.Errorf("残留了临时文件：%s", e.Name())
		}
	}
}

func TestFileSHA256(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatalf("准备文件失败：%v", err)
	}

	// "abc" 的 sha256 是固定值，锁住实现不会悄悄换成别的算法。
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	got, err := FileSHA256(path)
	if err != nil {
		t.Fatalf("计算哈希失败：%v", err)
	}
	if got != want {
		t.Errorf("FileSHA256() = %s，期望 %s", got, want)
	}
}

func TestIsDir(t *testing.T) {
	dir := t.TempDir()
	if !IsDir(dir) {
		t.Error("已存在的目录应被判为目录")
	}
	if IsDir(filepath.Join(dir, "missing")) {
		t.Error("不存在的路径不应被判为目录")
	}
}
