// FN软仓 - 设置（客户端更新 + 应用收藏 + 加速池刷新 + 问题反馈）

// 客户端更新：检查 → 弹窗展示更新内容 → 下载 FPK → 应用中心手动安装
var _latestUpdate = null;

async function checkClientUpdate() {
    var btn = document.getElementById('checkUpdateBtn');
    var status = document.getElementById('updateStatus');
    if (!btn || !status) return;
    btn.disabled = true;
    btn.textContent = '检查中...';
    status.textContent = '正在检查...';
    try {
        var resp = await fetch(API_BASE + '/api/check-update');
        var data = await resp.json();
        if (data.has_update) {
            _latestUpdate = data;
            _selfUpdateOriginalVersion = data.current_version || '';
            status.textContent = '发现新版本 ' + data.version;
            btn.disabled = false;
            btn.textContent = '查看更新';
            btn.onclick = function () {openUpdateModal(data);};
        } else {
            status.textContent = '已是最新版本 (' + data.version + ')';
            btn.textContent = '已是最新';
            btn.disabled = true;
            btn.onclick = function () {checkClientUpdate();};
        }
    } catch (e) {
        status.textContent = '检查失败: ' + e.message;
        btn.textContent = '重试';
        btn.disabled = false;
        btn.onclick = function () {checkClientUpdate();};
    }
}
window.checkClientUpdate = checkClientUpdate;

function updateNotesToText(html) {
    return String(html || '')
        .replace(/<br\s*\/?>/gi, '\n')
        .replace(/<\/p>/gi, '\n')
        .replace(/<[^>]+>/g, '')
        .replace(/&nbsp;/g, ' ')
        .trim();
}

function openUpdateModal(data) {
    var modal = document.getElementById('updateModal');
    if (!modal) return;
    var versionEl = document.getElementById('updateModalVersion');
    var notesEl = document.getElementById('updateModalNotes');
    var wrap = document.getElementById('updateModalProgressWrap');
    if (versionEl) versionEl.textContent = 'v' + (data.version || '');
    // 优先显示独立的 changelog；服务端尚未提供时回退到后端生成的 release_notes
    var notes = data.changelog || data.release_notes;
    if (notesEl) notesEl.textContent = updateNotesToText(notes) || '暂无更新说明';
    if (wrap) wrap.style.display = 'none';
    setUpdateModalButtons('choose');
    hideUpdateModalProgress();
    modal.classList.add('active');
}
window.openUpdateModal = openUpdateModal;

function closeUpdateModal() {
    var modal = document.getElementById('updateModal');
    if (modal) modal.classList.remove('active');
}
window.closeUpdateModal = closeUpdateModal;

function confirmUpdateDownload() {
    var data = _latestUpdate;
    if (!data || !data.download_url) return;
    var a = document.createElement('a');
    a.href = data.download_url;
    a.download = 'fn-appstores-client-' + data.version + '.fpk';
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    closeUpdateModal();
    var status = document.getElementById('updateStatus');
    var btn = document.getElementById('checkUpdateBtn');
    if (status) {
        status.textContent = 'v' + data.version + ' 已下载，请到应用中心手动安装';
        status.style.color = 'var(--blue)';
    }
    if (btn) btn.textContent = '重新下载';
    localStorage.setItem('fnsoft_downloaded_version', data.version);
}
window.confirmUpdateDownload = confirmUpdateDownload;

// ===== 客户端一键自更新（2.11.9） =====
// 关键约束：
// 1. 不卸载自己，而是走飞牛官方 update/task 保留数据更新通道；
// 2. 安装完成后实探 /api/health，确认版本号已刷新；
// 3. 失败时回退到「仅下载 FPK」手动安装。
var _selfUpdateOriginalVersion = '';
var _selfUpdateTargetVersion = '';

function setUpdateModalProgress(percent, msg) {
    var bar = document.getElementById('updateModalProgressBar');
    var txt = document.getElementById('updateModalProgressText');
    if (bar) {
        bar.style.width = (Math.min(100, Math.max(0, percent)) || 0) + '%';
        bar.style.display = '';
    }
    if (txt) {
        txt.textContent = msg || '';
        txt.style.display = '';
    }
}

