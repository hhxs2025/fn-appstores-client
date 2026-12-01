package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
)

func registerRoutes(rg *gin.RouterGroup) {
	rg.GET("/", IndexPage)
	rg.GET("/api/apps", APIApps)
	rg.HEAD("/api/apps", APIApps)
	rg.POST("/api/refresh", APIRefresh)
	rg.GET("/api/installed", APIInstalled)
	rg.GET("/api/app/:app_id", APIAppDetail)

	rg.GET("/api/sysinfo", APISysInfo)
	rg.GET("/api/diagnostics", APIDiagnostics)

	// ★ 首次启动引导
	rg.GET("/api/init/status", APIInitStatus)
	rg.POST("/api/init/setup", APIInitSetup)

	// ★ 下载及进度查询
	rg.POST("/api/download", APIDownloadFPK)
	rg.GET("/api/download/status", APIDownloadStatus)

	// ★ 依赖预检查
	rg.POST("/api/read-manifest", APIReadManifest)

	// ★ v2.11.1 修复：手动安装路由未注册导致前端 404、"手动安装无效"
	rg.POST("/api/install-local", APIInstallLocal)

	// ★ v2.11.1 新增：存储空间列表（API 安装时动态选择安装卷）
	rg.GET("/api/volumes", APIVolumes)

	// ★ v2.11.1 新增：缓存管理（统计 / 清空 / 导出）
	rg.GET("/api/cache/stats", APICacheStats)
	rg.POST("/api/cache/clear", APICacheClear)
	rg.GET("/api/cache/export", APICacheExport)
	// ★ v2.11.2：图片缓存预取（列表加载后在后台批量拉图标/预览图）
	rg.POST("/api/cache/prefetch", APIPrefetchCache)
	rg.GET("/api/cache/prefetch", APIPrefetchStatus)

	// ★ 应用管理
	rg.GET("/api/app/:app_id/status", APIAppStatus)
	rg.POST("/api/app/:app_id/stop", APIStopApp)
	rg.POST("/api/app/:app_id/start", APIStartApp)
	rg.POST("/api/app/:app_id/restart", APIRestartApp)
	rg.POST("/api/app/:app_id/uninstall", APIUninstallApp)
	rg.POST("/api/app/:app_id/repair", APIRepairApp)

	// ★ 配置备份与恢复
	rg.GET("/api/app/:app_id/backup", APIAppBackup)
	rg.POST("/api/app/:app_id/restore", APIAppRestore)

	// ★ 加速池：查看当前顺序 / 手动刷新
	rg.GET("/api/accel-pool", APIGetAccelPool)
	rg.POST("/api/accel-pool/refresh", APIRefreshAccelPool)

	rg.GET("/api/sources", APISources)
	rg.POST("/api/sources/add", APIAddSource)
	rg.POST("/api/sources/remove", APIRemoveSource)
	rg.POST("/api/sources/toggle", APIToggleSource)
	rg.POST("/api/sources/test", APITestSource)
	rg.GET("/api/notice", APINotice)

	// ★ 新增：系统消息推送拉取
	rg.GET("/api/push/pending", APIPushPending)

	rg.GET("/api/check-update", APICheckUpdate)
	rg.GET("/api/proxy-image", APIProxyImage)
	rg.GET("/api/logs", APILogs)
	rg.GET("/api/logs/export", APILogsExport)
	rg.GET("/api/gateway-user", APIGatewayUser)
	rg.GET("/ws", HandleWS)

	rg.GET("/api/rating/:app_id", APIGetRating)
	rg.POST("/api/rating/:app_id", APISubmitRating)
}

func noCacheAPI() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
		c.Header("Pragma", "no-cache")
		c.Header("Expires", "0")
		c.Next()
	}
}

func noCacheStatic(r *gin.Engine, urlPrefix, dir string) {
	fs := http.StripPrefix(urlPrefix, http.FileServer(http.Dir(dir)))
	handler := func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache, must-revalidate")
		fs.ServeHTTP(c.Writer, c.Request)
	}
	r.GET(urlPrefix+"/*filepath", handler)
	r.HEAD(urlPrefix+"/*filepath", handler)
}

func buildRouter(prefix string) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(noCacheAPI())
	r.LoadHTMLGlob("templates/*.html")

	if prefix == "" {
		noCacheStatic(r, "/static", "./static")
		registerRoutes(r.Group(""))
	} else {
		noCacheStatic(r, "/static", "./static")
		noCacheStatic(r, prefix+"/static", "./static")
		registerRoutes(r.Group(""))
		registerRoutes(r.Group(prefix))
	}
	return r
}

func startGatewayMode() {
	appdest := os.Getenv("TRIM_APPDEST")
	if appdest == "" {
		appdest = BaseDir
	}
	sockPath := filepath.Join(appdest, GatewaySocketName)

	if len(sockPath) > 100 {
		sockPath = fmt.Sprintf("/tmp/fn-soft-%d.sock", os.Getpid())
		log.Printf("⚠️ Socket 路径过长，改用 %s", sockPath)
	}

	if _, err := os.Stat(sockPath); err == nil {
		os.Remove(sockPath)
	}

	router := buildRouter(GatewayPrefix)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		log.Printf("❌ Unix Socket 监听失败: %v，回退端口模式", err)
		startPortMode()
		return
	}
	os.Chmod(sockPath, 0660)

	log.Printf("🔗 统一网关模式: %s → %s", GatewayPrefix, sockPath)
	if err := http.Serve(ln, router); err != nil {
		log.Fatalf("网关服务启动失败: %v", err)
	}
}

func startPortMode() {
	router := buildRouter("")
	log.Printf("🔗 端口模式: 0.0.0.0:%d", Port)
	if err := router.Run(fmt.Sprintf("0.0.0.0:%d", Port)); err != nil {
		log.Fatalf("端口服务启动失败: %v", err)
	}
}
