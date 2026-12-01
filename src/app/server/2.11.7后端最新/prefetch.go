package main

import (
	"log"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// ============================================================
// ★ v2.11.2 新增：图片缓存预取（prefetch）
//
// 目的：把"用户滚动/翻页时才一张张去源站拉"变成"列表一加载就在后台批量拉完"，
// 源站（含服务端自托管的 data/icons、data/previews）只在首次被请求一次，
// 之后 30 天内全部命中本地 icons/ previews/ 磁盘缓存。
//
// 设计要点：
//   1. 后台 goroutine 跑，接口立刻返回，不阻塞界面；
//   2. 并发 10，单图最多试 3 条候选、8 秒预算（比前台 12 秒更省）；
//   3. 命中已有缓存直接跳过（只 Stat，不读文件）；
//   4. 失败不写负缓存、不计入 host 熔断 —— 预取失败不能把前台请求误伤成占位图；
//   5. 全局单实例：同一时间只跑一个预取任务；
//   6. 失败累计 >50 张自动中止，避免源站整体挂掉时白跑几百张；
//   7. kind 由调用方给定（icons / previews），保证"所有图标都进 icons/"。
// ============================================================

const (
	prefetchWorkers        = 10
	prefetchMaxCandidates  = 3
	prefetchBudgetPerImage = 8 * time.Second
	prefetchAbortThreshold = 50
)

type prefetchItem struct {
	URL  string
	Kind string // "icons" / "previews"
}

type prefetchStat struct {
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	Total      int    `json:"total"`
	Hit        int    `json:"hit"`
	Fetched    int    `json:"fetched"`
	Failed     int    `json:"failed"`
	Running    bool   `json:"running"`
}

var (
	prefetchMu       sync.Mutex
	prefetchRunning  bool
	prefetchLastRun  time.Time
	prefetchLastStat prefetchStat
)

// collectIconItems 全部应用的图标（kind=icons，去重）
func collectIconItems() []prefetchItem {
	apps := GetAllApps(false)
	out := make([]prefetchItem, 0, len(apps))
	seen := make(map[string]bool, len(apps))
	for _, a := range apps {
		u := a.Icon
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, prefetchItem{URL: u, Kind: "icons"})
	}
	return out
}

// collectPreviewItems 全部应用的预览图/轮播图（kind=previews，去重）
func collectPreviewItems() []prefetchItem {
	apps := GetAllApps(false)
	out := []prefetchItem{}
	seen := map[string]bool{}
	for _, a := range apps {
		for _, u := range a.Screenshots {
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			out = append(out, prefetchItem{URL: u, Kind: "previews"})
		}
	}
	return out
}

// collectAppItems 单个应用的图标 + 全部预览图（详情页用）
func collectAppItems(id string) []prefetchItem {
	out := []prefetchItem{}
	if id == "" {
		return out
	}
	for _, a := range GetAllApps(false) {
		if a.ID != id {
			continue
		}
		if a.Icon != "" {
			out = append(out, prefetchItem{URL: a.Icon, Kind: "icons"})
		}
		for _, u := range a.Screenshots {
			if u != "" {
				out = append(out, prefetchItem{URL: u, Kind: "previews"})
			}
		}
		break
	}
	return out
}

