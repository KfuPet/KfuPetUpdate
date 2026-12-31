package release

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"kfupet-installer/internal/version"
	"kfupet-installer/internal/winapi"
)

// 目标仓库：https://github.com/KfuPet/KfuPet
const (
	githubOwner = "KfuPet"
	githubRepo  = "KfuPet"
)

// 国内镜像仓库：https://gitcode.com/Lrht/KfuPet
// 该仓库只同步发行版附件（不含源码），系统地区为国内时是首选源（见 preferredSources）。
const (
	gitcodeOwner = "Lrht"
	gitcodeRepo  = "KfuPet"
)

// 紧急备用镜像仓库：https://gitee.com/lrht/kfu-pet
// 同样只同步发行版附件；国内排在 GitCode 之后，国外排在最末尾。
const (
	giteeOwner = "lrht"
	giteeRepo  = "kfu-pet"
)

// githubTimeout 是 GitHub 源的超时，收得比国内镜像（GitCode / Gitee）紧：
// 国内直连 GitHub 常被阻断，干等下去只会拖慢回退速度。代价是 GitHub 可达但慢于这个值时
// 会被判为失败，它的版本也随之退出比较（见 Check 的"取最新版本"）——镜像若落后于主源，
// 用户会被告知"已是最新"。
const githubTimeout = 3 * time.Second

// Source 更新源接口：获取远端最新发布信息。
type Source interface {
	FetchLatest(ctx context.Context) (*Info, error)
}

// githubSource 从 GitHub Releases 获取最新版本信息。
type githubSource struct {
	client *http.Client
}

func newGithubSource() *githubSource {
	return &githubSource{
		client: &http.Client{Timeout: githubTimeout},
	}
}

func (s *githubSource) FetchLatest(ctx context.Context) (*Info, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest",
		githubOwner, githubRepo)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	// GitHub API 要求携带 User-Agent，否则返回 403
	req.Header.Set("User-Agent", "KfuPetUpdate-Updater")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API 返回状态码 %d", resp.StatusCode)
	}

	var data struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		Body        string `json:"body"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	if data.TagName == "" {
		return nil, fmt.Errorf("GitHub 响应中缺少 tag_name")
	}

	rel := &Info{
		Version:        data.TagName,
		ReleasePageURL: data.HTMLURL,
		ReleaseNotes:   data.Body,
	}
	if t, err := time.Parse(time.RFC3339, data.PublishedAt); err == nil {
		rel.PublishedAt = t
	}
	for _, a := range data.Assets {
		if a.Name == "" || a.BrowserDownloadURL == "" {
			continue
		}
		rel.Artifacts = append(rel.Artifacts, Artifact{
			Name:        a.Name,
			DownloadURL: a.BrowserDownloadURL,
			Size:        a.Size,
			Digest:      a.Digest,
		})
	}
	return rel, nil
}

// gitcodeSource 从 GitCode Releases 获取最新版本信息。
// GitCode 的 v5 接口读取公开仓库无需鉴权，字段与 GitHub 大体一致，
// 差异有三处：发布页地址需自行拼接、发布时间字段是 created_at、
// 附件不提供 size 与 digest（下载侧对两者为 0/空都有兜底）。
type gitcodeSource struct {
	client *http.Client
}

func newGitcodeSource() *gitcodeSource {
	return &gitcodeSource{
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

func (s *gitcodeSource) FetchLatest(ctx context.Context) (*Info, error) {
	apiURL := fmt.Sprintf("https://api.gitcode.com/api/v5/repos/%s/%s/releases/latest",
		gitcodeOwner, gitcodeRepo)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "KfuPetUpdate-Updater")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitCode API 返回状态码 %d", resp.StatusCode)
	}

	var data struct {
		TagName   string `json:"tag_name"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		Assets    []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	if data.TagName == "" {
		return nil, fmt.Errorf("GitCode 响应中缺少 tag_name")
	}

	rel := &Info{
		Version: data.TagName,
		// GitCode 的发布版对象不含 html_url，按 tag 拼发布页地址。
		ReleasePageURL: fmt.Sprintf("https://gitcode.com/%s/%s/releases/%s",
			gitcodeOwner, gitcodeRepo, data.TagName),
		ReleaseNotes: data.Body,
	}
	if t, err := time.Parse(time.RFC3339, data.CreatedAt); err == nil {
		rel.PublishedAt = t
	}
	// 响应里还混着 GitCode 自动附带的源码包（v0.1.3.zip / .tar.gz 等），
	// 与 GitHub 的 "Source code" 一样不提供安装包后缀，按后缀挑选时自然落选。
	for _, a := range data.Assets {
		if a.Name == "" || a.BrowserDownloadURL == "" {
			continue
		}
		rel.Artifacts = append(rel.Artifacts, Artifact{
			Name:        a.Name,
			DownloadURL: a.BrowserDownloadURL,
		})
	}
	return rel, nil
}

// giteeSource 从 Gitee Releases 获取最新版本信息（最低优先级的紧急备用源）。
// Gitee 的 v5 接口读取公开仓库无需鉴权，字段与 GitHub 大体一致，
// 差异同样是三处：发布页地址需自行拼接、发布时间字段是 created_at、
// 附件不提供 size 与 digest（下载侧对两者为 0/空都有兜底）。
type giteeSource struct {
	client *http.Client
}

