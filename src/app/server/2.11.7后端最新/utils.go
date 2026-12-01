package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 版本比较（直接复用服务端 apps.go）
// ============================================================
var versionSegRe = regexp.MustCompile(`[.\-_\s]+`)
var digitsRe = regexp.MustCompile(`\d+`)

func CompareVersions(v1, v2 string) int {
	if v1 == "" || v2 == "" {
		return 0
	}
	p1 := parseVersionParts(v1)
	p2 := parseVersionParts(v2)
	n := len(p1)
	if len(p2) > n {
		n = len(p2)
	}
	for i := 0; i < n; i++ {
		var a, b int
		if i < len(p1) {
			a = p1[i]
		}
		if i < len(p2) {
			b = p2[i]
		}
		if a > b {
			return 1
		}
		if a < b {
			return -1
		}
	}
	return 0
}

func parseVersionParts(s string) []int {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	segs := versionSegRe.Split(s, -1)
	parts := make([]int, 0, len(segs))
	for _, seg := range segs {
		nums := digitsRe.FindString(seg)
		if nums != "" {
			n, _ := strconv.Atoi(nums)
			parts = append(parts, n)
		} else {
			parts = append(parts, 0)
		}
	}
	if len(parts) == 0 {
		parts = []int{0}
	}
	return parts
}

// ============================================================
// 类型容错
// ============================================================
type SortOrderFlex int

func (s *SortOrderFlex) UnmarshalJSON(data []byte) error {
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		*s = SortOrderFlex(n)
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		if v, err2 := strconv.Atoi(str); err2 == nil {
			*s = SortOrderFlex(v)
			return nil
		}
	}
	*s = 0
	return nil
}

type ScreenshotsFlex []string

func (s *ScreenshotsFlex) UnmarshalJSON(data []byte) error {
	var arr []string
	if err := json.Unmarshal(data, &arr); err == nil {
		*s = arr
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		if str != "" {
			*s = []string{str}
		} else {
			*s = []string{}
		}
		return nil
	}
	*s = []string{}
	return nil
}

// ============================================================
// 日志（含 URL 脱敏）
// ============================================================
var urlRe = regexp.MustCompile(`https?://[^\s]+`)

func sanitizeLog(text string) string {
	return urlRe.ReplaceAllString(text, "[*****]")
}

func getLogFile() string {
	return filepath.Join(DataDir, "app.log")
}

// 日志保留策略（v2.12.0 客户端）：
//   - 按时间：滚动清理 15 天前的日志；
//   - 按大小：上限 5MB，超过则丢弃最旧的行（配合时间清理兜底）。
const (
	logRetentionDays = 15
	logMaxBytes      = 5 * 1024 * 1024
	logCleanupEvery  = time.Hour // 清理节流：避免每次写日志都全量扫描
)

var logCleanupMu sync.Mutex
var lastLogCleanup time.Time

// 行首时间戳正则，兼容目前出现过的所有格式：
//   1) 业务日志 logOperation:  [2026-11-20 10:14:32] system - ...
//   2) 标准库 log.Printf:      2026/11/20 10:14:32 ...
//   3) 启动横幅等旧记录:       2026-11-14 23:11:44 - ...（横杠日期、无方括号）
// 日月分隔符兼容 - 与 /，日期与时间之间的分隔兼容空格与 T。
var logLineTimeRe = regexp.MustCompile(`^\[?(\d{4})[-/](\d{2})[-/](\d{2})[ T](\d{2}):(\d{2}):(\d{2})\]?`)

// parseLogLineTime 解析行首时间戳。无法解析的行返回 ok=false，
// 由调用方按"跟随上文"处理，避免误删多行堆栈等续行。
func parseLogLineTime(line string) (time.Time, bool) {
	m := logLineTimeRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return time.Time{}, false
	}
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	y, mo, d := n(m[1]), n(m[2]), n(m[3])
	h, mi, se := n(m[4]), n(m[5]), n(m[6])
	t := time.Date(y, time.Month(mo), d, h, mi, se, 0, time.Local)
	// time.Date 会归一化非法日期（如 2 月 30 日），这里校验是否原样
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d ||
		t.Hour() != h || t.Minute() != mi || t.Second() != se {
		return time.Time{}, false
	}
	return t, true
}

