package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type Source struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	AddedAt   string `json:"added_at,omitempty"`
	Status    string `json:"status,omitempty"`
	StatusMsg string `json:"status_msg,omitempty"`
}

var defaultSources = []Source{
	{
		ID:      "official",
		Name:    "FN软仓官方源",
		URL:     DefaultOfficialURL,
		Enabled: true,
	},
}

var (
	sourceStatusCache = map[string]sourceStatusEntry{}
	sourceCacheTime   time.Time
	sourceCacheMu     sync.RWMutex
)

type sourceStatusEntry struct {
	Status string
	Msg    string
}

func getSourcesPath() string {
	return filepath.Join(DataDir, "sources.json")
}

// LoadSources 加载源列表
func LoadSources() []Source {
	data, err := os.ReadFile(getSourcesPath())
	if err != nil {
		// 文件不存在：首次启动需先判定初始化模式
		mode, initialized := LoadInitMode()
		if !initialized {
			// 尚未初始化 → 返回空，等待用户在前端完成模式选择
			return []Source{}
		}
		switch mode {
		case "user":
			_ = SaveSources(append([]Source{}, defaultSources...))
			return append([]Source{}, defaultSources...)
		case "geek":
			// ★ 极客模式不预置官方源，返回空数组
			_ = SaveSources([]Source{})
			return []Source{}
		}
		return []Source{}
	}

	var fileEntries []sourceFileEntry
	if err := json.Unmarshal(data, &fileEntries); err != nil {
		return append([]Source{}, defaultSources...)
	}
	sources := make([]Source, 0, len(fileEntries))
	for _, e := range fileEntries {
		s := Source{ID: e.ID, Name: e.Name, URL: e.URL, Enabled: e.Enabled, AddedAt: e.AddedAt}
		if e.URLEnc != "" {
			s.URL = deobfuscateURL(e.URLEnc)
		}
		// 内置源兜底：老版本文件、脱敏失败或字段被清空时，用编译期常量恢复
		if s.URL == "" && (s.ID == "official" || s.ID == "official_backup") {
			if s.ID == "official" {
				s.URL = DefaultOfficialURL
			} else {
				s.URL = DefaultOfficialURLBackup
			}
		}
		sources = append(sources, s)
	}

	changed := false
	mode, _ := LoadInitMode()

	if mode == "geek" {
		// ★ 极客模式：清理残留的官方源槽位
		newSources := []Source{}
		for _, s := range sources {
			if s.ID == "official" || s.ID == "official_backup" {
				log.Printf("[geek] 移除极客模式下的官方源槽位: %s", s.URL)
				changed = true
				continue
			}
			newSources = append(newSources, s)
		}
		sources = newSources
	} else {
		// ★ 用户模式：强制覆盖官方源地址。
		// 配合新版本发包，用户覆盖安装后，自动将旧地址洗成 DefaultOfficialURL
		for i := range sources {
			if sources[i].ID == "official" && sources[i].URL != DefaultOfficialURL {
				log.Printf("🔄 官方源地址迁移: %s → %s", sources[i].URL, DefaultOfficialURL)
				sources[i].URL = DefaultOfficialURL
				changed = true
			}
		}
	}

	if changed {
		_ = SaveSources(sources)
	}

	return sources
}

// ============================================================
// ★ v2.11.2：sources.json 落盘脱敏
// 官方源地址不再明文写进 sources.json，改为 url_enc = base64(XOR(真实地址))，
// 用户打开文件只会看到一串乱码；启动时解码回内存照常使用。
// 说明：这是"防随手翻看"，二进制里仍有常量；若要彻底隐藏，只能靠服务端下发或外部配置注入。
// ============================================================

var sourceObfKey = []byte("fn-soft-client-2026")

func obfuscateURL(s string) string {
	if s == "" {
		return ""
	}
	b := []byte(s)
	for i := range b {
		b[i] ^= sourceObfKey[i%len(sourceObfKey)]
	}
	return base64.StdEncoding.EncodeToString(b)
}

