package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// ============================================================
// ★ v2.11.1 新增：图片磁盘缓存
// 把应用的 ICON / 预览图 / 轮播图等通过 /api/proxy-image 拉取的图片
// 落盘缓存到 DataDir 下的 icons/、previews/、cache/ 三个目录，
// 有效期 30 天，过期后自动重新拉取并覆盖；每天定时清理过期文件。
// 目的：减少对源站的请求（降低被风控/限流的概率），提升界面图标加载速度。
// ============================================================

const (
	imageDiskCacheTTL    = 30 * 24 * time.Hour // 图标/预览图缓存 30 天
	appcenterDownloadDir = "/appcenter-downloads"
)

// cacheKindForURL 根据 URL 特征判断落盘到哪个缓存目录
// ★ v2.11.2 修复：原先按整条 URL 里是否含 "/icons/" 判断，FnDepot 这类源的图标是
// .../{app}/ICON.PNG、.../ICON_256.PNG，永远落不进 icons/，全堆到 cache/ 或者干脆判错。
// 现在改为只看"最后一段文件名"（去掉 ?query 和 #hash），并兼容官方源的 /icons/{id}.PNG。
func cacheKindForURL(rawURL string) string {
	clean := rawURL
	if i := strings.IndexAny(clean, "?#"); i != -1 {
		clean = clean[:i]
	}
	base := clean
	if i := strings.LastIndex(base, "/"); i != -1 {
		base = base[i+1:]
	}
	base = strings.ToLower(base)

	switch {
	case strings.Contains(base, "icon"), strings.Contains(base, "logo"), strings.Contains(base, "avatar"):
		return "icons"
	case strings.Contains(base, "preview"), strings.Contains(base, "screenshot"),
		strings.Contains(base, "banner"), strings.Contains(base, "carousel"),
		strings.Contains(base, "shot"), strings.Contains(base, "xuanchuan"):
		return "previews"
	}

	// 兜底：文件名看不出来时看目录名（服务端 data/icons、/previews/、/screenshot/ 这类
	// 目录里常是 1.png、2.jpg 这种纯数字名，只能靠目录判断）
	full := strings.ToLower(clean)
	switch {
	case strings.Contains(full, "/icons/"), strings.Contains(full, "/icon/"),
		strings.Contains(full, "/logo/"), strings.Contains(full, "/avatar/"):
		return "icons"
	case strings.Contains(full, "/previews/"), strings.Contains(full, "/preview/"),
		strings.Contains(full, "/screenshots/"), strings.Contains(full, "/screenshot/"),
		strings.Contains(full, "/banners/"), strings.Contains(full, "/banner/"),
		strings.Contains(full, "/carousel/"), strings.Contains(full, "/shots/"):
		return "previews"
	}
	return "cache"
}

func cacheDirForKind(kind string) string {
	if kind != "icons" && kind != "previews" && kind != "cache" {
		kind = "cache"
	}
	return filepath.Join(DataDir, kind)
}

func isAlphaNum(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return len(s) > 0
}

func extFromURLOrType(rawURL, contentType string) string {
	if idx := strings.LastIndex(rawURL, "."); idx != -1 {
		tail := rawURL[idx+1:]
		if q := strings.IndexAny(tail, "?#"); q != -1 {
			tail = tail[:q]
		}
		if len(tail) >= 2 && len(tail) <= 5 && isAlphaNum(tail) {
			return "." + strings.ToLower(tail)
		}
	}
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "png"):
		return ".png"
	case strings.Contains(ct, "jpeg"), strings.Contains(ct, "jpg"):
		return ".jpg"
	case strings.Contains(ct, "webp"):
		return ".webp"
	case strings.Contains(ct, "gif"):
		return ".gif"
	case strings.Contains(ct, "svg"):
		return ".svg"
	}
	return ""
}

// diskCachePath 计算某个图片 URL 的落盘路径
// ★ v2.11.2：URL 没有可识别扩展名时统一用 .img，保证"读"和"写"用的是同一个路径
// （原来读用无扩展名、写用 .png，导致无扩展名 URL 永远不命中缓存）
// normalizeKind 把前端传的 kind 参数（icon/preview/cover...）归一成目录名
func normalizeKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "icon", "icons", "logo", "avatar":
		return "icons"
	case "preview", "previews", "screenshot", "screenshots", "banner", "carousel", "cover":
		return "previews"
	case "cache", "other":
		return "cache"
	}
	return ""
}

// diskCachePathFor 计算落盘路径。
// kind 非空时**以调用方语义为准**（渲染图标就进 icons/，渲染预览图就进 previews/），
// 这样即使源里的文件名是 1.png、a1b2c3 这种看不出用途的，也能正确归类。
func diskCachePathFor(rawURL, kind string) string {
	k := normalizeKind(kind)
	if k == "" {
		k = cacheKindForURL(rawURL)
	}
	sum := sha256.Sum256([]byte(rawURL))
	name := hex.EncodeToString(sum[:16])
	if ext := extFromURLOrType(rawURL, ""); ext != "" {
		name += ext
	} else {
		name += ".img"
	}
	return filepath.Join(cacheDirForKind(k), name)
}