function setUpdateModalButtons(mode) {
    // mode: 'choose' | 'progress' | 'done' | 'error'
    var installBtn = document.getElementById('updateModalInstallBtn');
    var downloadBtn = document.getElementById('updateModalDownloadBtn');
    var closeBtn = document.getElementById('updateModalCloseBtn');
    if (!installBtn || !downloadBtn || !closeBtn) return;
    if (mode === 'choose') {
        installBtn.style.display = '';
        installBtn.disabled = false;
        installBtn.textContent = '立即更新';
        downloadBtn.style.display = '';
        downloadBtn.disabled = false;
        downloadBtn.textContent = '仅下载 FPK';
        closeBtn.textContent = '稍后再说';
    } else if (mode === 'progress') {
        installBtn.style.display = '';
        installBtn.disabled = true;
        installBtn.textContent = '更新中...';
        downloadBtn.style.display = 'none';
        closeBtn.textContent = '关闭';
    } else if (mode === 'done') {
        installBtn.style.display = '';
        installBtn.disabled = true;
        installBtn.textContent = '更新完成';
        downloadBtn.style.display = 'none';
        closeBtn.textContent = '关闭';
    } else if (mode === 'error') {
        installBtn.style.display = '';
        installBtn.disabled = false;
        installBtn.textContent = '重试';
        downloadBtn.style.display = '';
        downloadBtn.disabled = false;
        downloadBtn.textContent = '仅下载 FPK';
        closeBtn.textContent = '关闭';
    }
}

function hideUpdateModalProgress() {
    var bar = document.getElementById('updateModalProgressBar');
    var txt = document.getElementById('updateModalProgressText');
    var wrap = document.getElementById('updateModalProgressWrap');
    if (bar) bar.style.display = 'none';
    if (txt) txt.style.display = 'none';
    if (wrap) wrap.style.display = 'none';
}

async function startSelfUpdate() {
    var data = _latestUpdate;
    if (!data || !data.version) return;

    _selfUpdateOriginalVersion = _selfUpdateOriginalVersion || data.current_version || '';
    _selfUpdateTargetVersion = data.version;

    setUpdateModalButtons('progress');
    setUpdateModalProgress(5, '正在准备更新包...');

    var prepareResp, prepare;
    try {
        prepareResp = await fetch(API_BASE + '/api/self-update/prepare', { method: 'POST' });
        prepare = await prepareResp.json();
    } catch (e) {
        setUpdateModalProgress(0, '准备失败：' + e.message);
        setUpdateModalButtons('error');
        showToast('准备更新失败：' + e.message, 'error');
        return;
    }

    if (!prepare.success) {
        var msg = prepare.message || '准备更新包失败';
        setUpdateModalProgress(0, msg);
        setUpdateModalButtons('error');
        showToast(msg, 'error');
        return;
    }

    var fpkPath = prepare.fpk_path;
    if (!fpkPath) {
        setUpdateModalProgress(0, '服务端未返回更新包路径');
        setUpdateModalButtons('error');
        showToast('服务端未返回更新包路径', 'error');
        return;
    }

    setUpdateModalProgress(15, '更新包已就绪，开始走官方保留数据更新通道...');

    try {
        await runOfficialInstallFlow('fn-appstores-client', fpkPath, {
            baseProgress: 20,
            maxProgress: 90,
            isDocker: false,
            onProgress: function (p) {
                setUpdateModalProgress(
                    typeof p.progress === 'number' ? p.progress : 50,
                    p.msg || '正在更新...'
                );
            },
            onWizard: function () {
                // 自更新不应弹向导；如有向导参数，按默认空值处理
                return Promise.resolve(null);
            }
        });
    } catch (e) {
        var errMsg = e && e.message ? e.message : String(e);
        setUpdateModalProgress(0, '官方更新通道失败：' + errMsg);
        setUpdateModalButtons('error');
        showToast('自更新失败：' + errMsg, 'error');
        return;
    }

    setUpdateModalProgress(92, '安装完成，等待服务重启并确认版本号...');
    var confirmed = await suWaitVersionOnline(_selfUpdateTargetVersion, 5 * 60 * 1000);
    if (confirmed) {
        setUpdateModalProgress(100, '已更新到 v' + _selfUpdateTargetVersion);
        setUpdateModalButtons('done');
        var status = document.getElementById('updateStatus');
        var btn = document.getElementById('checkUpdateBtn');
        if (status) {
            status.textContent = '已是最新版本 (v' + _selfUpdateTargetVersion + ')';
            status.style.color = '';
        }
        if (btn) {
            btn.textContent = '已是最新';
            btn.disabled = true;
            btn.onclick = function () { checkClientUpdate(); };
        }
        localStorage.removeItem('fnsoft_downloaded_version');
        // 刷新页面顶部版本号显示
        var verEl = document.getElementById('appVersion');
        if (verEl) {
            var m = verEl.textContent.match(/(\d+\.\d+\.\d+)/);
            if (m) {
                verEl.textContent = verEl.textContent.replace(m[1], _selfUpdateTargetVersion);
            }
        }
        var settingsVer = document.getElementById('settingsVersion');
        if (settingsVer) settingsVer.textContent = 'v' + _selfUpdateTargetVersion;
        showToast('FN软仓已更新到 v' + _selfUpdateTargetVersion, 'success');
    } else {
        setUpdateModalProgress(95, '服务尚未恢复或版本未刷新，请稍后刷新页面查看');
        setUpdateModalButtons('error');
        showToast('更新完成，但版本确认未通过，请稍后手动检查', 'warning');
    }
}
window.startSelfUpdate = startSelfUpdate;

