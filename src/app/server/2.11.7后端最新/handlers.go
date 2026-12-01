package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

func getGatewayUID(c *gin.Context) string { return strings.TrimSpace(c.GetHeader("X-Trim-Userid")) }
func getGatewayIsAdmin(c *gin.Context) bool {
	return strings.EqualFold(c.GetHeader("X-Trim-Isadmin"), "true")
}
func getGatewayUsername(c *gin.Context) string {
	return strings.TrimSpace(c.GetHeader("X-Trim-Username"))
}

func APINotice(c *gin.Context) {
	for _, s := range GetEnabledSources() {
		url := trimSlash(s.URL)
		if url == "" {
			continue
		}
		client := &http.Client{Timeout: 3 * time.Second}
		req, err := http.NewRequest("GET", url+"/api/notice", nil)
		if err != nil {
			continue
		}
		req.Header.Set("X-Client-ID", ClientID)
		req.Header.Set("X-Device-Type", "fnos")
		req.Header.Set("X-App-Version", Version)

		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := readAllClose(resp)
		if resp.StatusCode != 200 {
			continue
		}
		var data map[string]interface{}
		if json.Unmarshal(body, &data) == nil {
			if enabled, _ := data["enabled"].(bool); enabled {
				c.JSON(200, data)
				return
			}
		}
	}
	c.JSON(200, gin.H{"enabled": false})
}

func APIPushPending(c *gin.Context) {
	clientID := c.GetHeader("X-Client-ID")
	if clientID == "" {
		clientID = ClientID
	}
	version := c.GetHeader("X-App-Version")
	if version == "" {
		version = Version
	}
	deviceType := c.GetHeader("X-Device-Type")
	if deviceType == "" {
		deviceType = "fnos"
	}

	var allMessages []map[string]interface{}

	for _, s := range GetEnabledSources() {
		url := trimSlash(s.URL)
		if url == "" {
			continue
		}
		client := &http.Client{Timeout: 3 * time.Second}
		req, err := http.NewRequest("GET", url+"/api/push/pending", nil)
		if err != nil {
			continue
		}
		req.Header.Set("X-Client-ID", clientID)
		req.Header.Set("X-Device-Type", deviceType)
		req.Header.Set("X-App-Version", version)

		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := readAllClose(resp)
		if resp.StatusCode != 200 {
			continue
		}

		var wrapper struct {
			Success bool                     `json:"success"`
			Data    []map[string]interface{} `json:"data"`
		}
		if json.Unmarshal(body, &wrapper) == nil && wrapper.Success {
			allMessages = append(allMessages, wrapper.Data...)
		}
	}
	c.JSON(200, gin.H{"success": true, "data": allMessages})
}