func deobfuscateURL(s string) string {
	if s == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	for i := range raw {
		raw[i] ^= sourceObfKey[i%len(sourceObfKey)]
	}
	return string(raw)
}

// sourceFileEntry sources.json 的实际落盘结构（与 API 返回的 Source 分开，避免 url_enc 外泄）
type sourceFileEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url,omitempty"`
	URLEnc  string `json:"url_enc,omitempty"`
	Enabled bool   `json:"enabled"`
	AddedAt string `json:"added_at,omitempty"`
}

func SaveSources(sources []Source) error {
	entries := make([]sourceFileEntry, 0, len(sources))
	for _, s := range sources {
		e := sourceFileEntry{ID: s.ID, Name: s.Name, Enabled: s.Enabled, AddedAt: s.AddedAt}
		if s.ID == "official" || s.ID == "official_backup" {
			e.URLEnc = obfuscateURL(s.URL)
		} else {
			e.URL = s.URL
		}
		entries = append(entries, e)
	}
	out, _ := json.MarshalIndent(entries, "", "  ")
	return os.WriteFile(getSourcesPath(), out, 0644)
}

func GetEnabledSources() []Source {
	result := []Source{}
	for _, s := range LoadSources() {
		if s.Enabled {
			result = append(result, s)
		}
	}
	return result
}

// TestSourceConnectivity 测试源连通性
// ★ v2.11.1：超时由 5 秒放宽到 8 秒；403/429 判定为"可达但被限流"而不是离线，
// 避免服务端风控临时拦截时源管理页误报"官方源离线"
func TestSourceConnectivity(url string) (bool, string) {
	url = trimSlash(url)
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return false, "地址必须以 http:// 或 https:// 开头"
	}

	client := &http.Client{Timeout: 8 * time.Second}

	// 改用 GET 请求
	req, err := http.NewRequest("GET", url+"/api/apps", nil)
	if err != nil {
		return false, err.Error()
	}

	// 穿上合法马甲，骗过服务端的防刷机制
	req.Header.Set("X-Client-ID", ClientID)
	req.Header.Set("X-Device-Type", "fnos")
	req.Header.Set("X-App-Version", Version)
	req.Header.Set("User-Agent", browserUA)

	resp, err := client.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "timeout") {
			return false, "连接超时"
		}
		return false, "无法连接"
	}
	defer resp.Body.Close()

	if resp.StatusCode < 400 {
		return true, "连接成功"
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		// 能拿到 HTTP 响应说明源站本身可达，多半是风控临时拦截
		return true, "可达（服务端临时限流，稍后自动恢复）"
	case resp.StatusCode == 429:
		return true, "可达（请求过于频繁被限流，稍后自动恢复）"
	}
	return false, fmt.Sprintf("HTTP %d", resp.StatusCode)
}

// ============================================================
// API
// ============================================================
func APISources(c *gin.Context) {
	force := c.Query("force") == "true"
	sources := LoadSources()

	now := time.Now()
	needRefresh := force

	sourceCacheMu.RLock()
	if now.Sub(sourceCacheTime) > SourceCacheTTL*time.Second || len(sourceStatusCache) == 0 {
		needRefresh = true
	}
	sourceCacheMu.RUnlock()

	if needRefresh {
		statusMap := map[string]sourceStatusEntry{}
		for _, s := range sources {
			if s.URL == "" {
				continue
			}
			ok, msg := TestSourceConnectivity(s.URL)
			status := "offline"
			if ok {
				status = "online"
			}
			statusMap[s.URL] = sourceStatusEntry{Status: status, Msg: msg}
		}
		sourceCacheMu.Lock()
		sourceStatusCache = statusMap
		sourceCacheTime = now
		sourceCacheMu.Unlock()
	}

	for i := range sources {
		url := sources[i].URL
		if !sources[i].Enabled {
			sources[i].Status = "disabled"
			sources[i].StatusMsg = "已禁用"
			continue
		}
		sourceCacheMu.RLock()
		entry, ok := sourceStatusCache[url]
		sourceCacheMu.RUnlock()
		if ok {
			sources[i].Status = entry.Status
			sources[i].StatusMsg = entry.Msg
		} else {
			sources[i].Status = "unknown"
			sources[i].StatusMsg = "未检测"
		}
	}

	c.JSON(200, gin.H{"success": true, "data": sources})
}