async function suWaitVersionOnline(targetVersion, timeoutMs) {
    var deadline = Date.now() + (timeoutMs || 5 * 60 * 1000);
    var originalVersion = _selfUpdateOriginalVersion;
    var consecutiveOld = 0;
    while (Date.now() < deadline) {
        try {
            var resp = await fetch(API_BASE + '/api/health', { cache: 'no-store' });
            var data = await resp.json();
            if (data && data.success && data.version) {
                if (data.version === targetVersion) {
                    consecutiveOld = 0;
                    return true;
                }
                if (originalVersion && data.version === originalVersion) {
                    consecutiveOld++;
                    // 连续多次旧版本：可能服务没完全重启或旧二进制仍在跑，继续等
                    if (consecutiveOld >= 5) {
                        // 重置计数，避免卡死；外层循环继续
                        consecutiveOld = 0;
                    }
                }
            }
        } catch (_) {}
        await new Promise(function (r) { setTimeout(r, 2000); });
    }
    return false;
}
window.suWaitVersionOnline = suWaitVersionOnline;

function reDownload() {
    localStorage.removeItem('fnsoft_downloaded_version');
    var btn = document.getElementById('checkUpdateBtn');
    var status = document.getElementById('updateStatus');
    if (btn) {
        btn.textContent = '检查更新';
        btn.disabled = false;
        btn.onclick = function () {checkClientUpdate();};
    }
    if (status) status.textContent = '';
    checkClientUpdate();
}
window.reDownload = reDownload;

function checkAndShowDownloaded() {
    var downloadedVer = localStorage.getItem('fnsoft_downloaded_version');
    if (!downloadedVer) return;
    var status = document.getElementById('updateStatus');
    var btn = document.getElementById('checkUpdateBtn');
    if (status) {
        status.textContent = 'v' + downloadedVer + ' 已下载，请到应用中心手动安装，或点击重新下载';
        status.style.color = 'var(--blue)';
    }
    if (btn) {
        btn.textContent = '重新下载';
        btn.disabled = false;
        btn.onclick = function () {reDownload();};
    }
}
window.checkAndShowDownloaded = checkAndShowDownloaded;

