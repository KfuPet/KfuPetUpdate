// Package download 负责把远端文件取到本地临时文件，并把字节进度报给界面。
//
// 三个更新源的直链质量差别很大（被阻断、被限流、握手慢），因此这里做三件事：
// 把连接类超时压短，让"地址不可用"快速暴露；对瞬时失败按次数重试；
// 有多个候选时先并发探测再按可达性排序，一个源彻底失败就换下一个。
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"kfupet-installer/internal/progress"
)

// overallTimeout 是单次下载客户端的整体超时。
// 与调用方的流程级超时（30 分钟）同值，这里只作兜底：流程级 context 会更早收场。
const overallTimeout = 30 * time.Minute

// 连接类超时：把"地址不可用"与"网速慢"区分开。
// 整体仍由 overallTimeout 兜底，因此这里只约束建连、握手与等待响应头，
// 给得比整体短得多——地址写错时几十秒内就能报错，而不是干等到整体超时。
const (
	dialTimeout           = 10 * time.Second
	tlsHandshakeTimeout   = 10 * time.Second
	responseHeaderTimeout = 20 * time.Second
)

// Client 是下载与探测共用的 HTTP 客户端。
// 关键点是把连接类超时压短：写错的地址若域名能解析、TCP 能连上却迟迟不回，
// 默认客户端会一直等到整体超时才失败；这里靠 ResponseHeaderTimeout 快速收场。
var Client = &http.Client{
	Timeout: overallTimeout,
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   dialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   tlsHandshakeTimeout,
		ResponseHeaderTimeout: responseHeaderTimeout,
		ExpectContinueTimeout: 1 * time.Second,
	},
}

// 重试策略。
const (
	// attempts 是单个地址最多尝试的次数。
	attempts = 3
	// retryDelay 是两次尝试之间的等待，给瞬时故障一点恢复时间。
	retryDelay = 2 * time.Second
	// probeTimeout 是单个候选直链的探测超时。探测只为尽快把连不上的源排到后面，
	// 所以给得比下载短得多；超时即视为不可达。
	probeTimeout = 5 * time.Second
)

// 进度汇报的触发粒度：达到字节数或时间其一即汇报，
// 保证高速下载不过度刷新界面、低速下载也能持续更新速度与百分比。
const (
	progressBytes    = 1 << 20
	progressInterval = 200 * time.Millisecond
)

// Request 描述一次下载：地址、完整性预期、临时文件后缀与所属阶段。
type Request struct {
	URL      string         // 下载地址
	Expected int64          // 预期字节数；>0 时校验下载完整性，0 表示未知
	Suffix   string         // 临时文件后缀（如 ".zip" / ".exe"）
	Label    string         // 出错文案里的产物名（如「安装包」「更新程序」）
	Stage    progress.Stage // 汇报进度时使用的阶段
}

// describe 返回产物名，未指定时按安装包称之。
func (r Request) describe() string {
	if r.Label != "" {
		return r.Label
	}
	return "安装包"
}

// First 按候选顺序逐个尝试，返回第一个成功落地的临时文件路径。
// candidates 是同一个产物的候选直链（选定源在前，镜像源在后）：
// 先探测把可达的提前，再按顺序下载，一个源彻底失败就换下一个。
func First(ctx context.Context, candidates []Request, report progress.Func) (string, error) {
	if len(candidates) == 0 {
		return "", errors.New("发布版中没有可用的下载地址")
	}

	var (
		fails   []string
		lastErr error
	)
	for _, req := range probeOrder(ctx, candidates) {
		path, err := withRetry(ctx, req, report)
		if err == nil {
			return path, nil
		}
		lastErr = err
		// ctx 已结束（取消或超时）时换源没有意义，直接返回。
		if ctx.Err() != nil {
			return "", err
		}
		fails = append(fails, fmt.Sprintf("%s：%v", HostOf(req.URL), err))
	}

	if len(fails) == 1 {
		// 只有一个候选，保持原有错误文案不变。
		return "", lastErr
	}
	return "", fmt.Errorf("所有下载地址均失败（%s）", strings.Join(fails, "；"))
}

// probeOrder 并发探测所有候选，返回按可达性重排后的列表：通过的在前，失败的在后。
// 并发是为了把总耗时封顶在单次 probeTimeout，而不是候选数 × probeTimeout。
// 一个都没通过时按原顺序返回——探测失败可能只是对方限流或探测超时，
// 不足以断定下载一定失败，因此探测只用来排序，不用来淘汰。
func probeOrder(ctx context.Context, candidates []Request) []Request {
	if len(candidates) < 2 {
		return candidates // 只有一个候选，探测没有意义
	}

	// 每个 goroutine 只写自己那一位，无需加锁。
	reachable := make([]bool, len(candidates))
	var wg sync.WaitGroup
	for i := range candidates {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reachable[i] = probe(ctx, candidates[i].URL)
		}()
	}
	wg.Wait()

	ordered := make([]Request, 0, len(candidates))
	for i := range candidates {
		if reachable[i] {
			ordered = append(ordered, candidates[i])
		}
	}
	for i := range candidates {
		if !reachable[i] {
			ordered = append(ordered, candidates[i])
		}
	}
	return ordered
}

