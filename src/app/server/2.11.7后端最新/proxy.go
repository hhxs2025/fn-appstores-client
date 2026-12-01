package main

import (
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type imageCacheEntry struct {
	contentType string
	body        []byte
	time        int64
}

var (
	imageCache   = map[string]imageCacheEntry{}
	imageCacheMu sync.RWMutex

	// ★ v2.11.2：失败负缓存，避免某张图挂了以后每次渲染都 4-5 条线路全试一遍
	imageFailCache = map[string]int64{}
	imageFailMu    sync.Mutex

	// ★ v2.11.2：按 host 熔断。整站图标都挂时（源站/加速线整体不可用），
	// 连续失败 15 次就直接给占位图 5 分钟，别把 260 个应用的图标全试一遍
	imageHostFail   = map[string]int64{}
	imageHostFailNu = map[string]int{}
	imageHostFailMu sync.Mutex
)

const (
	imageFailTTL     = 5 * time.Minute // 单张图失败后 5 分钟内直接给占位图
	hostFailTTL      = 5 * time.Minute // 整站熔断时长
	hostFailThresh   = 15              // 同 host 连续失败次数阈值
	imageTryTimeout  = 4 * time.Second // 单条线路超时
	imageTotalBudget = 12 * time.Second
	imagePlaceholder = `<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96" viewBox="0 0 96 96"><rect width="96" height="96" rx="20" fill="#9aa4b2" fill-opacity="0.14"/><rect x="28" y="30" width="40" height="30" rx="6" fill="none" stroke="#9aa4b2" stroke-opacity="0.55" stroke-width="3.5"/><circle cx="40" cy="41" r="3.5" fill="#9aa4b2" fill-opacity="0.55"/><path d="M30 56l10-10 8 8 6-5 12 12" fill="none" stroke="#9aa4b2" stroke-opacity="0.55" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`
)

var hostRe = regexp.MustCompile(`^https?://([^/:]+)`)

func extractHost(rawURL string) string {
	if m := hostRe.FindStringSubmatch(rawURL); len(m) > 1 {
		return m[1]
	}
	return ""
}

// 判断 URL 的 host 是否属于某个已配置的源
func isManagedHost(rawURL string) bool {
	h := extractHost(rawURL)
	if h == "" {
		return false
	}
	for _, s := range LoadSources() {
		if extractHost(s.URL) == h {
			return true
		}
	}
	return false
}

// http ↔ https 协议互换
func swapScheme(u string) string {
	if strings.HasPrefix(u, "https://") {
		return "http://" + strings.TrimPrefix(u, "https://")
	}
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

// ============================================================
// ★ v2.11.2 新增：图标/预览图"去加速 + 多线路回退"
//
// 现象：FnDepot 这类第三方源把加速前缀直接写死在 icon 字段里
// （https://gh-proxy.com/https://raw.githubusercontent.com/...），
// 一旦那一条加速线抽风返回 404，客户端就整片图标空白 —— 应用却还能正常装，
// 因为下载走的是源站下发的 download_urls，跟图标不是同一条线。
//
// 做法：把加速前缀剥掉拿到真实地址，再按"直连 → 自有加速池（按服务端测速顺序）
// → jsDelivr 镜像 → 原始地址"依次尝试，谁先成功就缓存谁。
// ============================================================

// accelPrefixRe 常见 GitHub 加速前缀（含 FnDepot 这类源里写死的那几个）
var accelPrefixRe = regexp.MustCompile(`(?i)^https?://(?:gh-proxy\.com|ghproxy\.com|gh-proxy\.net|gh-proxy\.top|ghfast\.top|ghproxy\.net|ghproxy\.cc|ghproxy\.cn|ghproxy\.cfd|gh\.llkk\.cc|github\.moeyy\.xyz|ghps\.cc|ghproxy\.homeboyc\.cn|gh\.jasonzeng\.dev|github\.store|mirror\.ghproxy\.com|hub\.gitmirror\.com|ghproxy\.link|gh-proxy\.org)/`)

// stripAccelPrefix 剥掉一层或多层加速前缀，得到真实地址
func stripAccelPrefix(u string) string {
	for i := 0; i < 3; i++ {
		m := accelPrefixRe.FindString(u)
		if m == "" {
			return u
		}
		rest := strings.TrimPrefix(u[len(m):], "/")
		// 某些加速器会把 https:// 写成 https:/ 或被转义
		if strings.HasPrefix(rest, "https:/") && !strings.HasPrefix(rest, "https://") {
			rest = strings.Replace(rest, "https:/", "https://", 1)
		} else if strings.HasPrefix(rest, "http:/") && !strings.HasPrefix(rest, "http://") {
			rest = strings.Replace(rest, "http:/", "http://", 1)
		}
		if !strings.HasPrefix(rest, "http://") && !strings.HasPrefix(rest, "https://") {
			rest = "https://" + rest
		}
		u = rest
	}
	return u
}

func isGitHubHost(u string) bool {
	h := strings.ToLower(extractHost(u))
	switch h {
	case "raw.githubusercontent.com", "github.com", "objects.githubusercontent.com",
		"codeload.github.com", "gist.githubusercontent.com", "gist.github.com":
		return true
	}
	return false
}

// ★ v2.11.2：图标有三种来源，必须分开处理，不能一把梭套 GitHub 加速器
//  1) 服务端 data/icons  ├─ http://源站/icons/{id}.PNG（源站自己托管，直连即可）
//  2) Gitee 仓库         ├─ https://gitee.com/{o}/{r}/raw/{branch}/ICON.PNG
//  3) GitHub 仓库        ├─ https://raw.githubusercontent.com/...（需要加速/镜像）
func isGiteeHost(u string) bool {
	h := strings.ToLower(extractHost(u))
	return h == "gitee.com" || h == "gitee.io" || strings.HasSuffix(h, ".gitee.com")
}

// giteeRawCandidates Gitee 的 blob 页面地址转 raw 直链，并补 raw 的原始域名写法
// gitee.com/{o}/{r}/blob/{ref}/{path} → gitee.com/{o}/{r}/raw/{ref}/{path}
func giteeRawCandidates(u string) []string {
	out := []string{}
	marker := "gitee.com/"
	idx := strings.Index(u, marker)
	if idx < 0 {
		return out
	}
	if strings.Contains(u, "/blob/") {
		out = append(out, strings.Replace(u, "/blob/", "/raw/", 1))
	}
	if strings.Contains(u, "/raw/") {
		// 有些源用 raw.gitee.com 写法，互相兜一层
		if strings.Contains(u, "//gitee.com/") {
			out = append(out, strings.Replace(u, "//gitee.com/", "//raw.gitee.com/", 1))
		} else if strings.Contains(u, "//raw.gitee.com/") {
			out = append(out, strings.Replace(u, "//raw.gitee.com/", "//gitee.com/", 1))
		}
	}
	return out
}

// refererFor 按目标站给 Referer（Gitee 对裸请求会 403，GitHub raw 不需要但无害）
func refererFor(u string) string {
	if isGiteeHost(u) {
		return "https://gitee.com/"
	}
	if isGitHubHost(u) {
		return "https://github.com/"
	}
	// 源站自托管资源：保留端口（http://ip:5660/icons/x.PNG）
	if pu, err := url.Parse(u); err == nil && pu.Scheme != "" && pu.Host != "" {
		return pu.Scheme + "://" + pu.Host + "/"
	}
	return ""
}

// canonicalImageKey 把"同一张图的不同写法"归一成同一个缓存 key
// 例：gh-proxy.com/https://raw.githubusercontent.com/a/b/ICON.PNG
//     与 raw.githubusercontent.com/a/b/ICON.PNG 共享一份磁盘缓存
func canonicalImageKey(u string) string {
	return stripAccelPrefix(strings.TrimSpace(u))
}

// isSelfURL 判断目标地址是不是本服务自己（避免 /api/proxy-image 请求自己形成环回）
func isSelfURL(c *gin.Context, target string) bool {
	h := extractHost(target)
	if h == "" {
		return false
	}
	reqHost := c.Request.Host
	if i := strings.LastIndex(reqHost, ":"); i > 0 && !strings.Contains(reqHost[i:], "]") {
		reqHost = reqHost[:i]
	}
	lh := strings.ToLower(h)
	if lh == "localhost" || lh == "127.0.0.1" || lh == "::1" {
		return true
	}
	return strings.ToLower(reqHost) != "" && lh == strings.ToLower(reqHost)
}

// jsdelivrURL 把 GitHub 地址映射成 jsDelivr CDN 地址（国内一般可直连）
func jsdelivrURL(u string) string {
	// raw.githubusercontent.com/{owner}/{repo}/{branch}/{path...}
	if strings.HasPrefix(u, "https://raw.githubusercontent.com/") || strings.HasPrefix(u, "http://raw.githubusercontent.com/") {
		rest := u[strings.Index(u, "raw.githubusercontent.com/")+len("raw.githubusercontent.com/"):]
		parts := strings.SplitN(rest, "/", 4)
		if len(parts) == 4 && parts[0] != "" && parts[1] != "" && parts[2] != "" {
			return "https://cdn.jsdelivr.net/gh/" + parts[0] + "/" + parts[1] + "@" + parts[2] + "/" + parts[3]
		}
	}
	// github.com/{owner}/{repo}/raw/{branch}/{path...}
	if strings.Contains(u, "github.com/") && strings.Contains(u, "/raw/") {
		idx := strings.Index(u, "github.com/") + len("github.com/")
		rest := u[idx:]
		parts := strings.SplitN(rest, "/", 5)
		if len(parts) == 5 && parts[3] == "raw" && parts[4] != "" {
			return "https://cdn.jsdelivr.net/gh/" + parts[0] + "/" + parts[1] + "@" + parts[2] + "/" + parts[4]
		}
	}
	return ""
}

// imageCandidates 生成按优先级排序的候选地址
func imageCandidates(raw string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}

	canonical := stripAccelPrefix(raw)
	// 1) 直连真实地址（服务端 data/icons、源站自托管、Gitee raw 都走这一条，最快）
	add(canonical)

	// 2) GitHub 资源：按加速池顺序套前缀（顺序 = 服务端下发的测速排序）
	if isGitHubHost(canonical) {
		prefixes := getAccelPrefixes()
		limit := 4
		if len(prefixes) < limit {
			limit = len(prefixes)
		}
		for i := 0; i < limit; i++ {
			p := strings.TrimSuffix(strings.TrimSpace(prefixes[i]), "/")
			if !strings.HasPrefix(p, "http://") && !strings.HasPrefix(p, "https://") {
				continue
			}
			add(p + "/" + canonical)
		}
		// 3) jsDelivr 镜像
		if jd := jsdelivrURL(canonical); jd != "" {
			add(jd)
		}
	}

	// 2'. Gitee 资源：blob→raw、gitee.com↔raw.gitee.com 互相兜一层
	//     （Gitee 没有可用的公共加速器，别套 GitHub 前缀，套了必 404）
	if isGiteeHost(canonical) {
		for _, g := range giteeRawCandidates(canonical) {
			add(g)
		}
	}

	// 2''. 其他自建/第三方托管（GitCode、自建 Gitea/Forgejo 等）：
	//      源里若写的是 /blob/ 的网页链接，至少再兜一条 /raw/ 的文件直链。
	//      （只加一条候选，不套任何加速前缀，避免拖长失败耗时）
	if !isGitHubHost(canonical) && !isGiteeHost(canonical) && strings.Contains(canonical, "/blob/") {
		add(strings.Replace(canonical, "/blob/", "/raw/", 1))
	}

	// 4) 最后再试原始地址（源里写死的那条加速线，万一它比直连好）
	add(raw)
	return out
}

func isRecentImageFailure(key string) bool {
	imageFailMu.Lock()
	defer imageFailMu.Unlock()
	t, ok := imageFailCache[key]
	if !ok {
		return false
	}
	if time.Since(time.Unix(t, 0)) > imageFailTTL {
		delete(imageFailCache, key)
		return false
	}
	return true
}

func markImageFailure(key string) {
	imageFailMu.Lock()
	imageFailCache[key] = time.Now().Unix()
	imageFailMu.Unlock()

	// host 级计数：短时间内同一个 host 大面积失败 → 熔断
	h := extractHost(key)
	if h == "" {
		return
	}
	imageHostFailMu.Lock()
	defer imageHostFailMu.Unlock()
	imageHostFailNu[h]++
	if imageHostFailNu[h] >= hostFailThresh {
		if _, tripped := imageHostFail[h]; !tripped {
			log.Printf("[proxy] %s 连续失败 %d 次，熔断 %v", h, imageHostFailNu[h], hostFailTTL)
		}
		imageHostFail[h] = time.Now().Add(hostFailTTL).Unix()
		imageHostFailNu[h] = 0
	}
}

func isHostCircuitOpen(host string) bool {
	if host == "" {
		return false
	}
	imageHostFailMu.Lock()
	defer imageHostFailMu.Unlock()
	until, ok := imageHostFail[host]
	if !ok {
		return false
	}
	if time.Now().Unix() > until {
		delete(imageHostFail, host)
		delete(imageHostFailNu, host)
		return false
	}
	return true
}

func looksLikeHTML(b []byte) bool {
	n := len(b)
	if n > 64 {
		n = 64
	}
	head := strings.ToLower(strings.TrimSpace(string(b[:n])))
	return strings.HasPrefix(head, "<!doctype") || strings.HasPrefix(head, "<html") ||
		strings.HasPrefix(head, "<?xml") && strings.Contains(head, "<html")
}

// init 内存图片缓存定时清理，防止前端刷图把客户端内存撑爆
func init() {
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		for range ticker.C {
			now := time.Now().Unix()
			imageCacheMu.Lock()
			for k, v := range imageCache {
				if now-v.time > 600 {
					delete(imageCache, k)
				}
			}
			imageCacheMu.Unlock()

			imageFailMu.Lock()
			for k, t := range imageFailCache {
				if now-t > int64(imageFailTTL.Seconds()) {
					delete(imageFailCache, k)
				}
			}
			imageFailMu.Unlock()
		}
	}()
}