// 应用收藏 - 设置页列表渲染
function renderFavorites() {
    try {
        var container = document.getElementById('favoritesList');
        var countEl = document.getElementById('favCount');
        var clearBtn = document.getElementById('favClearBtn');
        if (!container) {
            console.warn('[fav] favoritesList 容器不存在');
            return;
        }

        var favApps = (typeof getFavoriteApps === 'function') ? getFavoriteApps() : [];
        console.log('[fav] 渲染收藏列表，共', favApps.length, '个');

        if (countEl) countEl.textContent = favApps.length;
        if (clearBtn) clearBtn.style.display = favApps.length > 0 ? '' : 'none';

        if (favApps.length === 0) {
            container.innerHTML =
                '<div class="fav-empty">' +
                '<span class="fav-empty-icon">☆</span>' +
                '还没有收藏的应用<br>' +
                '<span style="font-size:11px;">在应用详情页点「收藏」即可加入</span>' +
                '</div>';
            return;
        }

        var html = '';
        favApps.forEach(function(app) {
            var iconHtml = app.icon
                ? '<img src="' + wrapImageUrl(app.icon, 'icon') + '" alt="" loading="lazy" onerror="this.style.display=\'none\'">'
                : '·';
            var sub = [];
            if (app.author) sub.push(app.author);
            sub.push('v' + (app.installed_version || app.version || '-'));
            if (app.installed) sub.push('已安装');

            html += '<div class="fav-item" data-app-id="' + escapeAttrSafe(app.id) + '" ' +
                'onclick="favItemClick(\'' + app.id + '\')">' +
                '<div class="fav-icon">' + iconHtml + '</div>' +
                '<div class="fav-info">' +
                    '<div class="fav-name">' + escapeHtmlSafe(app.name) + '</div>' +
                    '<div class="fav-sub">' + escapeHtmlSafe(sub.join(' · ')) + '</div>' +
                '</div>' +
                '<button class="fav-remove" title="取消收藏" ' +
                    'onclick="event.stopPropagation();removeFavorite(\'' + app.id + '\');">✕</button>' +
                '</div>';
        });
        container.innerHTML = html;
    } catch (e) {
        console.error('[fav] renderFavorites 异常:', e);
    }
}
window.renderFavorites = renderFavorites;

function favItemClick(appId) {
    try {
        if (typeof jumpToAppDetail === 'function') {
            jumpToAppDetail(appId);
        } else if (typeof openDetail === 'function') {
            openDetail(appId);
        }
    } catch (e) {
        console.error('[fav] favItemClick 异常:', e);
    }
}
window.favItemClick = favItemClick;

function removeFavorite(appId) {
    try {
        if (typeof toggleFavorite !== 'function') return;
        if (typeof isFavorite === 'function' && isFavorite(appId)) {
            toggleFavorite(appId);
        }
        var cardBtn = document.querySelector('.card-fav-btn[data-app-id="' + appId + '"]');
        if (cardBtn) {
            cardBtn.classList.remove('active');
            cardBtn.textContent = '☆';
        }
        if (currentDetailApp && currentDetailApp.id === appId && typeof syncDetailFavoriteBtn === 'function') {
            syncDetailFavoriteBtn(appId);
        }
        renderFavorites();
        if (typeof updateSettingsStats === 'function') updateSettingsStats();
        showToast('已取消收藏', 'success');
    } catch (e) {
        console.error('[fav] removeFavorite 异常:', e);
    }
}
window.removeFavorite = removeFavorite;

function clearAllFavorites() {
    try {
        var favApps = (typeof getFavoriteApps === 'function') ? getFavoriteApps() : [];
        if (favApps.length === 0) return;
        if (!confirm('确定要清空全部 ' + favApps.length + ' 个收藏吗？\n\n此操作不可撤销。')) return;

        var ids = favApps.map(function(a) { return a.id; });
        ids.forEach(function(id) {
            if (typeof isFavorite === 'function' && isFavorite(id)) {
                toggleFavorite(id);
            }
            var cardBtn = document.querySelector('.card-fav-btn[data-app-id="' + id + '"]');
            if (cardBtn) {
                cardBtn.classList.remove('active');
                cardBtn.textContent = '☆';
            }
        });
        if (currentDetailApp && typeof syncDetailFavoriteBtn === 'function' && ids.indexOf(currentDetailApp.id) >= 0) {
            syncDetailFavoriteBtn(currentDetailApp.id);
        }
        renderFavorites();
        if (typeof updateSettingsStats === 'function') updateSettingsStats();
        showToast('已清空收藏', 'success');
    } catch (e) {
        console.error('[fav] clearAllFavorites 异常:', e);
    }
}
window.clearAllFavorites = clearAllFavorites;