// probe 用 1 字节的 Range GET 探测单个直链是否可达。
// 不用 HEAD：GitCode 的直链对 HEAD 一律返回 401（WAF 拦截该请求方法），
// 会把可达的镜像误判成不可达，探测就起不到排序作用。
// Range 的开销同样可以忽略：GitHub / GitCode 按 206 只回 1 字节；Gitee 忽略 Range 而回 200，
// 读满 1 字节就关闭连接中止传输，不会把整个安装包拖下来。
func probe(ctx context.Context, rawURL string) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "KfuPetUpdate-Updater")
	req.Header.Set("Range", "bytes=0-0")

	// 三个源的直链都会 302 到实际存储，需要跟随重定向，因此用下载客户端。
	resp, err := Client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return false
	}
	// 能读出 1 个字节即认为响应体可用；提前 EOF 也不影响"地址可达"这个结论。
	_, _ = io.ReadFull(resp.Body, make([]byte, 1))
	return true
}

// HostOf 取 URL 的主机名，用于在错误信息里指明是哪个源失败。
func HostOf(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		return u.Host
	}
	return rawURL
}

// withRetry 按重试策略下载一次请求，返回落地的临时文件路径。
// 连接被重置、握手超时这类瞬时失败很常见，因此最多尝试 attempts 次。
func withRetry(ctx context.Context, req Request, report progress.Func) (string, error) {
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		var path string
		if path, err = fetch(ctx, req, report); err == nil {
			return path, nil
		}
		// ctx 已结束（取消或超时）时再试没有意义，直接返回最后一次的失败原因。
		if ctx.Err() != nil {
			return "", err
		}
		if attempt < attempts && !sleepContext(ctx, retryDelay) {
			return "", err
		}
	}
	return "", err
}

// fetch 从指定地址下载一次，返回落地的临时文件路径。
func fetch(ctx context.Context, req Request, report progress.Func) (string, error) {
	if report != nil {
		// 每次尝试都从 0 重新汇报，重试时进度条会重走一遍。
		report(progress.Progress{Stage: req.Stage, Total: req.Expected})
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("User-Agent", "KfuPetUpdate-Updater")

	resp, err := Client.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("下载%s失败：%w", req.describe(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载%s失败：HTTP %d", req.describe(), resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = req.Expected
	}

	f, err := os.CreateTemp("", "KfuPetUpdate-*"+req.Suffix)
	if err != nil {
		return "", err
	}
	path := f.Name()

	if err := copyWithProgress(f, resp.Body, total, req, report); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// sleepContext 等待 d，返回 false 表示等待期间 ctx 已结束。
func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// copyWithProgress 把 src 完整写入 dst，并按字节数、速度回报进度。
// req.Expected 大于 0 时校验最终字节数，避免网络中断被当成下载完成。
func copyWithProgress(dst io.Writer, src io.Reader, total int64, req Request, report progress.Func) error {
	buf := make([]byte, 64*1024)
	var written, lastReported int64
	var speed float64
	lastReport := time.Now()

	for {
		n, readErr := src.Read(buf)
		if n > 0 {
			if _, err := dst.Write(buf[:n]); err != nil {
				return err
			}
			written += int64(n)

			now := time.Now()
			if report != nil && (written-lastReported >= progressBytes || now.Sub(lastReport) >= progressInterval) {
				// 用本次间隔内的平均速度做平滑，避免读数剧烈跳动。
				if elapsed := now.Sub(lastReport).Seconds(); elapsed > 0 {
					instant := float64(written-lastReported) / elapsed
					if speed == 0 {
						speed = instant
					} else {
						speed = 0.6*speed + 0.4*instant
					}
				}
				lastReported, lastReport = written, now
				report(progress.Progress{
					Stage: req.Stage, Done: written, Total: total, Speed: speed,
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}

	if report != nil {
		report(progress.Progress{
			Stage: req.Stage, Done: written, Total: total, Speed: speed,
		})
	}
	if req.Expected > 0 && written != req.Expected {
		return fmt.Errorf("下载不完整：预期 %d 字节，实际 %d 字节", req.Expected, written)
	}
	return nil
}
