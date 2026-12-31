package release

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// pkgSuffix 返回当前平台安装包的后缀，与实现里的判定保持一致。
func pkgSuffix() string {
	return "-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
}

func TestArtifactForPicksPlatformPackage(t *testing.T) {
	info := &Info{
		Version: "v1.0.0",
		Artifacts: []Artifact{
			{Name: "Source code (zip)"},
			{Name: "KfuPet" + pkgSuffix(), DownloadURL: "https://example.com/a"},
			{Name: "KfuPet-manifest.json"},
		},
	}

	art, err := info.ArtifactFor()
	if err != nil {
		t.Fatalf("应能挑出平台安装包，实际报错：%v", err)
	}
	if art.DownloadURL != "https://example.com/a" {
		t.Errorf("挑错了产物：%+v", art)
	}
}

func TestArtifactForReportsMissingPlatformPackage(t *testing.T) {
	info := &Info{Version: "v1.0.0", Artifacts: []Artifact{{Name: "Source code (zip)"}}}
	if _, err := info.ArtifactFor(); err == nil {
		t.Fatal("没有平台安装包时应当报错")
	}
}

func TestArtifactsForOrdersSelectedSourceFirst(t *testing.T) {
	selected := Artifact{Name: "KfuPet" + pkgSuffix(), DownloadURL: "selected"}
	mirror := Artifact{Name: "KfuPet" + pkgSuffix(), DownloadURL: "mirror"}
	info := &Info{
		Artifacts: []Artifact{{Name: "KfuPet-manifest.json"}, selected},
		Mirrors:   []Artifact{mirror, {Name: "KfuPet-manifest.json"}},
	}

	got := info.ArtifactsFor()
	if len(got) != 2 {
		t.Fatalf("候选数应为 2，实际 %d：%+v", len(got), got)
	}
	if got[0].DownloadURL != "selected" || got[1].DownloadURL != "mirror" {
		t.Errorf("候选顺序应为选定源在前，实际为 %q, %q", got[0].DownloadURL, got[1].DownloadURL)
	}
}

func TestManifestAndInstallerCandidates(t *testing.T) {
	info := &Info{
		Artifacts: []Artifact{
			{Name: "KfuPet-manifest.json", DownloadURL: "selected-manifest"},
			{Name: "KfuPetInstall.exe", DownloadURL: "selected-installer"},
		},
		Mirrors: []Artifact{
			{Name: "KfuPet-manifest.json", DownloadURL: "mirror-manifest"},
			{Name: "KfuPetInstall.exe", DownloadURL: "mirror-installer"},
		},
	}

	mans := info.ManifestCandidates()
	if len(mans) != 2 || mans[0].DownloadURL != "selected-manifest" || mans[1].DownloadURL != "mirror-manifest" {
		t.Errorf("清单候选顺序不对：%+v", mans)
	}

	// 名字为空时按缺省附件名兜底，行为与安装器更新逻辑一致。
	insts := info.InstallerCandidates("")
	if len(insts) != 2 || insts[0].DownloadURL != "selected-installer" {
		t.Errorf("安装器候选顺序不对：%+v", insts)
	}
}

// newFile 在临时目录写一个文件并返回其路径与 sha256。
func newFile(t *testing.T, dir, name string, content []byte) (string, string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("准备文件失败：%v", err)
	}
	sum := sha256.Sum256(content)
	return path, hex.EncodeToString(sum[:])
}

// newTestZip 写一个合法的 zip 包，返回路径与字节数。
func newTestZip(t *testing.T, dir string) (string, int64) {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("KfuPet.exe")
	if err != nil {
		t.Fatalf("写入测试包失败：%v", err)
	}
	if _, err := w.Write([]byte("exe")); err != nil {
		t.Fatalf("写入测试包内容失败：%v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭测试包失败：%v", err)
	}

	path := filepath.Join(dir, "valid.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("落地测试包失败：%v", err)
	}
	return path, int64(buf.Len())
}

func TestVerifyArchive(t *testing.T) {
	dir := t.TempDir()
	path, digest := newFile(t, dir, "pkg.zip", []byte("package-bytes"))

	t.Run("清单哈希一致时通过", func(t *testing.T) {
		man := &Manifest{Version: "1.0.0", ZipSHA256: digest}
		if err := VerifyArchive(path, nil, man, nil); err != nil {
			t.Errorf("哈希一致应通过，实际：%v", err)
		}
	})

	t.Run("清单哈希不符时报错", func(t *testing.T) {
		man := &Manifest{Version: "1.0.0", ZipSHA256: strings.Repeat("0", 64)}
		err := VerifyArchive(path, nil, man, nil)
		if err == nil || !strings.Contains(err.Error(), "与哈希清单不符") {
			t.Errorf("应报哈希不符，实际：%v", err)
		}
	})

	t.Run("清单与发布信息摘要互相矛盾时报错", func(t *testing.T) {
		man := &Manifest{Version: "1.0.0", ZipSHA256: digest}
		art := &Artifact{Digest: "sha256:" + strings.Repeat("0", 64)}
		err := VerifyArchive(path, art, man, nil)
		if err == nil || !strings.Contains(err.Error(), "哈希清单与发布信息不一致") {
			t.Errorf("应报清单与发布信息不一致，实际：%v", err)
		}
	})

	t.Run("没有清单时用发布信息摘要", func(t *testing.T) {
		art := &Artifact{Digest: "sha256:" + digest}
		if err := VerifyArchive(path, art, nil, nil); err != nil {
			t.Errorf("摘要一致应通过，实际：%v", err)
		}
	})

	t.Run("没有摘要时用文件大小", func(t *testing.T) {
		// 没有摘要可依据时，大小通过后仍会回退到"确认是可读的 zip"，因此这里用真包。
		zipPath, zipSize := newTestZip(t, dir)

		ok := &Artifact{Size: zipSize}
		if err := VerifyArchive(zipPath, ok, nil, nil); err != nil {
			t.Errorf("大小一致且是合法 zip 时应通过，实际：%v", err)
		}

		bad := &Artifact{Size: zipSize + 1}
		err := VerifyArchive(zipPath, bad, nil, nil)
		if err == nil || !strings.Contains(err.Error(), "大小不符") {
			t.Errorf("应报大小不符，实际：%v", err)
		}
	})

	t.Run("什么依据都没有时至少确认是可读的 zip", func(t *testing.T) {
		err := VerifyArchive(path, nil, nil, nil)
		if err == nil || !strings.Contains(err.Error(), "安装包不可用") {
			t.Errorf("非 zip 应判为不可用，实际：%v", err)
		}
	})
}

// 清单里的摘要字段形如 "sha256:abc..."；取不出摘要时不应据此校验。
func TestSha256Hex(t *testing.T) {
	if got := sha256Hex("sha256:ABCDEF"); got != "abcdef" {
		t.Errorf("sha256Hex() = %q，期望小写化的摘要", got)
	}
	if got := sha256Hex("md5:abc"); got != "" {
		t.Errorf("非 sha256 摘要应返回空串，实际 %q", got)
	}
	if got := sha256Hex("abc"); got != "" {
		t.Errorf("格式不符应返回空串，实际 %q", got)
	}
}