func newGiteeSource() *giteeSource {
	return &giteeSource{
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

func (s *giteeSource) FetchLatest(ctx context.Context) (*Info, error) {
	apiURL := fmt.Sprintf("https://gitee.com/api/v5/repos/%s/%s/releases/latest",
		giteeOwner, giteeRepo)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "KfuPetUpdate-Updater")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Gitee API 返回状态码 %d", resp.StatusCode)
	}

	var data struct {
		TagName   string `json:"tag_name"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		Assets    []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	if data.TagName == "" {
		return nil, fmt.Errorf("Gitee 响应中缺少 tag_name")
	}

	rel := &Info{
		Version: data.TagName,
		// Gitee 的发布版对象不含 html_url，按 tag 拼发布页地址。
		ReleasePageURL: fmt.Sprintf("https://gitee.com/%s/%s/releases/tag/%s",
			giteeOwner, giteeRepo, data.TagName),
		ReleaseNotes: data.Body,
	}
	if t, err := time.Parse(time.RFC3339, data.CreatedAt); err == nil {
		rel.PublishedAt = t
	}
	for _, a := range data.Assets {
		if a.Name == "" || a.BrowserDownloadURL == "" {
			continue
		}
		rel.Artifacts = append(rel.Artifacts, Artifact{
			Name:        a.Name,
			DownloadURL: a.BrowserDownloadURL,
		})
	}
	return rel, nil
}

// namedSource 是带名称的更新源，失败时用于输出可读的错误信息。
type namedSource struct {
	name   string
	source Source
}

// Checker 依次尝试多个更新源：顺序随当前地区而定（见 preferredSources）。
type Checker struct {
	sources []namedSource
}

// NewChecker 按当前地区确定源的优先顺序，创建一个更新检查器。
func NewChecker() *Checker {
	return &Checker{sources: preferredSources()}
}

// preferredSources 按当前地区给出更新源的优先顺序。
// 国内直连 GitHub 常被阻断或龟速，因此系统地区为中国大陆/香港/澳门时把 GitCode
// 排在最前（Gitee 次之、GitHub 兜底）；其余地区维持原样：GitHub 优先、国内镜像依次兜底。
// 顺序只决定"谁是选定源"（报谁的版本、下载候选谁排前面），三个源始终并发查询，
// 排在后面的源只是退居镜像位，不会因此不查，换序也就不额外花时间。
func preferredSources() []namedSource {
	github := namedSource{name: "GitHub", source: newGithubSource()}
	gitcode := namedSource{name: "GitCode", source: newGitcodeSource()}
	gitee := namedSource{name: "Gitee", source: newGiteeSource()}
	if winapi.IsChinaRegion() {
		return []namedSource{gitcode, gitee, github}
	}
	return []namedSource{github, gitcode, gitee}
}

// Check 并发查询全部更新源，返回以最新版本为准的发布信息。
// 并发只为省掉串行等待：选定源由 sources 的顺序决定，与谁先返回无关。
// 选定源取"最新版本内优先级最高的源"，其余源的同名产物收进 Mirrors，
// 供下载层在某个源连不上时换源。
func (c *Checker) Check(ctx context.Context) (*Info, error) {
	// 每个 goroutine 只写自己那一位，无需加锁。
	type sourceResult struct {
		rel *Info
		err error
	}
	results := make([]sourceResult, len(c.sources))
	var wg sync.WaitGroup
	for i := range c.sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i].rel, results[i].err = c.sources[i].source.FetchLatest(ctx)
		}()
	}
	wg.Wait()

	// 先在查询成功的源里比出最新版本号；一个都没成功时为空串。
	// 不能直接拿第一个成功的源当选定源：国内模式下排在最前的是国内镜像，
	// 镜像若还没同步到主源刚发布的版本，只认它就会把新版本误报成"已是最新"。
	newest := ""
	for i := range c.sources {
		if results[i].err != nil || results[i].rel == nil {
			continue
		}
		if newest == "" || version.Compare(results[i].rel.Version, newest) > 0 {
			newest = results[i].rel.Version
		}
	}

	// 按源优先级归集结果，而不是按返回先后。
	var (
		primary *Info
		mirrors []Artifact
		fails   []string
	)
	for i, ns := range c.sources {
		if results[i].err != nil {
			fails = append(fails, fmt.Sprintf("%s源：%v", ns.name, results[i].err))
			continue
		}
		rel := results[i].rel
		if rel == nil {
			continue // 该源暂无数据，跳过
		}
		if version.Compare(rel.Version, newest) != 0 {
			continue // 落后于最新版本的源直接丢弃：照用它的直链会下到与所报版本不符的包
		}
		if primary == nil {
			primary = rel // 最新版本内优先级最高的源就是选定源
			continue
		}
		mirrors = append(mirrors, rel.Artifacts...)
	}

	if primary == nil {
		switch len(fails) {
		case 0:
			return nil, fmt.Errorf("暂无可用更新源")
		case 1:
			// 只有一个源报错，直接透出它的失败原因（默认即网络类错误），不额外包裹文字。
			return nil, fmt.Errorf("%s", fails[0])
		default:
			return nil, fmt.Errorf("所有更新源均不可用（%s）", strings.Join(fails, "；"))
		}
	}
	primary.Mirrors = mirrors
	return primary, nil
}
