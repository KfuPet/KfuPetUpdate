package archive

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeZip 按给定条目名建一个 zip 包，内容都是条目名本身，便于核对解压结果。
func writeZip(t *testing.T, dir string, names []string) string {
	t.Helper()

	path := filepath.Join(dir, "test.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建测试包失败：%v", err)
	}
	zw := zip.NewWriter(f)
	for _, name := range names {
		// 以 "/" 结尾的是目录条目，zip 写入器不允许往目录里写内容。
		if strings.HasSuffix(name, "/") {
			if _, err := zw.CreateHeader(&zip.FileHeader{Name: name}); err != nil {
				zw.Close()
				f.Close()
				t.Fatalf("写入目录条目 %q 失败：%v", name, err)
			}
			continue
		}
		w, err := zw.Create(name)
		if err != nil {
			zw.Close()
			f.Close()
			t.Fatalf("写入条目 %q 失败：%v", name, err)
		}
		if _, err := w.Write([]byte(name)); err != nil {
			zw.Close()
			f.Close()
			t.Fatalf("写入条目内容 %q 失败：%v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		t.Fatalf("关闭 zip 写入器失败：%v", err)
	}
	f.Close()
	return path
}

// zipEntries 读出 zip 包里的全部条目，供 RootDir 使用。
func zipEntries(t *testing.T, path string) []*zip.File {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("打开测试包失败：%v", err)
	}
	t.Cleanup(func() { r.Close() })
	return r.File
}

func TestRootDir(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  string
	}{
		{"扁平结构不剥壳", []string{"KfuPet.exe", "KfuPet.dll"}, ""},
		{"单层目录下的文件也视为扁平", []string{"KfuPet.exe", "lib/a.dll"}, ""},
		{"单一顶层目录要剥壳", []string{"KfuPet/KfuPet.exe", "KfuPet/lib/a.dll"}, "KfuPet/"},
		{"顶层目录条目自身也算", []string{"KfuPet/"}, "KfuPet/"},
		{"两个顶层目录不剥", []string{"KfuPet/a.exe", "other/b.txt"}, ""},
		{"上跳条目不算合法顶层目录", []string{"../evil.txt"}, ""},
		{"当前目录条目不算合法顶层目录", []string{"./a.exe"}, ""},
		{"空条目名不剥壳", []string{""}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeZip(t, t.TempDir(), tt.files)
			if got := RootDir(zipEntries(t, path)); got != tt.want {
				t.Errorf("RootDir() = %q，期望 %q", got, tt.want)
			}
		})
	}
}

func TestExtractZipFlat(t *testing.T) {
	dir := t.TempDir()
	zipPath := writeZip(t, dir, []string{"KfuPet.exe", "lib/a.dll"})
	dst := filepath.Join(dir, "out")

	if err := ExtractZip(zipPath, dst); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	assertFileContent(t, filepath.Join(dst, "KfuPet.exe"), "KfuPet.exe")
	assertFileContent(t, filepath.Join(dst, "lib", "a.dll"), "lib/a.dll")
}

func TestExtractZipStripsSingleTopDir(t *testing.T) {
	dir := t.TempDir()
	zipPath := writeZip(t, dir, []string{"KfuPet/KfuPet.exe", "KfuPet/lib/a.dll"})
	dst := filepath.Join(dir, "out")

	if err := ExtractZip(zipPath, dst); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	// 剥壳后内容应直接落在目标目录根下，而不是嵌套一层 KfuPet。
	assertFileContent(t, filepath.Join(dst, "KfuPet.exe"), "KfuPet/KfuPet.exe")
	assertFileContent(t, filepath.Join(dst, "lib", "a.dll"), "KfuPet/lib/a.dll")
}

func TestExtractZipRejectsZipSlip(t *testing.T) {
	dir := t.TempDir()
	zipPath := writeZip(t, dir, []string{"../evil.txt"})
	dst := filepath.Join(dir, "out")

	err := ExtractZip(zipPath, dst)
	if err == nil {
		t.Fatal("越界条目应当被拒绝，实际解压成功")
	}
	if !strings.Contains(err.Error(), "路径越界") {
		t.Errorf("错误信息应说明路径越界，实际为：%v", err)
	}
	// 越界文件不能真的被写到目标目录之外。
	if _, statErr := os.Stat(filepath.Join(dir, "evil.txt")); statErr == nil {
		t.Error("越界条目被写到了目标目录之外")
	}
}

func TestCheckReadable(t *testing.T) {
	dir := t.TempDir()
	zipPath := writeZip(t, dir, []string{"a.txt"})
	if err := CheckReadable(zipPath); err != nil {
		t.Errorf("可读的包被判为不可用：%v", err)
	}

	bad := filepath.Join(dir, "bad.zip")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o644); err != nil {
		t.Fatalf("准备坏包失败：%v", err)
	}
	if err := CheckReadable(bad); err == nil {
		t.Error("非 zip 文件应当被判为不可用")
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", path, err)
	}
	if string(got) != want {
		t.Errorf("%s 的内容是 %q，期望 %q", path, string(got), want)
	}
}