// prefetchItems 并发预取一批图片到磁盘缓存
func prefetchItems(items []prefetchItem) prefetchStat {
	st := prefetchStat{
		StartedAt: time.Now().Format("2006-01-02 15:04:05"),
		Total:     len(items),
		Running:   true,
	}
	if len(items) == 0 {
		st.Running = false
		st.FinishedAt = time.Now().Format("2006-01-02 15:04:05")
		return st
	}

	var aborted int32
	var mu sync.Mutex
	jobs := make(chan prefetchItem, len(items))
	for _, it := range items {
		jobs <- it
	}
	close(jobs)

	var wg sync.WaitGroup
	for i := 0; i < prefetchWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				if atomic.LoadInt32(&aborted) == 1 {
					continue
				}

				key := canonicalImageKey(it.URL)
				// 该 host 正在熔断（源站整体挂了）就跳过，别硬刷
				if isHostCircuitOpen(extractHost(key)) {
					continue
				}

				p := diskCachePathFor(key, it.Kind)
				if diskCacheFresh(p) {
					mu.Lock()
					st.Hit++
					mu.Unlock()
					continue
				}

				body, _, _, ok := fetchImageWithBudget(it.URL, prefetchMaxCandidates, prefetchBudgetPerImage)
				if !ok || len(body) == 0 {
					mu.Lock()
					st.Failed++
					failed := st.Failed
					mu.Unlock()
					if failed >= prefetchAbortThreshold {
						if atomic.CompareAndSwapInt32(&aborted, 0, 1) {
							log.Printf("[prefetch] 失败累计 %d 张，终止本轮预取（源站可能不可达）", failed)
						}
					}
					continue
				}

				diskCachePut(p, body)
				mu.Lock()
				st.Fetched++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	st.Running = false
	st.FinishedAt = time.Now().Format("2006-01-02 15:04:05")
	return st
}

func runPrefetchAsync(scope, appID string, items []prefetchItem) {
	prefetchMu.Lock()
	prefetchRunning = true
	prefetchMu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[prefetch] panic: %v", r)
			}
			prefetchMu.Lock()
			prefetchRunning = false
			prefetchLastRun = time.Now()
			prefetchMu.Unlock()
		}()

		start := time.Now()
		st := prefetchItems(items)
		prefetchMu.Lock()
		prefetchLastStat = st
		prefetchMu.Unlock()

		tag := scope
		if appID != "" {
			tag += "(" + appID + ")"
		}
		log.Printf("[prefetch] %s 完成：共 %d 张，命中 %d，新拉 %d，失败 %d，耗时 %.1fs",
			tag, st.Total, st.Hit, st.Fetched, st.Failed, time.Since(start).Seconds())
	}()
}

// APIPrefetchCache 触发后台预取
// POST /api/cache/prefetch  body: {"scope":"icons"|"previews"|"all"|"app", "id":"应用ID"}
func APIPrefetchCache(c *gin.Context) {
	var req struct {
		Scope string `json:"scope"`
		ID    string `json:"id"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Scope == "" {
		req.Scope = "all"
	}

	prefetchMu.Lock()
	if prefetchRunning {
		stat := prefetchLastStat
		prefetchMu.Unlock()
		c.JSON(200, gin.H{"success": true, "message": "已有预取任务在进行中", "data": stat})
		return
	}
	prefetchMu.Unlock()

	var items []prefetchItem
	switch req.Scope {
	case "app":
		items = collectAppItems(req.ID)
	case "icons":
		items = collectIconItems()
	case "previews":
		items = collectPreviewItems()
	default: // all
		items = append(collectIconItems(), collectPreviewItems()...)
	}

	if len(items) == 0 {
		c.JSON(200, gin.H{"success": true, "message": "没有需要预取的图片", "data": gin.H{"total": 0}})
		return
	}

	runPrefetchAsync(req.Scope, req.ID, items)
	c.JSON(200, gin.H{
		"success": true,
		"message": "已开始后台预取 " + strconv.Itoa(len(items)) + " 张图片",
		"data":    gin.H{"total": len(items), "scope": req.Scope},
	})
}

// APIPrefetchStatus 查看预取状态（设置页显示用）
// GET /api/cache/prefetch
func APIPrefetchStatus(c *gin.Context) {
	prefetchMu.Lock()
	stat := prefetchLastStat
	running := prefetchRunning
	last := ""
	if !prefetchLastRun.IsZero() {
		last = prefetchLastRun.Format("2006-01-02 15:04:05")
	}
	prefetchMu.Unlock()

	stat.Running = running
	c.JSON(200, gin.H{
		"success": true,
		"data": gin.H{
			"running":   running,
			"last_run":  last,
			"last_stat": stat,
		},
	})
}