func APICheckUpdate(c *gin.Context) {
	current := Version
	officialURL := ""
	for _, s := range LoadSources() {
		if s.ID == "official" {
			officialURL = s.URL
			break
		}
	}
	if officialURL == "" {
		c.JSON(200, gin.H{"success": true, "has_update": false, "version": current})
		return
	}
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest("GET", trimSlash(officialURL)+"/api/apps", nil)
	if err != nil {
		c.JSON(200, gin.H{"success": true, "has_update": false, "version": current})
		return
	}
	req.Header.Set("X-Client-ID", ClientID)
	req.Header.Set("X-Device-Type", "fnos")
	req.Header.Set("X-App-Version", Version)
	req.Header.Set("User-Agent", browserUA)

	resp, err := client.Do(req)
	if err != nil {
		c.JSON(200, gin.H{"success": true, "has_update": false, "version": current})
		return
	}
	defer resp.Body.Close()
	body, _ := readAllClose(resp)

	var wrapper struct {
		Success bool  `json:"success"`
		Data    []App `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapper); err != nil || !wrapper.Success {
		c.JSON(200, gin.H{"success": true, "has_update": false, "version": current})
		return
	}

	for _, app := range wrapper.Data {
		if app.ID == "fn-appstores-client" {
			if CompareVersions(app.Version, current) > 0 && app.DownloadURL != "" {
				c.JSON(200, gin.H{
					"success": true, "has_update": true, "version": app.Version,
					"download_url": app.DownloadURL, "release_notes": "更新到 v" + app.Version,
				})
				return
			}
			break
		}
	}
	c.JSON(200, gin.H{"success": true, "has_update": false, "version": current})
}

// parseLogTimeParam 解析预览接口的时段参数，兼容多种写法：
//
//	RFC3339(2026-11-20T10:00:00+08:00)、日期时间(2026-11-20 10:00:00)、
//	纯日期(2026-11-20，from 取当天 00:00，to 取当天 23:59:59)。
func parseLogTimeParam(s string, isTo bool) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04", // datetime-local 控件直接提交的值
		"2006-01-02 15:04:05",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, true
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		if isTo {
			return t.Add(24*time.Hour - time.Nanosecond), true
		}
		return t, true
	}
	return time.Time{}, false
}

// APILogs 日志预览：支持 from/to 时段过滤（仅用于预览），
// 默认返回最近 500 行；导出接口 APILogsExport 始终导出全部日志，不受时段影响。
func APILogs(c *gin.Context) {
	logs := getSanitizedLogs()
	from, hasFrom := parseLogTimeParam(c.Query("from"), false)
	to, hasTo := parseLogTimeParam(c.Query("to"), true)
	if hasFrom || hasTo {
		logs = filterLogsByTime(logs, from, to)
	}
	matched := len(logs)
	if matched > 500 {
		logs = logs[matched-500:]
	}
	c.JSON(200, gin.H{"success": true, "data": logs, "total_matched": matched})
}

func APILogsExport(c *gin.Context) {
	path := getLogFile()
	data, err := os.ReadFile(path)
	if err != nil {
		c.JSON(404, gin.H{"success": false, "message": "日志文件不存在"})
		return
	}
	filename := "fnsoft_log_" + time.Now().Format("20060102_150405") + ".txt"
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Data(200, "text/plain; charset=utf-8", []byte(sanitizeLog(string(data))))
}

type DownloadTask struct {
	Progress   int
	Status     string
	Path       string
	Msg        string
	UrlHost    string
	SpeedStr   string
	Downloaded int64
	Total      int64
}

var (
	downloadTasks   = make(map[string]*DownloadTask)
	downloadTasksMu sync.Mutex
)

func APIDownloadFPK(c *gin.Context) {
	var req struct {
		AppID    string   `json:"app_id"`
		Platform string   `json:"platform"` // ★ 接收前端传过来的架构
		URLs     []string `json:"urls"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.AppID == "" || len(req.URLs) == 0 {
		c.JSON(400, gin.H{"success": false, "message": "参数错误"})
		return
	}

	taskID := fmt.Sprintf("%s_%d", req.AppID, time.Now().UnixNano())
	downloadTasksMu.Lock()
	downloadTasks[taskID] = &DownloadTask{Progress: 0, Status: "downloading", Msg: "连接中..."}
	downloadTasksMu.Unlock()

	go func() {
		// ★ v2.11.1：FPK 缓存到 /appcenter-downloads/{appname}-{version}-tpk/ 目录
		//（不可写时自动回退到 DataDir/apps/），供缓存管理导出与重复安装提速
		appVersion := ""
		for _, a := range GetAllApps(false) {
			if a.ID == req.AppID {
				appVersion = a.Version
				break
			}
		}
		if appVersion == "" {
			appVersion = "unknown"
		}
		fpkPath := fpkCachePath(req.AppID, appVersion)

		// ★ v2.11.1：本地已有校验通过的缓存包，直接复用，不再重复下载
		if _, err := os.Stat(fpkPath); err == nil {
			if verr := validateDownloadedFPK(fpkPath); verr == nil {
				log.Printf("[download-api] 命中本地 FPK 缓存: %s", fpkPath)
				sender := &DownloadProgressSender{TaskID: taskID}
				sendProgress(sender, "progress", map[string]interface{}{
					"app_id": req.AppID, "status": "downloading",
					"msg": "命中本地缓存，跳过下载", "progress": 100,
					"stage": "download",
				})
				// ★ 注意：命中缓存不重复上报下载计数，避免虚高
				updateDownloadTask(taskID, 100, "done", fpkPath, "命中本地缓存", "", "", 0, 0)
				return
			}
			// 缓存文件损坏，删除后正常走下载
			os.Remove(fpkPath)
		}

		candidates := buildAllCandidates(req.AppID, req.URLs)

		if len(candidates) == 0 {
			updateDownloadTask(taskID, 0, "error", "", "没有可用的下载地址", "", "", 0, 0)
			return
		}

		// ★ 修改：不记录任何"加速线路历史"，不做本地跳过，也不上报失败。
		// 服务端给什么顺序就从头试到尾；只保留整轮时间预算，
		// 避免所有线路都不可用时让用户干等一两分钟。
		// ★ v2.11.1：整轮时间预算由 25 秒放宽到 50 秒（加速线测速、排序、下发逻辑不变）
		const roundBudget = 50 * time.Second
		roundStart := time.Now()
		deadline := roundStart.Add(roundBudget)
		tried := 0
		var lastErr error

		success := false

		log.Printf("[download-api] 收到 %d 条候选线路，按服务端顺序依次尝试（无历史跳过、无重试）", len(candidates))

		for _, cand := range candidates {
			if time.Now().After(deadline) {
				log.Printf("[download-api] ⏱️ 整轮已用 %.1fs，超出预算 %s，停止尝试（已试 %d/%d）",
					time.Since(roundStart).Seconds(), roundBudget, tried, len(candidates))
				break
			}

			tried++
			log.Printf("[download-api] 尝试线路 %d/%d: %s", tried, len(candidates), cand)
			sender := &DownloadProgressSender{TaskID: taskID}

			// 换线路前清掉上一条留下的半截文件，避免在不完整文件上续传
			os.Remove(fpkPath)
			err := downloadOnce(cand, fpkPath, req.AppID, sender)

			if err == nil {
				if verr := validateDownloadedFPK(fpkPath); verr == nil {
					success = true
					break // 成功直接跳出循环
				} else {
					// 文件不完整/被替换：删掉再换下一条，避免下一条在坏文件上续传
					lastErr = verr
					log.Printf("[download-api] 文件校验失败(%s)，继续下一条线路", classifyFileErr(verr))
					os.Remove(fpkPath)
					continue
				}
			}

			lastErr = err
			log.Printf("[download-api] 线路失败: %v", err)
		}

		if !success {
			// 所有尝试过的候选线路都失败了
			os.Remove(fpkPath)
			if lastErr != nil {
				log.Printf("[download-api] 全部失败，最后错误: %v", lastErr)
			}
			updateDownloadTask(taskID, 0, "error", "", "所有线路均不可用，请稍后重试", "", "", 0, 0)
			return
		}
		// ★ 下载并校验成功，通知服务端计数
		go reportDownloadSuccess(req.AppID, req.Platform, taskID)
		updateDownloadTask(taskID, 100, "done", fpkPath, "下载完成", "", "", 0, 0)
	}()

	c.JSON(200, gin.H{"success": true, "task_id": taskID})
}

// 新增：成功上报接口
func reportDownloadSuccess(appID, platform, taskID string) {
	var srcURL string
	for _, a := range GetAllApps(false) {
		if a.ID == appID && a.SourceURL != "" {
			srcURL = trimSlash(a.SourceURL)
			break
		}
	}
	if srcURL == "" {
		return
	}

	body, _ := json.Marshal(map[string]string{
		"app_id":   appID,
		"platform": platform,
		"task_id":  taskID,
	})
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequest("POST", srcURL+"/api/download/report", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Client-ID", ClientID) // 必须带设备 ID
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
		log.Printf("[install] 已上报下载成功: app=%s platform=%s", appID, platform)
	}
}

type DownloadProgressSender struct{ TaskID string }

func (s *DownloadProgressSender) Send(event string, data interface{}) error {
	if event == "progress" {
		if d, ok := data.(map[string]interface{}); ok {
			var prog int
			if p, ok := d["progress"].(int); ok {
				prog = p
			} else if p, ok := d["progress"].(float64); ok {
				prog = int(p)
			}
			msg, _ := d["msg"].(string)
			urlHost, _ := d["url_host"].(string)
			speedStr, _ := d["speed_str"].(string)

			var downloaded, total int64
			if dl, ok := d["downloaded"].(int64); ok {
				downloaded = dl
			} else if dl, ok := d["downloaded"].(float64); ok {
				downloaded = int64(dl)
			}
			if t, ok := d["total"].(int64); ok {
				total = t
			} else if t, ok := d["total"].(float64); ok {
				total = int64(t)
			}

			downloadTasksMu.Lock()
			if t, exists := downloadTasks[s.TaskID]; exists {
				t.Progress = prog
				t.Msg = msg
				if urlHost != "" {
					t.UrlHost = urlHost
				}
				if speedStr != "" {
					t.SpeedStr = speedStr
				}
				t.Downloaded = downloaded
				t.Total = total
			}
			downloadTasksMu.Unlock()
		}
	}
	return nil
}

func updateDownloadTask(taskID string, progress int, status, path, msg, urlHost, speedStr string, downloaded, total int64) {
	downloadTasksMu.Lock()
	if t, exists := downloadTasks[taskID]; exists {
		t.Progress = progress
		t.Status = status
		t.Path = path
		t.Msg = msg
		if urlHost != "" {
			t.UrlHost = urlHost
		}
		if speedStr != "" {
			t.SpeedStr = speedStr
		}
		t.Downloaded = downloaded
		t.Total = total
	}
	downloadTasksMu.Unlock()
}

func APIDownloadStatus(c *gin.Context) {
	taskID := c.Query("task_id")
	downloadTasksMu.Lock()
	task, exists := downloadTasks[taskID]
	downloadTasksMu.Unlock()

	if !exists {
		c.JSON(404, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	c.JSON(200, gin.H{
		"success": true, "progress": task.Progress, "status": task.Status,
		"path": task.Path, "msg": task.Msg, "url_host": task.UrlHost,
		"speed_str": task.SpeedStr, "downloaded": task.Downloaded, "total": task.Total,
	})
}

// ============================================================
// ★ v2.11.1 重写：手动安装接口
// 2.11.0 中该接口存在两个问题：
//  1. /api/install-local 路由根本没注册，前端请求 404，"手动安装无效"；
//  2. 原实现只上传保存文件就返回成功，并没有真正执行安装。
//
// 现在上传后解析 manifest 得到 appname，调用 installFPKSmart 走
// CLI 真实安装（已安装的应用自动走 stop → uninstall → install 升级流程）。
// ============================================================
func APIInstallLocal(c *gin.Context) {
	file, err := c.FormFile("fpk")
	if err != nil {
		c.JSON(400, gin.H{"success": false, "message": "缺少 fpk 文件"})
		return
	}
	tmpDir, err := os.MkdirTemp("", "fnsoft_upload_")
	if err != nil {
		c.JSON(500, gin.H{"success": false, "message": "创建临时目录失败"})
		return
	}
	defer os.RemoveAll(tmpDir)

	fpkPath := filepath.Join(tmpDir, file.Filename)
	if err := c.SaveUploadedFile(file, fpkPath); err != nil {
		c.JSON(500, gin.H{"success": false, "message": "保存文件失败: " + err.Error()})
		return
	}
	if !isGzipFile(fpkPath) {
		c.JSON(400, gin.H{"success": false, "message": "不是有效的 FPK"})
		return
	}

	// 从包内 manifest 解析 appname
	appID := readFPKAppID(fpkPath)
	if appID == "" {
		// 兜底：用文件名（去掉 -版本号.fpk 后缀）
		base := strings.TrimSuffix(file.Filename, filepath.Ext(file.Filename))
		if idx := strings.LastIndex(base, "-"); idx > 0 {
			base = base[:idx]
		}
		appID = strings.TrimSpace(base)
	}
	if appID == "" {
		c.JSON(400, gin.H{"success": false, "message": "无法从 FPK 中解析出应用 ID"})
		return
	}

	// ★ v2.11.4：save_only=1 时仅保存 FPK 并返回路径，由前端走飞牛官方
	// API 安装（与商店安装完全同链路：解析/向导/安装更新判定/幽灵记录清理）。
	// 不带该参数时保持旧的 CLI 兜底安装行为（供官方链路失败后手动触发）。
	saveOnly := c.Query("save_only") == "1" || c.Query("save_only") == "true"
	if saveOnly {
		uploadsDir := filepath.Join(DataDir, "uploads")
		if err := os.MkdirAll(uploadsDir, 0755); err != nil {
			c.JSON(500, gin.H{"success": false, "message": "创建上传目录失败: " + err.Error()})
			return
		}
		finalPath := filepath.Join(uploadsDir, fmt.Sprintf("%s-%d.fpk", appID, time.Now().UnixNano()))
		if err := os.Rename(fpkPath, finalPath); err != nil {
			// 跨盘 rename 失败时退回流式复制
			src, e1 := os.Open(fpkPath)
			if e1 != nil {
				c.JSON(500, gin.H{"success": false, "message": "保存文件失败: " + e1.Error()})
				return
			}
			dst, e2 := os.Create(finalPath)
			if e2 != nil {
				src.Close()
				c.JSON(500, gin.H{"success": false, "message": "保存文件失败: " + e2.Error()})
				return
			}
			_, e3 := io.Copy(dst, src)
			src.Close()
			dst.Close()
			if e3 != nil {
				os.Remove(finalPath)
				c.JSON(500, gin.H{"success": false, "message": "保存文件失败: " + e3.Error()})
				return
			}
		}
		log.Printf("📤 手动上传(save_only)接收成功: %s (app=%s)，等待前端走官方安装", finalPath, appID)
		c.JSON(200, gin.H{
			"success":  true,
			"fpk_path": finalPath,
			"app_id":   appID,
			"message":  "上传成功",
		})
		return
	}

	log.Printf("📤 手动上传接收成功: %s (app=%s)，开始安装...", fpkPath, appID)

	stdout, stderr, installErr := installFPKSmart(appID, fpkPath)
	full := stdout + "\n" + stderr
	log.Printf("📤 手动安装 %s 结果: err=%v\n%s", appID, installErr, full)

	payload := gin.H{"app_id": appID, "stdout": stdout, "stderr": stderr}
	if installErr != nil {
		c.JSON(500, gin.H{
			"success": false,
			"message": "安装失败: " + installErr.Error(),
			"data":    payload,
		})
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"path":    fpkPath,
		"message": "安装成功",
		"data":    payload,
	})
}

func APIReadManifest(c *gin.Context) {
	var req struct {
		Path string `json:"path"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Path == "" {
		c.JSON(400, gin.H{"success": false, "message": "参数错误"})
		return
	}

	extractDir, err := ExtractFPK(req.Path)
	if err != nil {
		c.JSON(500, gin.H{"success": false, "message": "解压失败: " + err.Error()})
		return
	}

	manifestPath := filepath.Join(extractDir, "manifest")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		c.JSON(404, gin.H{"success": false, "message": "未找到 manifest 文件"})
		return
	}

	deps := []string{}
	re := regexp.MustCompile(`(?im)^\s*install_dep_apps\s*[=:]\s*(.+)$`)
	if m := re.FindStringSubmatch(string(data)); len(m) > 1 {
		depStr := strings.TrimSpace(m[1])
		parts := strings.Split(depStr, ":")
		for _, p := range parts {
			name := strings.Split(p, ">")[0]
			name = strings.TrimSpace(name)
			if name != "" {
				deps = append(deps, name)
			}
		}
	}

	c.JSON(200, gin.H{"success": true, "dependencies": deps})
}

func readAllClose(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			break
		}
	}
	return buf, nil
}

func ensureDirs() {
	for _, d := range []string{"apps", "icons", "previews", "cache"} {
		os.MkdirAll(filepath.Join(DataDir, d), 0755)
	}
}