async function loadAccelPool() {
    var listEl = document.getElementById('accelPoolList');
    var countEl = document.getElementById('accelPoolCount');
    var metaEl = document.getElementById('accelPoolMeta');
    try {
        var resp = await fetch(API_BASE + '/api/accel-pool', { cache: 'no-store' });
        var data = await resp.json();
        if (!data.success || !data.data) return;
        var d = data.data;

        if (countEl) countEl.textContent = (d.count || 0) + ' 条';
        if (metaEl) {
            if (d.source === 'remote') {
                metaEl.textContent = '服务端下发 · 更新于 ' + (d.updated_at || '未知') +
                    (d.version ? ' · ' + d.version : '') +
                    (d.next_refresh_at ? ' · 下次检查 ' + d.next_refresh_at : '');
            } else {
                metaEl.textContent = '内置兜底（尚未成功从源站拉取，顺序为固定值）';
            }
        }
        if (listEl) {
            if (!d.prefixes || !d.prefixes.length) {
                listEl.textContent = '暂无可用线路';
            } else {
                listEl.innerHTML = d.prefixes.map(function (p, i) {
                    return '<div>' + (i + 1) + '. ' + escapeHtmlSafe(p) + '</div>';
                }).join('');
            }
        }
    } catch (e) {
        console.warn('[accel-pool] 加载失败:', e);
    }
}
window.loadAccelPool = loadAccelPool;

// 手动重新拉取（后端是异步 goroutine，这里轮询几次把结果读回来）
async function refreshAccelPool() {
    if (!confirm('确定要从官方源重新拉取加速线路吗？\n\n会覆盖本地 accelerators_pool.json，顺序由服务端测速结果决定。')) return;
    var btn = document.getElementById('refreshAccelPoolBtn');
    if (btn) { btn.disabled = true; btn.textContent = '拉取中...'; }
    try {
        var resp = await fetch(API_BASE + '/api/accel-pool/refresh', {
            method: 'POST',
            headers: {'Content-Type': 'application/json'}
        });
        var data = await resp.json();
        if (!data.success) {
            showToast(data.message || '刷新失败', 'error');
            return;
        }
        // 服务端 15s 超时，最多等约 12s
        for (var i = 0; i < 4; i++) {
            await new Promise(function (r) { setTimeout(r, 3000); });
            await loadAccelPool();
        }
        showToast('已重新拉取，请看下方顺序', 'success');
    } catch (e) {
        showToast('刷新失败: ' + e.message, 'error');
    } finally {
        if (btn) { btn.disabled = false; btn.textContent = '重新拉取'; }
    }
}
window.refreshAccelPool = refreshAccelPool;

// ★ 新增：问题反馈
function openFeedback(e) {
    if (e) e.preventDefault();
    
    // 抓取页面顶部版本号
    var versionEl = document.getElementById('appVersion');
    var versionText = versionEl ? versionEl.textContent : '未知版本';
    var match = versionText.match(/(\d+\.\d+\.\d+)/);
    var ver = match ? match[1] : versionText.replace(/[^\d.]/g, '').trim();
    
    // 抓取系统架构
    var archEl = document.getElementById('settingsArch');
    var arch = archEl ? archEl.textContent : '未知';
    
    var title = encodeURIComponent('[反馈] 客户端 v' + ver + ' 问题反馈');
    var body = encodeURIComponent(
        '### 问题描述\n' +
        '（请详细描述你遇到的问题）\n\n' +
        '### 复现步骤\n' +
        '1. \n2. \n3. \n\n' +
        '### 环境信息\n' +
        '- 客户端版本：v' + ver + '\n' +
        '- 系统架构：' + arch + '\n' +
        '- 浏览器 UA：' + navigator.userAgent + '\n\n' +
        '### 截图/日志\n' +
        '（如有必要，请在应用详情页点击“导出日志”并附上 txt 文件）'
    );
    
    var url = 'https://gitee.com/hhxs2025/fn-appstores/issues/new?title=' + title + '&body=' + body;
    window.open(url, '_blank', 'noopener');
}
window.openFeedback = openFeedback;