// fetchImageWithFallback 依次尝试候选地址，返回第一个可用的图片
func fetchImageWithFallback(raw string) ([]byte, string, string, bool) {
	return fetchImageWithBudget(raw, 0, imageTotalBudget)
}

// fetchImageWithBudget maxCands > 0 时只试前 maxCands 条候选（后台预取用，省时间）
func fetchImageWithBudget(raw string, maxCands int, budget time.Duration) ([]byte, string, string, bool) {
	cands := imageCandidates(raw)
	if maxCands > 0 && len(cands) > maxCands {
		cands = cands[:maxCands]
	}
	deadline := time.Now().Add(budget)

	for _, cand := range cands {
		if time.Now().After(deadline) {
			break
		}
		client := &http.Client{Timeout: imageTryTimeout}
		req, err := http.NewRequest("GET", cand, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", browserUA)
		req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8")
		if ref := refererFor(cand); ref != "" {
			req.Header.Set("Referer", ref)
		}

		resp, err := client.Do(req)
		if err != nil {
			log.Printf("[proxy] 线路失败(%v): %s", err, cand)
			continue
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			log.Printf("[proxy] 线路 HTTP %d: %s", resp.StatusCode, cand)
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, ImageMaxSize+1))
		ct := resp.Header.Get("Content-Type")
		resp.Body.Close()
		if rerr != nil || len(body) == 0 || len(body) > ImageMaxSize {
			continue
		}
		// 加速器经常把上游 404 包成一张 HTML 错误页返回 200，必须挡掉
		if looksLikeHTML(body) {
			log.Printf("[proxy] 线路返回 HTML 错误页，丢弃: %s", cand)
			continue
		}
		if ct == "" || !strings.HasPrefix(strings.ToLower(ct), "image/") {
			ct = http.DetectContentType(body)
			if !strings.HasPrefix(strings.ToLower(ct), "image/") {
				continue
			}
		}
		return body, ct, cand, true
	}
	return nil, "", "", false
}