func diskCachePath(rawURL string) string {
	return diskCachePathFor(rawURL, "")
}

// diskCacheGet 命中返回内容；未命中或已过期返回 false（过期文件会被删除）
// diskCacheFresh 只做 Stat 判断缓存是否还在有效期内（预取时用，不读文件内容）
func diskCacheFresh(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if time.Since(info.ModTime()) > imageDiskCacheTTL {
		os.Remove(path)
		return false
	}
	return info.Size() > 0
}

func diskCacheGet(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	if time.Since(info.ModTime()) > imageDiskCacheTTL {
		os.Remove(path)
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// diskCachePut 原子写入落盘缓存
func diskCachePut(path string, body []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0644); err != nil {
		return
	}
	os.Rename(tmp, path)
}

// diskCacheCleanup 定时清理过期缓存文件
func diskCacheCleanup() {
	cutoff := time.Now().Add(-imageDiskCacheTTL)
	for _, kind := range []string{"icons", "previews", "cache"} {
		dir := cacheDirForKind(kind)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		removed := 0
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
				os.Remove(filepath.Join(dir, e.Name()))
				removed++
			}
		}
		if removed > 0 {
			log.Printf("[disk-cache] 清理 %s 过期缓存 %d 个", kind, removed)
		}
	}
}

// ============================================================
// ★ v2.11.1 新增：FPK 应用包(tpk)缓存
// 下载成功的 FPK 缓存到飞牛系统 /appcenter-downloads/{appname}-{version}-tpk/ 目录，
// 供设置-缓存管理中导出；目录不可写时回退到 DataDir/apps/。
// ============================================================

func fpkCacheDir(appID, version string) string {
	name := fmt.Sprintf("%s-%s-tpk", appID, version)
	if name == "-tpk" || strings.TrimSuffix(name, "-tpk") == "" {
		name = fmt.Sprintf("%s-%d-tpk", appID, time.Now().Unix())
	}
	dir := filepath.Join(appcenterDownloadDir, name)
	if err := os.MkdirAll(dir, 0755); err == nil {
		// 试写探针，确认可写
		probe := filepath.Join(dir, ".probe")
		if err := os.WriteFile(probe, []byte("ok"), 0644); err == nil {
			os.Remove(probe)
			return dir
		}
	}
	// 回退到应用数据目录
	fallback := filepath.Join(DataDir, "apps", name)
	os.MkdirAll(fallback, 0755)
	return fallback
}

func fpkCachePath(appID, version string) string {
	return filepath.Join(fpkCacheDir(appID, version), appID+".fpk")
}

// listTpkCacheDirs 枚举两处的 tpk 缓存目录（/appcenter-downloads 优先，DataDir/apps 兜底）
func listTpkCacheDirs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(dir string) {
		if dir == "" || seen[dir] {
			return
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			seen[dir] = true
			out = append(out, dir)
		}
	}
	if entries, err := os.ReadDir(appcenterDownloadDir); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasSuffix(e.Name(), "-tpk") {
				add(filepath.Join(appcenterDownloadDir, e.Name()))
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(DataDir, "apps")); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasSuffix(e.Name(), "-tpk") {
				add(filepath.Join(DataDir, "apps", e.Name()))
			}
		}
	}
	sort.Strings(out)
	return out
}

// ============================================================
// API: /api/volumes —— 已挂载的存储空间列表（供 API 安装时选择卷）
// ============================================================
func APIVolumes(c *gin.Context) {
	vols := getMountedVolumes()
	ids := []int{}
	for _, v := range vols {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	sort.Ints(ids)
	if len(ids) == 0 {
		// 找不到显式挂载点时，用 @appcenter 实际存在的卷推断
		if dv := getDefaultVolume(); dv != "" {
			if n, err := strconv.Atoi(dv); err == nil {
				ids = append(ids, n)
			}
		}
	}
	c.JSON(200, gin.H{
		"success":        true,
		"volumes":        ids,
		"default_volume": defaultVolumeID(ids),
	})
}

func defaultVolumeID(ids []int) int {
	if len(ids) == 0 {
		return 1
	}
	if dv := getDefaultVolume(); dv != "" {
		if n, err := strconv.Atoi(dv); err == nil {
			for _, id := range ids {
				if id == n {
					return n
				}
			}
		}
	}
	return ids[0]
}

// ============================================================
// API: /api/cache/stats —— 缓存统计
// ============================================================
func dirStats(dir string) (count int64, size int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			count++
			size += info.Size()
		}
	}
	return
}

func tpkStats() (count int64, size int64) {
	for _, dir := range listTpkCacheDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if info, err := e.Info(); err == nil {
				size += info.Size()
			}
		}
		count++
	}
	return
}