// 工具
function escapeHtmlSafe(s) {
    if (s == null) return '';
    return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;')
        .replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

function escapeAttrSafe(s) {
    if (s == null) return '';
    return String(s).replace(/&/g, '&amp;').replace(/"/g, '&quot;')
        .replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

function _fmtSize(bytes) {
    if (!bytes || bytes <= 0) return '0 B';
    if (bytes < 1024) return bytes + ' B';
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB';
    if (bytes < 1024 * 1024 * 1024) return (bytes / 1024 / 1024).toFixed(1) + ' MB';
    return (bytes / 1024 / 1024 / 1024).toFixed(2) + ' GB';
}

async function loadCacheStats() {
    try {
        var resp = await fetch(API_BASE + '/api/cache/stats', { cache: 'no-store' });
        var data = await resp.json();
        if (!data.success || !data.data) return;
        var d = data.data;

        var el;
        el = document.getElementById('cacheIconCount');
        if (el) el.textContent = (d.icons.count || 0) + ' 个 · ' + _fmtSize(d.icons.size || 0);
        el = document.getElementById('cachePreviewCount');
        if (el) el.textContent = (d.previews.count || 0) + ' 个 · ' + _fmtSize(d.previews.size || 0);
        el = document.getElementById('cacheOtherCount');
        if (el) el.textContent = (d.cache.count || 0) + ' 个 · ' + _fmtSize(d.cache.size || 0);
        el = document.getElementById('cacheTpkCount');
        if (el) el.textContent = (d.tpk.count || 0) + ' 个 · ' + _fmtSize(d.tpk.size || 0);
        el = document.getElementById('cacheTtlHint');
        if (el) el.textContent = '图标/预览图缓存 ' + (d.ttl_days || 30) + ' 天后自动清除';
    } catch (e) {
        console.warn('[cache] 加载缓存统计失败:', e);
    }
}
window.loadCacheStats = loadCacheStats;

async function clearAppCache(type) {
    var typeText = { icons: '图标缓存', previews: '预览图缓存', cache: '其他缓存', tpk: '应用缓存(tpk)' }[type] || type;
    if (!confirm('确定要清空' + typeText + '吗？\n\n清空后界面资源会重新从源站拉取。')) return;
    var btn = document.getElementById('cacheClearBtn-' + type);
    if (btn) { btn.disabled = true; btn.textContent = '清空中...'; }
    try {
        var resp = await fetch(API_BASE + '/api/cache/clear', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ type: type })
        });
        var data = await resp.json();
        if (data.success) {
            showToast(data.message || '已清空', 'success');
        } else {
            showToast(data.message || '清空失败', 'error');
        }
    } catch (e) {
        showToast('清空失败: ' + e.message, 'error');
    } finally {
        if (btn) { btn.disabled = false; btn.textContent = '清空'; }
        loadCacheStats();
    }
}
window.clearAppCache = clearAppCache;

function exportAppCache() {
    // 无窗口被拦截时走 a.click 触发下载
    var a = document.createElement('a');
    a.href = API_BASE + '/api/cache/export';
    a.download = 'fnsoft_tpk_export.zip';
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    showToast('应用缓存导出中...', 'info');
}
window.exportAppCache = exportAppCache;

async function loadPrefetchStatus() {
    var el = document.getElementById('prefetchStatus');
    if (!el) return;
    try {
        var resp = await fetch(API_BASE + '/api/cache/prefetch', { cache: 'no-store' });
        var data = await resp.json();
        if (!data.success || !data.data) return;
        var d = data.data;
        var st = d.last_stat || {};
        if (d.running) {
            el.textContent = '预热中… 共 ' + (st.total || 0) + ' 张';
        } else if (st.total) {
            el.textContent = '上次：命中 ' + (st.hit || 0) + ' / 新拉 ' + (st.fetched || 0) +
                ' / 失败 ' + (st.failed || 0) + '（' + (st.finished_at || '') + '）';
        } else {
            el.textContent = '尚未预热';
        }
    } catch (e) {
        /* 忽略 */
    }
}
window.loadPrefetchStatus = loadPrefetchStatus;

async function startPrefetch() {
    var btn = document.getElementById('prefetchBtn');
    if (btn) { btn.disabled = true; btn.textContent = '预热中...'; }
    try {
        var resp = await fetch(API_BASE + '/api/cache/prefetch', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ scope: 'all' })
        });
        var data = await resp.json();
        showToast(data.message || '已开始预热', data.success ? 'success' : 'error');
        // 后台跑，每 3 秒刷一次状态，最多盯 1 分钟
        for (var i = 0; i < 20; i++) {
            await new Promise(function (r) { setTimeout(r, 3000); });
            await loadPrefetchStatus();
            var el = document.getElementById('prefetchStatus');
            if (el && el.textContent.indexOf('预热中') === -1) break;
        }
        if (typeof loadCacheStats === 'function') loadCacheStats();
    } catch (e) {
        showToast('预热失败: ' + e.message, 'error');
    } finally {
        if (btn) { btn.disabled = false; btn.textContent = '立即预热'; }
    }
}
window.startPrefetch = startPrefetch;