// cleanupLogFileLocked 执行滚动清理，调用方需持有 logCleanupMu。
// 返回是否真的重写过文件。
func cleanupLogFileLocked(path string, force bool) bool {
	if !force && time.Since(lastLogCleanup) < logCleanupEvery {
		return false
	}
	lastLogCleanup = time.Now()
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		return false
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	cutoff := time.Now().AddDate(0, 0, -logRetentionDays)

	// 第一遍：按时间过滤。无时间戳的续行跟随最近一条有时间戳的行，
	// 以免多行堆栈被拦腰截断；文件开头出现的无时间戳行直接保留。
	kept := make([]string, 0, len(lines))
	lastValid := time.Time{}
	ageDropped := 0
	for _, ln := range lines {
		if t, ok := parseLogLineTime(ln); ok {
			lastValid = t
		}
		if !lastValid.IsZero() && lastValid.Before(cutoff) {
			ageDropped++
			continue
		}
		kept = append(kept, ln)
	}

	// 第二遍：大小兜底。超过 5MB 时从最旧的行开始丢弃，直到落在上限内。
	size := 0
	for _, ln := range kept {
		size += len(ln) + 1
	}
	sizeDropped := 0
	for size > logMaxBytes && len(kept) > 0 {
		size -= len(kept[0]) + 1
		kept = kept[1:]
		sizeDropped++
	}

	if ageDropped == 0 && sizeDropped == 0 {
		return false
	}
	out := strings.Join(kept, "\n")
	if len(kept) > 0 {
		out += "\n"
	}
	if err := os.WriteFile(path, []byte(out), 0644); err != nil {
		return false
	}
	if ageDropped > 0 || sizeDropped > 0 {
		log.Printf("[log] 日志滚动清理：按时间丢弃 %d 行(>%d天)，按大小丢弃 %d 行，保留 %d 行",
			ageDropped, logRetentionDays, sizeDropped, len(kept))
	}
	return true
}

func logOperation(action, detail string) {
	timestamp := time.Now().Format("2006-01-02 15:04:05")
	line := "[" + timestamp + "] system - " + action + ": " + sanitizeLog(detail)

	path := getLogFile()
	logCleanupMu.Lock()
	cleanupLogFileLocked(path, false)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		logCleanupMu.Unlock()
		return
	}
	f.WriteString(line + "\n")
	f.Close()
	logCleanupMu.Unlock()
}

// getSanitizedLogs 返回全部日志行（已脱敏），不做条数截断；
// 预览的时段过滤与条数限制由 API 层负责，导出则使用原始文件。
func getSanitizedLogs() []string {
	data, err := os.ReadFile(getLogFile())
	if err != nil {
		return []string{}
	}
	lines := strings.Split(string(data), "\n")
	result := []string{}
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			result = append(result, sanitizeLog(l))
		}
	}
	return result
}

// filterLogsByTime 按 [from, to] 闭区间过滤日志行（用于预览）。
// from/to 为零值表示不限。无时间戳行跟随最近一条有效时间，
// 这样多行堆栈不会被拆散；文件开头的无时间戳行默认保留。
func filterLogsByTime(lines []string, from, to time.Time) []string {
	result := make([]string, 0, len(lines))
	lastValid := time.Time{}
	for _, ln := range lines {
		if t, ok := parseLogLineTime(ln); ok {
			lastValid = t
		}
		if !lastValid.IsZero() {
			if !from.IsZero() && lastValid.Before(from) {
				continue
			}
			if !to.IsZero() && lastValid.After(to) {
				continue
			}
		}
		result = append(result, ln)
	}
	return result
}

// ============================================================
// 通用工具
// ============================================================
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}