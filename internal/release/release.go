// Package release 描述"一次发布"：它在各个源上的版本信息、可下载产物与哈希清单。
//
// 发布信息只描述远端有什么，不碰本地磁盘与界面；下载走 internal/download，
// 解压走 internal/archive。这样"从哪个源取什么"与"怎么落到本地"可以分别修改。
package release

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"kfupet-installer/internal/appinfo"
	"kfupet-installer/internal/progress"
)

// CheckTimeout 是查询整个流程允许的最长时间（覆盖所有更新源）。
const CheckTimeout = 30 * time.Second

// StageVerifying 是校验安装包的阶段。
// 安装与修复都要校验下载到的包，且把这一步列进各自的步骤清单，因此定在这里共用。
const StageVerifying progress.Stage = "正在校验安装包"

// Artifact 是发布版中的一个可下载产物（安装包等）。
type Artifact struct {
	Name        string // 附件名
	DownloadURL string // 下载直链
	Size        int64  // 字节数
	Digest      string // GitHub 提供的摘要，形如 "sha256:..."，可能为空
}

// Info 是一次发布的信息。
type Info struct {
	Version        string     // 远端版本号
	ReleasePageURL string     // 发布页地址
	ReleaseNotes   string     // 更新说明
	PublishedAt    time.Time  // 发布时间（UTC），未知时为零值
	Artifacts      []Artifact // 发布版中的可下载产物
	Mirrors        []Artifact // 其它源提供的同名产物，供下载失败时换源重试
}

// assetSuffix 返回当前平台安装包应有的文件名后缀，如 "-windows-amd64.zip"。
func assetSuffix() string {
	return fmt.Sprintf("-%s-%s.zip", runtime.GOOS, runtime.GOARCH)
}

// ArtifactFor 挑出当前平台对应的安装包。
// 必须按后缀匹配：GitHub 的 Release 除自上传附件外还会附带
// "Source code (zip)" 等源码包，用"第一个 zip"之类的宽泛规则会挑错。
func (r *Info) ArtifactFor() (*Artifact, error) {
	suffix := assetSuffix()
	for i := range r.Artifacts {
		if strings.HasSuffix(r.Artifacts[i].Name, suffix) {
			return &r.Artifacts[i], nil
		}
	}
	return nil, fmt.Errorf("发布版 %s 未提供当前平台（%s-%s）的安装包",
		r.Version, runtime.GOOS, runtime.GOARCH)
}

// Artifacts 返回当前平台安装包的全部候选直链：选定源在前，镜像源按源顺序追加。
// 下载层按这个顺序逐个尝试；与 ArtifactFor 的区别是它不会在第一个匹配处停下。
func (r *Info) ArtifactsFor() []Artifact {
	suffix := assetSuffix()
	var out []Artifact
	appendMatching := func(list []Artifact) {
		for i := range list {
			if strings.HasSuffix(list[i].Name, suffix) {
				out = append(out, list[i])
			}
		}
	}
	appendMatching(r.Artifacts)
	appendMatching(r.Mirrors)
	return out
}

// ManifestCandidates 返回哈希清单的候选直链：选定源在前，镜像源按源顺序追加。
func (r *Info) ManifestCandidates() []Artifact {
	return r.pickByName(appinfo.ManifestName)
}

// InstallerCandidates 返回发布版里本安装器的候选直链：选定源在前，镜像源按源顺序追加。
func (r *Info) InstallerCandidates(name string) []Artifact {
	if name == "" {
		name = appinfo.InstallerAssetName
	}
	return r.pickByName(name)
}

// pickByName 按附件名收齐候选直链，先选定源、后镜像源。
func (r *Info) pickByName(name string) []Artifact {
	var out []Artifact
	appendMatching := func(list []Artifact) {
		for i := range list {
			if list[i].Name == name {
				out = append(out, list[i])
			}
		}
	}
	appendMatching(r.Artifacts)
	appendMatching(r.Mirrors)
	return out
}
