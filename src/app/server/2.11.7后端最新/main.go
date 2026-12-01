package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
)

func calcStaticVersion() string {
	var latest int64
	for _, dir := range []string{"./static/js", "./static/css"} {
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			if t := info.ModTime().Unix(); t > latest {
				latest = t
			}
			return nil
		})
	}
	if latest == 0 {
		return "0"
	}
	return fmt.Sprintf("%d", latest)
}

func IndexPage(c *gin.Context) {
	staticBase := ""
	if StartMode == "gateway" {
		staticBase = GatewayPrefix
	}
	c.HTML(200, "layout", gin.H{
		"Version":    Version,
		"StaticBase": staticBase,
		"StaticVer":  calcStaticVersion(),
	})
}

func main() {
	initConfig()
	ensureDirs()
	InitDeviceInfo()

	log.Printf("✅ FN软仓客户端 v%s", Version)
	log.Printf("📂 数据目录: %s", DataDir)
	log.Printf("🔗 启动模式: %s", StartMode)

	checkAppCenterCLI()

	// ★ v2.11.1 新增：启动图标/预览图/轮播图落盘缓存的过期清理协程
	// （icons/ previews/ cache/ 三个目录，30 天有效期，每小时扫一次）
	startDiskCacheJanitor()

	sources := LoadSources()
	log.Printf("📡 已启用 %d 个软件源:", len(sources))
	for _, s := range sources {
		if s.Enabled {
			log.Printf("   ● %s: %s", s.Name, s.URL)
		}
	}

	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			cleanupOldSessions()
		}
	}()

	go func() {
		refreshAccelPool()
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			log.Printf("[accel-pool] 定时刷新加速器池")
			refreshAccelPool()
		}
	}()

	// ★ v2.11.2：启动 45 秒后自动预热一次图标缓存（后台跑，源站不可达时自动中止）
	go func() {
		time.Sleep(45 * time.Second)
		items := collectIconItems()
		if len(items) == 0 {
			log.Printf("[prefetch] 启动预取跳过：应用列表为空")
			return
		}
		log.Printf("[prefetch] 启动预取 %d 张图标到本地缓存", len(items))
		runPrefetchAsync("startup", "", items)
	}()

	if StartMode == "gateway" {
		startGatewayMode()
	} else {
		startPortMode()
	}
}

func randHex(n int) string {
	b := make([]byte, (n+1)/2)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", n)
	}
	return hex.EncodeToString(b)[:n]
}

func jsonUnmarshal(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}