func servePlaceholder(c *gin.Context) {
	// 60 秒内不再回源，但也不至于把占位图强缓存 30 天
	c.Header("Cache-Control", "public, max-age=60")
	c.Header("Pragma", "")
	c.Header("Expires", "")
	c.Header("X-Image-Fallback", "1")
	c.Data(200, "image/svg+xml; charset=utf-8", []byte(imagePlaceholder))
}

func APIProxyImage(c *gin.Context) {
	rawURL := c.Query("url")
	if rawURL == "" {
		servePlaceholder(c)
		return
	}
	imgURL, err := url.QueryUnescape(rawURL)
	if err != nil || imgURL == "" {
		servePlaceholder(c)
		return
	}
	// ★ v2.11.2：缓存 key 用"剥掉加速前缀后的真实地址"，
	// 同一张图无论源里写成 gh-proxy.com/https://raw... 还是裸 raw...，都只存一份
	key := canonicalImageKey(imgURL)
	// kind 由调用方语义决定（icon → icons/，preview → previews/），
	// 这样服务端自托管的 1.png、a1b2c3 这类文件名也能落到正确目录
	kind := normalizeKind(c.Query("kind"))
	diskPath := diskCachePathFor(key, kind)

	// 目标就是本服务自己（源里给的图标恰好是客户端地址）时不能走 HTTP 回环：
	// 先查本地磁盘缓存，命中直接返回（缓存优先），没命中才 302 让浏览器自己去
	if isSelfURL(c, imgURL) {
		if data, ok := diskCacheGet(diskPath); ok {
			ct := contentTypeFromPath(diskPath)
			if strings.HasSuffix(strings.ToLower(diskPath), ".img") || ct == "" {
				ct = http.DetectContentType(data)
			}
			setImageCacheHeaders(c, int(imageDiskCacheTTL.Seconds()))
			c.Data(200, ct, data)
			return
		}
		c.Redirect(http.StatusFound, imgURL)
		return
	}

	// 一级缓存：内存
	now := time.Now().Unix()
	imageCacheMu.RLock()
	if entry, ok := imageCache[key]; ok && now-entry.time < ImageCacheTTL {
		imageCacheMu.RUnlock()
		setImageCacheHeaders(c, int(imageDiskCacheTTL.Seconds()))
		c.Data(200, entry.contentType, entry.body)
		return
	}
	imageCacheMu.RUnlock()

	// 二级缓存：磁盘（icons/ previews/ cache/，30 天有效期）
	if data, ok := diskCacheGet(diskPath); ok {
		ct := contentTypeFromPath(diskPath)
		if strings.HasSuffix(strings.ToLower(diskPath), ".img") || ct == "" {
			ct = http.DetectContentType(data)
		}
		imageCacheMu.Lock()
		imageCache[key] = imageCacheEntry{ct, data, now}
		imageCacheMu.Unlock()
		setImageCacheHeaders(c, int(imageDiskCacheTTL.Seconds()))
		c.Data(200, ct, data)
		return
	}

	// 负缓存 / host 熔断：5 分钟内直接给占位图，别再打源站
	if isRecentImageFailure(key) || isHostCircuitOpen(extractHost(key)) {
		servePlaceholder(c)
		return
	}

	body, ct, via, ok := fetchImageWithFallback(imgURL)
	if !ok {
		log.Printf("[proxy] 全部线路失败，返回占位图: %s", imgURL)
		markImageFailure(key)
		servePlaceholder(c)
		return
	}

	// 成功一次就把该 host 的失败计数清零
	imageHostFailMu.Lock()
	delete(imageHostFailNu, extractHost(key))
	imageHostFailMu.Unlock()

	// 落盘缓存（30 天自动过期 + 每日定时清理）
	diskCachePut(diskPath, body)

	imageCacheMu.Lock()
	imageCache[key] = imageCacheEntry{ct, body, now}
	imageCacheMu.Unlock()

	if strings.Contains(via, "jsdelivr") || stripAccelPrefix(imgURL) != via {
		log.Printf("[proxy] %s 通过备用线路取回: %s", extractHost(imgURL), via)
	}

	setImageCacheHeaders(c, int(imageDiskCacheTTL.Seconds()))
	c.Data(200, ct, body)
}

// setImageCacheHeaders 覆盖全局 no-cache 中间件设置的响应头，
// 给图片类响应加上浏览器强缓存（默认 30 天，与落盘缓存 TTL 一致）。
func setImageCacheHeaders(c *gin.Context, maxAge int) {
	if maxAge <= 0 {
		maxAge = int(imageDiskCacheTTL.Seconds())
	}
	c.Header("Cache-Control", "public, max-age="+strconv.Itoa(maxAge)+", immutable")
	c.Header("Pragma", "")
	c.Header("Expires", "")
}

func contentTypeFromPath(path string) string {
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	case strings.HasSuffix(lower, ".gif"):
		return "image/gif"
	case strings.HasSuffix(lower, ".svg"):
		return "image/svg+xml"
	}
	return ""
}
