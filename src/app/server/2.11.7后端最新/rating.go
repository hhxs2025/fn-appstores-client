package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// findAppSource 根据 app_id 找到应用来源的源地址
func findAppSource(appID string) string {
	for _, a := range GetAllApps(false) {
		if a.ID == appID {
			return trimSlash(a.SourceURL)
		}
	}
	return ""
}

// APIGetRating 查询评分（转发到对应源）
func APIGetRating(c *gin.Context) {
	appID := c.Param("app_id")
	if appID == "" {
		c.JSON(400, gin.H{"success": false, "message": "缺少 app_id"})
		return
	}

	srcURL := findAppSource(appID)
	if srcURL == "" {
		c.JSON(404, gin.H{"success": false, "message": "应用不存在"})
		return
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(srcURL + "/api/rating/" + appID)
	if err != nil {
		c.JSON(502, gin.H{"success": false, "message": "源服务不可达"})
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	c.Data(resp.StatusCode, "application/json; charset=utf-8", body)
}

// ================================================================
// APISubmitRating 提交评分
// ★ v2.11.5 修复评分永远只有 1 条的根因：
//
//	服务端 app_ratings 表按 (app_id, client_id) 唯一去重，同一 client_id
//	再评分会 ON CONFLICT 覆盖旧值 —— 所以"人数"完全取决于 client_id 是否
//	能区分不同评分者。
//
//	旧 v2.11.3 逻辑无条件把前端传来的 client_id 覆盖为
//	"uid:<X-Trim-Userid>@<机器码>"：
//	  - X-Trim-Userid 是飞牛网关的「本机用户序号」，同一台 NAS 往往是固定值 1；
//	  - 机器码 ClientID 同一台 NAS 也是固定值；
//	=> 同一台 NAS 上所有评分者（甚至同一人改分）都被算作同一个身份，
//	   服务端只剩一条记录，于是「数量永远 1、只显示最新一条评分」。
//
//	前端 core.js 的 getClientId() 用 localStorage UUID，天然做到「每个浏览器/
//	设备唯一、且跨设备不重号」，这正是评分身份应有的粒度。v2.11.5 改为：
//	  1) 优先、原样信任前端传来的 client_id，不再覆盖；
//	  2) 只有前端确实没传时，才用 uid@机器码 兜底（兼容旧前端）。
//	转发给源时 X-Client-ID 头也使用同一身份，与源端封禁中间件保持一致。
//
// ================================================================
func APISubmitRating(c *gin.Context) {
	appID := c.Param("app_id")
	if appID == "" {
		c.JSON(400, gin.H{"success": false, "message": "缺少 app_id"})
		return
	}

	srcURL := findAppSource(appID)
	if srcURL == "" {
		c.JSON(404, gin.H{"success": false, "message": "应用不存在"})
		return
	}

	// 读前端请求体
	var req struct {
		ClientID string `json:"client_id"`
		Rating   int    `json:"rating"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"success": false, "message": "无效数据"})
		return
	}

	// ★ v2.11.5：前端 client_id 优先，原样透传（每台设备唯一的 localStorage UUID）
	if strings.TrimSpace(req.ClientID) == "" {
		// 兜底：旧前端没传 client_id 时，沿用 uid@机器码
		if uid := getGatewayUID(c); uid != "" {
			machineID := ClientID
			if machineID != "" {
				req.ClientID = "uid:" + uid + "@" + machineID
			} else {
				req.ClientID = "uid:" + uid
			}
		} else {
			c.JSON(400, gin.H{"success": false, "message": "缺少用户标识"})
			return
		}
	}

	if req.Rating < 1 || req.Rating > 5 {
		c.JSON(400, gin.H{"success": false, "message": "评分必须在 1-5 之间"})
		return
	}

	// 重新构造请求体，转发给源服务端
	bodyBytes, _ := json.Marshal(req)

	client := &http.Client{Timeout: 5 * time.Second}
	httpReq, _ := http.NewRequest("POST", srcURL+"/api/rating/"+appID, bytes.NewReader(bodyBytes))
	httpReq.Header.Set("Content-Type", "application/json")
	// ★ v2.11.5：X-Client-ID 与评分身份一致，便于源端核对/封禁
	httpReq.Header.Set("X-Client-ID", req.ClientID)

	resp, err := client.Do(httpReq)
	if err != nil {
		log.Printf("⚠️ 提交评分失败: %v", err)
		c.JSON(502, gin.H{"success": false, "message": "源服务不可达"})
		return
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	c.Data(resp.StatusCode, "application/json; charset=utf-8", respBody)
}