func APICacheStats(c *gin.Context) {
	iconCount, iconSize := dirStats(cacheDirForKind("icons"))
	prevCount, prevSize := dirStats(cacheDirForKind("previews"))
	otherCount, otherSize := dirStats(cacheDirForKind("cache"))
	tpkCount, tpkSize := tpkStats()
	c.JSON(200, gin.H{
		"success": true,
		"data": gin.H{
			"icons":    gin.H{"count": iconCount, "size": iconSize},
			"previews": gin.H{"count": prevCount, "size": prevSize},
			"cache":    gin.H{"count": otherCount, "size": otherSize},
			"tpk":      gin.H{"count": tpkCount, "size": tpkSize},
			"ttl_days": int(imageDiskCacheTTL.Hours() / 24),
		},
	})
}

// ============================================================
// API: /api/cache/clear —— 清空指定类型缓存
// body: {"type": "icons"|"previews"|"cache"|"tpk"|"all"}
// ============================================================
func APICacheClear(c *gin.Context) {
	var req struct {
		Type string `json:"type"`
	}
	_ = c.ShouldBindJSON(&req)
	typ := req.Type
	if typ == "" {
		typ = "all"
	}

	clearDir := func(kind string) int {
		dir := cacheDirForKind(kind)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return 0
		}
		n := 0
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if os.Remove(filepath.Join(dir, e.Name())) == nil {
				n++
			}
		}
		return n
	}

	// 同步清空内存图片缓存
	imageCacheMu.Lock()
	imageCache = map[string]imageCacheEntry{}
	imageCacheMu.Unlock()

	removed := 0
	switch typ {
	case "icons":
		removed = clearDir("icons")
	case "previews":
		removed = clearDir("previews")
	case "cache":
		removed = clearDir("cache")
	case "tpk":
		for _, dir := range listTpkCacheDirs() {
			if os.RemoveAll(dir) == nil {
				removed++
			}
		}
	case "all":
		removed += clearDir("icons")
		removed += clearDir("previews")
		removed += clearDir("cache")
		for _, dir := range listTpkCacheDirs() {
			if os.RemoveAll(dir) == nil {
				removed++
			}
		}
	default:
		c.JSON(400, gin.H{"success": false, "message": "未知的缓存类型"})
		return
	}

	log.Printf("[cache] 清理 %s 缓存完成: %d 项", typ, removed)
	c.JSON(200, gin.H{"success": true, "message": fmt.Sprintf("已清理 %d 项缓存", removed)})
}

// ============================================================
// API: /api/cache/export —— 导出应用缓存(tpk)
// ?app_id=xxx 指定应用则导出该应用的 fpk；否则打包导出全部
// ============================================================
func APICacheExport(c *gin.Context) {
	appID := strings.TrimSpace(c.Query("app_id"))
	dirs := listTpkCacheDirs()
	if appID != "" {
		var matched []string
		for _, dir := range dirs {
			if strings.HasPrefix(filepath.Base(dir), appID+"-") {
				matched = append(matched, dir)
			}
		}
		dirs = matched
	}

	// 只命中一个 fpk 文件时直接流式返回
	if len(dirs) == 1 {
		entries, _ := os.ReadDir(dirs[0])
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".fpk") {
				path := filepath.Join(dirs[0], e.Name())
				if data, err := os.ReadFile(path); err == nil {
					c.Header("Content-Disposition", "attachment; filename="+e.Name())
					c.Data(200, "application/octet-stream", data)
					return
				}
			}
		}
	}

	// 多个文件或目录级命中 → 打包 zip
	buf, err := zipTpkDirs(dirs)
	if err != nil {
		c.JSON(404, gin.H{"success": false, "message": "没有可导出的应用缓存"})
		return
	}
	filename := "fnsoft_tpk_export.zip"
	if appID != "" {
		filename = appID + "_fpk_cache.zip"
	}
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Data(200, "application/zip", buf)
}

func zipTpkDirs(dirs []string) ([]byte, error) {
	buf := &byteWriter{}
	w := zip.NewWriter(buf)
	added := 0
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		base := filepath.Base(dir)
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			f, err := w.Create(base + "/" + e.Name())
			if err != nil {
				continue
			}
			if _, err := f.Write(data); err != nil {
				continue
			}
			added++
		}
	}
	if added == 0 {
		return nil, fmt.Errorf("no cached files")
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.b, nil
}

type byteWriter struct{ b []byte }

func (w *byteWriter) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	return len(p), nil
}

var janitorOnce sync.Once

// startDiskCacheJanitor 启动定时清理（启动 1 分钟后先扫一次，之后每 6 小时一次）
func startDiskCacheJanitor() {
	janitorOnce.Do(func() {
		go func() {
			time.Sleep(time.Minute)
			diskCacheCleanup()
			ticker := time.NewTicker(6 * time.Hour)
			defer ticker.Stop()
			for range ticker.C {
				diskCacheCleanup()
			}
		}()
	})
}