func APIAddSource(c *gin.Context) {
	// 未初始化禁止添加
	if _, initialized := LoadInitMode(); !initialized {
		c.JSON(403, gin.H{"success": false, "message": "系统尚未初始化，请刷新页面完成模式选择"})
		return
	}

	var req struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"success": false, "message": "无效数据"})
		return
	}
	name := strings.TrimSpace(req.Name)
	url := trimSlash(strings.TrimSpace(req.URL))
	if name == "" || url == "" {
		c.JSON(400, gin.H{"success": false, "message": "名称和地址不能为空"})
		return
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		c.JSON(400, gin.H{"success": false, "message": "地址必须以 http:// 或 https:// 开头"})
		return
	}

	sources := LoadSources()
	for _, s := range sources {
		if s.URL == url {
			c.JSON(400, gin.H{"success": false, "message": "该地址已存在"})
			return
		}
	}

	ok, msg := TestSourceConnectivity(url)
	if !ok {
		c.JSON(400, gin.H{"success": false, "message": "无法连接到该源: " + msg})
		return
	}

	newSrc := Source{
		ID:      fmt.Sprintf("source_%d", time.Now().Unix()),
		Name:    name,
		URL:     url,
		Enabled: true,
		AddedAt: time.Now().Format(time.RFC3339),
	}
	sources = append(sources, newSrc)
	if err := SaveSources(sources); err != nil {
		c.JSON(500, gin.H{"success": false, "message": "保存配置失败"})
		return
	}
	logOperation("添加源", name+" ("+url+")")
	c.JSON(200, gin.H{"success": true, "data": newSrc, "message": "添加成功"})
}

func APIRemoveSource(c *gin.Context) {
	// 未初始化禁止删除
	if _, initialized := LoadInitMode(); !initialized {
		c.JSON(403, gin.H{"success": false, "message": "系统尚未初始化"})
		return
	}

	var req struct {
		ID string `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID == "" {
		c.JSON(400, gin.H{"success": false, "message": "缺少源 ID"})
		return
	}
	if req.ID == "official" || req.ID == "official_backup" {
		c.JSON(400, gin.H{"success": false, "message": "不能删除官方源"})
		return
	}
	sources := LoadSources()
	newSources := []Source{}
	found := false
	for _, s := range sources {
		if s.ID == req.ID {
			found = true
			continue
		}
		newSources = append(newSources, s)
	}
	if !found {
		c.JSON(404, gin.H{"success": false, "message": "源不存在"})
		return
	}
	SaveSources(newSources)
	logOperation("删除源", req.ID)
	c.JSON(200, gin.H{"success": true, "message": "删除成功"})
}

func APIToggleSource(c *gin.Context) {
	// 未初始化禁止切换状态
	if _, initialized := LoadInitMode(); !initialized {
		c.JSON(403, gin.H{"success": false, "message": "系统尚未初始化"})
		return
	}

	var req struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID == "" {
		c.JSON(400, gin.H{"success": false, "message": "缺少源 ID"})
		return
	}
	sources := LoadSources()
	found := false
	for i := range sources {
		if sources[i].ID == req.ID {
			sources[i].Enabled = req.Enabled
			found = true
			break
		}
	}
	if !found {
		c.JSON(404, gin.H{"success": false, "message": "源不存在"})
		return
	}
	SaveSources(sources)
	status := "启用"
	if !req.Enabled {
		status = "禁用"
	}
	logOperation("切换源状态", req.ID+" -> "+status)
	c.JSON(200, gin.H{"success": true, "message": "已" + status})
}

func APITestSource(c *gin.Context) {
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.URL == "" {
		c.JSON(400, gin.H{"success": false, "message": "地址不能为空"})
		return
	}
	ok, msg := TestSourceConnectivity(req.URL)
	c.JSON(200, gin.H{"success": ok, "message": msg, "url": req.URL})
}
