// ================================================================
// FN软仓 - 应用列表 / 详情 / 安装 (完整无删减版)
// ================================================================

function filterByTag(tag) {
    currentTag = tag;
    document.querySelectorAll('.filter-btn[data-tag]').forEach(function(btn) {
        btn.classList.toggle('active', btn.dataset.tag === tag);
    });
    currentPage = 1;
    renderFilteredApps();
}
window.filterByTag = filterByTag;

function filterByAppType(type) {
    currentAppType = type;
    document.querySelectorAll('.type-filter-btn').forEach(function(btn) {
        btn.classList.toggle('active', btn.dataset.type === type);
    });
    currentPage = 1;
    renderFilteredApps();
}
window.filterByAppType = filterByAppType;

function filterBySource(sourceName) {
    currentSourceFilter = sourceName || 'all';
    currentPage = 1;
    renderFilteredApps();
}
window.filterBySource = filterBySource;

function changeSort() {
    var select = document.getElementById('sortSelect');
    if (!select) return;
    currentSort = select.value || 'default';
    currentPage = 1;
    renderFilteredApps();
}
window.changeSort = changeSort;

function renderFilterButtons() {
    var container = document.getElementById('filterBar');
    if (!container) return;
    var html = '';
    FIXED_TAGS.forEach(function(tag) {
        html += '<button class="filter-btn' + (tag === currentTag ? ' active' : '') + '" data-tag="' + tag + '" onclick="filterByTag(\'' + tag + '\')">' + tag + '</button>';
    });
    container.innerHTML = html;
}

function getUniqueSourceNames() {
    var names = {};
    allAppsData.forEach(function(app) {
        if (app.id === 'fn-appstores-client') return;
        var src = app._source_name || '未知源';
        names[src] = true;
    });
    return Object.keys(names).sort();
}

function updateSourceFilterOptions() {
    var select = document.getElementById('sourceFilterSelect');
    if (!select) return;
    var names = getUniqueSourceNames();
    var html = '<option value="all">全部源</option>';
    names.forEach(function(name) {
        var selected = currentSourceFilter === name ? ' selected' : '';
        html += '<option value="' + name + '"' + selected + '>' + name + '</option>';
    });
    select.innerHTML = html;
}

function sortApps(apps) {
    if (!apps || apps.length <= 1) return apps;
    if (currentSort === 'default') return apps;
    var sorted = apps.slice();
    switch (currentSort) {
        case 'name':
            sorted.sort(function(a, b) {
                var an = String(a.name || '');
                var bn = String(b.name || '');
                if (an === bn) return 0;
                return an < bn ? -1 : 1;
            });
            break;
        case 'author':
            function normAuthor(s) { return String(s == null ? '' : s).trim().replace(/\s+/g, ' '); }
            sorted.sort(function(a, b) {
                var aa = normAuthor(a.author);
                var bb = normAuthor(b.author);
                if (!aa && !bb) return 0;
                if (!aa) return 1;
                if (!bb) return -1;
                var la = aa.toLowerCase();
                var lb = bb.toLowerCase();
                if (la !== lb) return la < lb ? -1 : 1;
                return 0;
            });
            break;
        case 'downloads':
            sorted.sort(function(a, b) { return (b.downloads || 0) - (a.downloads || 0); });
            break;
        case 'updated':
            sorted.sort(function(a, b) {
                var da = String(a.updated_at || '');
                var db = String(b.updated_at || '');
                if (da === db) return 0;
                return da < db ? 1 : -1;
            });
            break;
    }
    return sorted;
}

function getFilteredApps() {
    if (!allAppsData) return [];
    var result = allAppsData.filter(function(app) { return app.id !== 'fn-appstores-client'; });
    var keywordEl = document.getElementById('searchInput');
    if (keywordEl) {
        var keyword = keywordEl.value.toLowerCase().trim();
        if (keyword) {
            result = result.filter(function(app) {
                return (app.name && app.name.toLowerCase().includes(keyword)) ||
                    (app.desc && app.desc.toLowerCase().includes(keyword)) ||
                    (app.author && app.author.toLowerCase().includes(keyword));
            });
        }
    }
    if (currentTag !== '全部') {
        result = result.filter(function(app) {
            var appTags = getTagsArray(app.tags);
            return appTags.some(function(t) { return t === currentTag; });
        });
    }
    if (currentAppType === 'docker') {
        result = result.filter(function(app) {
            if (app.type) {
                var typeLower = String(app.type).toLowerCase();
                if (typeLower === 'docker' || typeLower === '容器') return true;
            }
            var tags = getTagsArray(app.tags);
            return tags.some(function(t) {
                var tl = t.toLowerCase();
                return tl.includes('docker') || tl.includes('容器');
            });
        });
    } else if (currentAppType === 'native') {
        result = result.filter(function(app) {
            if (app.type) {
                var typeLower = String(app.type).toLowerCase();
                if (typeLower === '原生' || typeLower === 'native' || typeLower === '本地') return true;
                if (typeLower === 'docker' || typeLower === '容器') return false;
            }
            var tags = getTagsArray(app.tags);
            return !tags.some(function(t) {
                var tl = t.toLowerCase();
                return tl.includes('docker') || tl.includes('容器');
            });
        });
    }
    if (currentSourceFilter !== 'all') {
        result = result.filter(function(app) {
            return (app._source_name || '未知源') === currentSourceFilter;
        });
    }
    return sortApps(result);
}

function renderFilteredApps() {
    var filtered = getFilteredApps();
    renderApps(filtered);
    var countEl = document.getElementById('appCount');
    if (countEl) countEl.textContent = filtered.length;
    if (typeof updateSettingsStats === 'function') updateSettingsStats();
    // ★ v2.11.2：列表一出来就在后台把全部图标 + 预览图预热进本地缓存
    // （内部 30 分钟节流，重复渲染不会重复请求）
    if (typeof prefetchImages === 'function') prefetchImages('all');
}

function initCarousel(screenshots) {
    var container = document.getElementById('carouselContainer');
    if (!container) return;
    var track = document.getElementById('carouselTrack');
    var dotsContainer = document.getElementById('carouselDots');
    slideCount = screenshots ? screenshots.length : 0;
    currentSlide = 0;
    if (slideCount === 0) { container.style.display = 'none'; return; }
    container.style.display = 'block';
    window._currentScreenshots = screenshots;
    if (track) {
        track.innerHTML = screenshots.map(function(url, index) {
            return '<img src="' + wrapImageUrl(url, 'preview') + '" alt="应用截图" loading="lazy" onerror="this.style.display=\'none\'" onclick="event.stopPropagation();openImageModal(window._currentScreenshots || [], ' + index + ')">';
        }).join('');
    }
    var prevBtn = document.getElementById('carouselPrev');
    var nextBtn = document.getElementById('carouselNext');
    if (prevBtn) prevBtn.classList.toggle('show', slideCount > 1);
    if (nextBtn) nextBtn.classList.toggle('show', slideCount > 1);
    if (dotsContainer) {
        dotsContainer.innerHTML = slideCount > 1 ? screenshots.map(function(_, i) {
            return '<button class="dot' + (i === 0 ? ' active' : '') + '" onclick="goToSlide(' + i + ')"></button>';
        }).join('') : '';
    }
    updateCarousel();
}

function updateCarousel() {
    var track = document.getElementById('carouselTrack');
    if (track) track.style.transform = 'translateX(-' + (currentSlide * 100) + '%)';
    document.querySelectorAll('.carousel-dots .dot').forEach(function(dot, i) {
        dot.classList.toggle('active', i === currentSlide);
    });
}

function carouselPrev() { if (slideCount > 1) { currentSlide = (currentSlide - 1 + slideCount) % slideCount; updateCarousel(); } }
function carouselNext() { if (slideCount > 1) { currentSlide = (currentSlide + 1) % slideCount; updateCarousel(); } }
function goToSlide(index) { currentSlide = index; updateCarousel(); }
window.carouselPrev = carouselPrev; window.carouselNext = carouselNext; window.goToSlide = goToSlide;

function openImageModal(images, index) {
    if (!images || images.length === 0) return;
    imageList = images;
    currentImageIndex = index || 0;
    var img = document.getElementById('modalImage');
    if (!img) return;
    img.src = wrapImageUrl(imageList[currentImageIndex], 'preview');
    var counter = document.getElementById('imageCounter');
    if (counter) counter.textContent = (currentImageIndex + 1) + ' / ' + imageList.length;
    var prevBtn = document.getElementById('imagePrevBtn');
    var nextBtn = document.getElementById('imageNextBtn');
    if (prevBtn) prevBtn.style.display = imageList.length > 1 ? 'flex' : 'none';
    if (nextBtn) nextBtn.style.display = imageList.length > 1 ? 'flex' : 'none';
    var modal = document.getElementById('imageModal');
    if (modal) modal.classList.add('active');
}
function closeImageModal() {
    var modal = document.getElementById('imageModal');
    if (modal) modal.classList.remove('active');
}
function imagePrev() {
    if (imageList.length === 0) return;
    currentImageIndex = (currentImageIndex - 1 + imageList.length) % imageList.length;
    var img = document.getElementById('modalImage');
    if (img) img.src = wrapImageUrl(imageList[currentImageIndex], 'preview');
    var counter = document.getElementById('imageCounter');
    if (counter) counter.textContent = (currentImageIndex + 1) + ' / ' + imageList.length;
}
function imageNext() {
    if (imageList.length === 0) return;
    currentImageIndex = (currentImageIndex + 1) % imageList.length;
    var img = document.getElementById('modalImage');
    if (img) img.src = wrapImageUrl(imageList[currentImageIndex], 'preview');
    var counter = document.getElementById('imageCounter');
    if (counter) counter.textContent = (currentImageIndex + 1) + ' / ' + imageList.length;
}
window.openImageModal = openImageModal; window.closeImageModal = closeImageModal;
window.imagePrev = imagePrev; window.imageNext = imageNext;

document.addEventListener('keydown', function(e) {
    var modal = document.getElementById('imageModal');
    if (!modal || !modal.classList.contains('active')) return;
    if (e.key === 'ArrowLeft') { e.preventDefault(); imagePrev(); }
    if (e.key === 'ArrowRight') { e.preventDefault(); imageNext(); }
    if (e.key === 'Escape') { e.preventDefault(); closeImageModal(); }
});

function openDetail(appId) {
    if (appId === 'fn-appstores-client') {
        switchTab('settings');
        setTimeout(function() { switchSettingTab('system'); }, 300);
        showToast('请在「设置 → 系统」中检查更新', 'info');
        return;
    }
    var app = allAppsData.find(function(a) { return a.id === appId; });
    if (!app) {
        showToast('应用数据不存在，请刷新重试', 'error');
        return;
    }
    // ★ v2.11.2：打开详情时把该应用的图标 + 预览图补进本地缓存（10 分钟节流）
    if (typeof prefetchImages === 'function') prefetchImages('app', appId);

    var appsTab = document.getElementById('tabApps');
    if (!appsTab || !appsTab.classList.contains('active')) {
        window._pendingDetailAppId = appId;
        if (typeof switchTab === 'function') switchTab('apps');
        return;
    }

    currentDetailApp = app;
    var listView = document.getElementById('appsListView');
    var detailView = document.getElementById('appsDetailView');
    if (listView) listView.classList.remove('active');
    if (detailView) { detailView.classList.add('active'); detailView.scrollTop = 0; }

    var iconEl = document.getElementById('detailIcon');
    if (iconEl) iconEl.innerHTML = app.icon ? '<img src="' + wrapImageUrl(app.icon, 'icon') + '" alt="">' : '·';
    var titleEl = document.getElementById('detailTitle');
    if (titleEl) titleEl.textContent = app.name;

    var ratingInline = document.getElementById('detailRatingInline');
    if (ratingInline) {
        if (app.rating_count > 0) { ratingInline.textContent = '★ ' + (app.rating_avg || 0).toFixed(1); ratingInline.style.display = ''; }
        else { ratingInline.style.display = 'none'; }
    }

    var tags = getTagsArray(app.tags);
    var category = tags.length > 0 ? tags[0] : '';
    var sourceName = app._source_id === 'official' ? '🎖️官方' : (app._source_name ? '🎖️三方' : '');
    var parts = [];
    if (category) parts.push(category);
    if (sourceName) parts.push(sourceName);
    var subtitleEl = document.getElementById('detailSubtitle');
    if (subtitleEl) subtitleEl.textContent = parts.join(' · ') || '—';

    document.getElementById('detailMetaAuthor').textContent = app.author || '-';
    document.getElementById('detailMetaVersion').textContent = app.version ? 'v' + app.version : '-';
    document.getElementById('detailMetaSource').textContent = app._source_id === 'official' ? '🎖️官方' : '🎖️三方';
    document.getElementById('detailMetaDownloads').textContent = (app.downloads || 0);
    document.getElementById('detailMetaUpdated').textContent = app.updated_at || '-';
    document.getElementById('detailMetaType').textContent = app.type || '未指定';

    var changelogSection = document.getElementById('detailChangelogSection');
    var changelogEl = document.getElementById('detailChangelog');
    if (changelogEl && changelogSection) {
        var rawText = (app.desc || '').replace(/<[^>]+>/g, '').trim();
        var lines = rawText.split(/\n+/).map(function (s) { return s.trim(); }).filter(function (s) { return s; });
        if (lines.length >= 2) {
            var html = '<ol class="changelog-list">';
            lines.forEach(function (line) { html += '<li>' + line + '</li>'; });
            html += '</ol>';
            changelogEl.innerHTML = html;
            changelogSection.style.display = '';
        } else { changelogSection.style.display = 'none'; }
    }

    var descEl = document.getElementById('detailDesc');
    if (descEl) descEl.innerHTML = app.desc || '暂无描述';

    var btn = document.getElementById('detailInstallBtn');
    if (btn) {
        if (app.installed && app.has_update) {
            btn.textContent = '更新'; btn.className = 'card-btn btn-update'; btn.disabled = false; btn.dataset.action = 'update';
        } else if (app.installed) {
            btn.textContent = '已安装'; btn.className = 'card-btn btn-opened'; btn.disabled = true; btn.dataset.action = 'none';
        } else {
            btn.textContent = '安装'; btn.className = 'card-btn btn-install'; btn.disabled = false; btn.dataset.action = 'install';
        }
        btn.dataset.appId = app.id;
    }

    syncDetailFavoriteBtn(app.id);
    showManageButtons(!!app.installed);
    if (app.installed) {
        refreshDetailRunningState(app.id);
    }

    var repoBtn = document.getElementById('detailRepoBtn');
    if (repoBtn) {
        if (app.repo) { repoBtn.href = app.repo.replace(/\.git$/, '').replace(/\/$/, '') + '/issues'; repoBtn.style.display = 'inline-flex'; }
        else { repoBtn.style.display = 'none'; }
    }

    var scSection = document.getElementById('detailScreenshotsSection');
    if (app.screenshots && app.screenshots.length > 0) {
        if (scSection) scSection.style.display = '';
        initCarousel(app.screenshots);
    } else { if (scSection) scSection.style.display = 'none'; }

    // ★ v2.11.5：评分改用服务端 /api/apps 下发的聚合值，与列表/服务端口径一致
    // （旧版 loadRating 单独请求 /api/rating 并转发到单个源，多源场景下只剩 1 人）
    loadRatingAligned(app);
}
window.openDetail = openDetail;

// ★ v2.11.6：详情页「启动/停止」运行态刷新（轮询）
// 根因：旧的 openDetail 只查一次 /api/app/{id}/status，而装完应用后 Docker
// 容器往往还要几秒才真正进入 running，此时查到的是 false → 误显示「启动」，
// 必须返回列表再进详情（隔了几秒）才变成「停止」。
// 修法：装完/启停后对运行态做轮询重试，直到拿到明确结果或超时。
var _detailStatusPollTimer = null;
function refreshDetailRunningState(appId, opts) {
    opts = opts || {};
    // 每次调用先清掉上一次的轮询，避免多个 interval 叠加
    if (_detailStatusPollTimer) { clearInterval(_detailStatusPollTimer); _detailStatusPollTimer = null; }

    var maxTries = opts.maxTries || 16;        // 默认最多 ~24 秒（16 × 1500ms）
    var intervalMs = opts.intervalMs || 1500;
    var tries = 0;
    var stopped = false;

    function stop() {
        stopped = true;
        if (_detailStatusPollTimer) { clearInterval(_detailStatusPollTimer); _detailStatusPollTimer = null; }
    }

    function updateBtn(running) {
        if (!currentDetailApp || currentDetailApp.id !== appId) return;
        var startBtn = document.getElementById('detailStartBtn');
        var stopBtn = document.getElementById('detailStopBtn');
        if (!startBtn || !stopBtn) return;
        if (running) { startBtn.style.display = 'none'; stopBtn.style.display = ''; }
        else { startBtn.style.display = ''; stopBtn.style.display = 'none'; }
    }

    function probe() {
        if (stopped) return;
        // 用户已离开该详情页 → 停止轮询
        if (!currentDetailApp || currentDetailApp.id !== appId) { stop(); return; }

        fetch(API_BASE + '/api/app/' + encodeURIComponent(appId) + '/status', { cache: 'no-store' })
            .then(function (r) { return r.json(); })
            .then(function (d) {
                if (stopped) return;
                if (d && d.success && d.running === true) {
                    updateBtn(true);
                    stop();                       // 拿到运行态，停止轮询
                    return;
                }
                // running=false：可能是容器还没起来，继续轮询；用尽次数才认作真的停止
                updateBtn(false);
                tries++;
                if (tries >= maxTries) stop();
            })
            .catch(function () {
                if (stopped) return;
                tries++;                          // 网络失败也计数，避免无限轮询
                if (tries >= maxTries) stop();
            });
    }

    probe();
    if (!stopped) _detailStatusPollTimer = setInterval(probe, intervalMs);
}
window.refreshDetailRunningState = refreshDetailRunningState;

// ★ v2.11.5：评分展示与服务端口径对齐
// 服务端 APIApps 已按 app_id 从 stats.db 聚合出 rating_avg / rating_count 并下发，
// 这里直接取 currentDetailApp 上的这两个字段展示，避免单独请求 /api/rating
// 转发到单源后人数变 1、与服务端后台统计对不上的问题。
// 仅当列表未带评分字段时才回退到单独查询一次。
function loadRatingAligned(app) {
    var stars = document.querySelectorAll('#ratingStars .star');
    var info = document.getElementById('ratingInfo');
    var myHint = document.getElementById('myRatingHint');
    if (!stars.length || !info) return;
    var appId = app && app.id;
    if (!appId) return;

    var myRating = (typeof getMyRating === 'function') ? getMyRating(appId) : 0;
    var avg = Number(app && app.rating_avg) || 0;
    var count = Number(app && app.rating_count) || 0;

    stars.forEach(function (s) { s.classList.remove('active', 'hover'); });

    if (myHint) {
        if (myRating > 0) {
            myHint.textContent = '你已评分：' + myRating + ' 星（点击星星可修改）';
            myHint.className = 'my-rating-hint show';
        } else {
            myHint.className = 'my-rating-hint';
            myHint.textContent = '';
        }
    }

    var shown = myRating > 0 ? myRating : Math.round(avg);
    stars.forEach(function (s, i) { if (i < shown) s.classList.add('active'); });

    if (count > 0) {
        info.className = 'rating-info';
        info.textContent = avg.toFixed(1) + ' 分 · ' + count + ' 人评分';
        return;
    }

    // 列表未带评分字段：回退单独查询（兼容旧服务端）
    info.className = 'rating-info loading';
    info.textContent = '加载中...';
    fetch(API_BASE + '/api/rating/' + appId)
        .then(function (r) { return r.json(); })
        .then(function (data) {
            if (data && data.success && data.data) {
                var a = data.data.rating_avg || 0;
                var c = data.data.rating_count || 0;
                if (c > 0) {
                    info.className = 'rating-info';
                    info.textContent = a.toFixed(1) + ' 分 · ' + c + ' 人评分';
                    if (myRating === 0) {
                        stars.forEach(function (s, i) { if (i < Math.round(a)) s.classList.add('active'); });
                    }
                } else {
                    info.className = 'rating-info';
                    info.textContent = '暂无评分，点击星星评分';
                }
            } else {
                info.className = 'rating-info';
                info.textContent = '暂无评分';
            }
        })
        .catch(function () {
            info.className = 'rating-info error';
            info.textContent = '加载失败';
        });
}
window.loadRatingAligned = loadRatingAligned;

function backToAppsList() {
    var listView = document.getElementById('appsListView');
    var detailView = document.getElementById('appsDetailView');
    if (detailView) detailView.classList.remove('active');
    if (listView) listView.classList.add('active');
    currentDetailApp = null;
}
window.backToAppsList = backToAppsList;

function detailInstall() {
    var btn = document.getElementById('detailInstallBtn');
    if (!btn) return;
    if (btn.dataset.action === 'none') { showToast('应用已安装', 'info'); return; }
    if (btn.dataset.action === 'update') updateApp(btn.dataset.appId);
    else installApp(btn.dataset.appId);
}
window.detailInstall = detailInstall;

function jumpToAppDetail(appId) {
    var appsTab = document.getElementById('tabApps');
    if (!appsTab || !appsTab.classList.contains('active')) {
        window._pendingDetailAppId = appId;
        switchTab('apps');
        return;
    }
    backToAppsList();
    setTimeout(function () { openDetail(appId); }, 30);
}
window.jumpToAppDetail = jumpToAppDetail;

function syncDetailFavoriteBtn(appId) {
    var btn = document.getElementById('detailFavBtn');
    var icon = document.getElementById('detailFavIcon');
    var text = document.getElementById('detailFavText');
    if (!btn || !icon || !text) return;
    var isFav = (typeof isFavorite === 'function') && isFavorite(appId);
    btn.dataset.appId = appId;
    if (isFav) { btn.classList.add('active'); icon.textContent = '★'; text.textContent = '已收藏'; }
    else { btn.classList.remove('active'); icon.textContent = '☆'; text.textContent = '收藏'; }
}
window.syncDetailFavoriteBtn = syncDetailFavoriteBtn;

function toggleDetailFavorite() {
    if (!currentDetailApp || typeof toggleFavorite !== 'function') return;
    var nowFav = toggleFavorite(currentDetailApp.id);
    syncDetailFavoriteBtn(currentDetailApp.id);
    var cardBtn = document.querySelector('.card-fav-btn[data-app-id="' + currentDetailApp.id + '"]');
    if (cardBtn) cardBtn.classList.toggle('active', nowFav);
    showToast(nowFav ? '已收藏' : '已取消收藏', 'success');
    var panel = document.getElementById('spanel-favorites');
    if (panel && panel.classList.contains('active') && typeof window.renderFavorites === 'function') window.renderFavorites();
    if (typeof updateSettingsStats === 'function') updateSettingsStats();
}
window.toggleDetailFavorite = toggleDetailFavorite;

function toggleCardFavorite(appId) {
    if (!appId || typeof toggleFavorite !== 'function') return;
    var nowFav = toggleFavorite(appId);
    var btn = document.querySelector('.card-fav-btn[data-app-id="' + appId + '"]');
    if (btn) { btn.classList.toggle('active', nowFav); btn.textContent = nowFav ? '★' : '☆'; }
    if (currentDetailApp && currentDetailApp.id === appId) syncDetailFavoriteBtn(appId);
    showToast(nowFav ? '已收藏' : '已取消收藏', 'success');
    var panel = document.getElementById('spanel-favorites');
    if (panel && panel.classList.contains('active') && typeof window.renderFavorites === 'function') window.renderFavorites();
    if (typeof updateSettingsStats === 'function') updateSettingsStats();
}
window.toggleCardFavorite = toggleCardFavorite;

function renderApps(apps) {
    var grid = document.getElementById('appGrid');
    if (!grid) return;
    if (!apps || apps.length === 0) {
        grid.innerHTML = '<div class="empty-state"><div class="icon">·</div><p>暂无符合条件的应用</p></div>';
        return;
    }
    grid.innerHTML = apps.map(function(app) {
        var btnHtml = '';
        if (app.installed && app.has_update) {
            btnHtml = '<button class="card-btn btn-update" id="installBtn-' + app.id + '" onclick="event.stopPropagation();updateApp(\'' + app.id + '\')">更新</button>';
        } else if (app.installed) {
            btnHtml = '<button class="card-btn btn-opened" disabled>已安装</button>';
        } else {
            btnHtml = '<button class="card-btn btn-install" id="installBtn-' + app.id + '" onclick="event.stopPropagation();installApp(\'' + app.id + '\')">安装</button>';
        }

        var ratingHtml = app.rating_count > 0 ? '<span class="rating-inline" title="' + (app.rating_avg || 0).toFixed(1) + ' 分">★ ' + (app.rating_avg || 0).toFixed(1) + '</span>' : '';
        var tags = getTagsArray(app.tags);
        var category = tags.length > 0 ? tags[0] : '';
        var sourceName = app._source_id === 'official' ? '🎖️官方' : (app._source_name ? '🎖️三方' : '');
        var parts = [];
        if (category) parts.push(category);
        if (sourceName) parts.push(sourceName);
        var subtitle = parts.join(' · ');

        var updateDot = (app.installed && app.has_update) ? '<span class="update-dot"></span>' : '';
        var favActive = (typeof isFavorite === 'function' && isFavorite(app.id)) ? ' active' : '';

        return '<div class="app-card" id="card-' + app.id + '" onclick="openDetail(\'' + app.id + '\')">' +
            '<button class="card-fav-btn' + favActive + '" data-app-id="' + app.id + '" onclick="event.stopPropagation();toggleCardFavorite(\'' + app.id + '\');">' + (favActive ? '★' : '☆') + '</button>' +
            '<div class="card-icon">' + (app.icon ? '<img src="' + wrapImageUrl(app.icon, 'icon') + '" loading="lazy" alt="">' : '·') + '</div>' +
            '<div class="card-info">' +
                '<div class="card-name">' + app.name + ratingHtml + updateDot + '</div>' +
                (subtitle ? '<div class="card-subtitle">' + subtitle + '</div>' : '') +
            '</div>' +
            '<div class="card-action" onclick="event.stopPropagation();">' + btnHtml + '</div>' +
            '</div>';
    }).join('');
}

async function loadApps() {
    if (_loadingApps) return;
    _loadingApps = true;
    var cachedData = readAppsCache();
    if (cachedData && cachedData.length > 0) {
        allAppsData = cachedData;
        setTimeout(function () {
            renderFilterButtons(); renderFilteredApps();
            var badge = document.getElementById('statusBadge');
            if (badge) {badge.textContent = '缓存'; badge.className = 'badge cached';}
            if (typeof updateSourceFilterOptions === 'function') updateSourceFilterOptions();
            if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();
            _loadingApps = false;
        }, 100);
        loadAppsFromServer(true);
        return;
    }
    await loadAppsFromServer(false);
}
window.loadApps = loadApps;

async function loadAppsFromServer(silent) {
    try {
        var controller = new AbortController();
        setTimeout(function () {controller.abort();}, 30000);
        var resp = await fetch(API_BASE + '/api/apps', {signal: controller.signal});
        
        if (resp.status === 429) {
            var data = await resp.json();
            if (!silent) showToast(data.message, 'warning');
            startCooldown(data.retry_after || 30);
            _loadingApps = false;
            return;
        }
        if (!resp.ok) throw new Error('HTTP ' + resp.status);
        var data = await resp.json();
        
        if (data.success) {
            // ★ 防呆保护：如果服务端返回空列表，但本地原本有数据，说明断网或源站挂了
            if (data.data.length === 0 && allAppsData.length > 0) {
                if (!silent) showToast('源站网络异常，已保留本地数据', 'warning');
                var badge = document.getElementById('statusBadge');
                if (badge) {badge.textContent = '离线缓存'; badge.className = 'badge error';}
                _loadingApps = false;
                return;
            }

            if (data.data.length > 0) {
                allAppsData = data.data;
                renderFilterButtons(); currentPage = 1; renderFilteredApps(); writeAppsCache(allAppsData);
                if (!silent) {
                    var badge = document.getElementById('statusBadge');
                    if (badge) {badge.textContent = '在线'; badge.className = 'badge connected';}
                    updateLastRefreshTime();
                }
                if (typeof updateSourceFilterOptions === 'function') updateSourceFilterOptions();
                if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();

                loadInstalledVersions().then(function() {
                    renderFilteredApps();
                    if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();
                    var devTab = document.getElementById('tabDevelopers');
                    if (devTab && devTab.classList.contains('active') && typeof renderDevelopers === 'function') renderDevelopers();
                });
            } else if (!silent) {
                // 如果原本就没数据且服务端也返回空
                var grid = document.getElementById('appGrid');
                if (grid) grid.innerHTML = '<div class="empty-state"><div class="icon">⚠️</div><p>暂无应用，请添加有效源或点击刷新</p></div>';
            }
        }
    } catch (e) {
        if (e.name !== 'AbortError') {
            var fallbackData = readAppsCache();
            if (fallbackData && fallbackData.length > 0) {
                allAppsData = fallbackData;
                renderFilterButtons(); renderFilteredApps();
                if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();
                if (!silent) showToast('使用离线缓存（网络异常）', 'warning');
            } else if (!silent) {
                showToast('加载失败: ' + e.message, 'error');
                var grid = document.getElementById('appGrid');
                if (grid) grid.innerHTML = '<div class="empty-state"><div class="icon">⚠️</div><p>加载失败，请点击右上角「刷新」重试</p></div>';
            }
        }
    } finally { _loadingApps = false; }
}

function restoreAppsView() {
    try {
        var cachedData = readAppsCache();
        if (cachedData && cachedData.length > 0) {
            allAppsData = cachedData;
            renderFilterButtons(); renderFilteredApps();
            var badge = document.getElementById('statusBadge');
            if (badge) {badge.textContent = '缓存'; badge.className = 'badge cached';}
            if (typeof updateSourceFilterOptions === 'function') updateSourceFilterOptions();
            return;
        }
    } catch (e) {}
    if (allAppsData && allAppsData.length > 0) {
        renderFilteredApps();
        if (typeof updateSourceFilterOptions === 'function') updateSourceFilterOptions();
        return;
    }
    loadApps();
}
window.restoreAppsView = restoreAppsView;

async function loadInstalledVersions() {
    try {
        var installedApps = await acGetInstalledApps(true);
        var installedMap = {};
        installedApps.forEach(function(app) {
            var name = app.appName || app.name || app.app_name;
            if (name) installedMap[name] = app.version || app.installedVersion || "";
        });

        var now = Date.now();
        allAppsData.forEach(function (app) {
            if (app._justInstalledAt && now - app._justInstalledAt < 30000) return;
            if (installedMap[app.id] !== undefined) {
                app.installed = true;
                app.installed_version = installedMap[app.id];
                app.has_update = app.installed_version && app.version && compareVersions(app.version, app.installed_version) > 0;
            } else {
                app.installed = false;
                app.has_update = false;
            }
        });
        writeAppsCache(allAppsData);
        _installedLoaded = true;
    } catch (e) { console.warn('获取已安装版本失败:', e); }
}

function updateLastRefreshTime() {
    var el = document.getElementById('lastRefresh');
    if (el) el.textContent = '上次刷新: ' + new Date().toLocaleTimeString();
}

// ================================================================
// ★ 核心改动：右上角刷新，强刷并防断网清空
// ★ v2.11.1：不再在请求前清空本地缓存！2.11.0 先 clearAppsCache() 再请求，
// 一旦刷新失败/源站临时不可达，localStorage 缓存已被清空，页面一刷新就
// "一片白板"。现在改为拿到新数据成功后才清旧缓存再写入。
// ================================================================
async function refreshApps() {
    var btn = document.getElementById('refreshBtn');
    var badge = document.getElementById('statusBadge');
    if (!btn || !badge) return;
    if (refreshCooldown || btn.disabled) {showToast('请稍后再试', 'warning'); return;}

    btn.disabled = true; btn.textContent = '刷新中...'; badge.textContent = '加载中'; badge.className = 'badge loading';
    try {
        // 发送 POST 强刷请求
        var resp = await fetch(API_BASE + '/api/refresh', {method: 'POST', headers: {'Content-Type': 'application/json'}});
        var data = await resp.json();
        if (resp.status === 429) {
            showToast(data.message, 'warning'); startCooldown(data.retry_after || 30);
            badge.textContent = '限流中'; badge.className = 'badge error'; return;
        }
        if (data.success) {
            // ★ 防呆保护：刷新拿回空数据，但本地有缓存，保留并提示
            if (data.data.length === 0 && allAppsData.length > 0) {
                showToast('源站网络异常，已保留本地数据', 'warning');
                badge.textContent = '离线'; badge.className = 'badge error';
                btn.disabled = false; btn.textContent = '刷新';
                return;
            }

            allAppsData = data.data;
            // ★ v2.11.1：拿到新数据后才清旧缓存（公告/推送等一并清），随后写入新缓存
            if (typeof clearAppsCache === 'function') {
                clearAppsCache();
            }
            renderFilterButtons(); currentPage = 1; renderFilteredApps(); writeAppsCache(allAppsData);
            showToast(data.message, 'success'); updateLastRefreshTime();
            badge.textContent = '在线'; badge.className = 'badge connected';
            if (typeof updateSourceFilterOptions === 'function') updateSourceFilterOptions();
            
            // ★ 顺手把轮播图也强制刷新一下
            if (typeof loadHome === 'function') loadHome(true);

            loadInstalledVersions().then(function() {
                renderFilteredApps();
                if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();
                var devTab2 = document.getElementById('tabDevelopers');
                if (devTab2 && devTab2.classList.contains('active') && typeof renderDevelopers === 'function') renderDevelopers();
            });
        } else {
            showToast('刷新失败: ' + data.message, 'error'); badge.textContent = '失败'; badge.className = 'badge error';
        }
    } catch (e) {
        showToast('刷新失败: ' + e.message, 'error'); badge.textContent = '错误'; badge.className = 'badge error';
    } finally {
        startCooldown(REFRESH_COOLDOWN); btn.disabled = false; btn.textContent = '刷新';
    }
}
window.refreshApps = refreshApps;

function startCooldown(seconds) {
    var btn = document.getElementById('refreshBtn');
    if (!btn) return;
    refreshCooldown = true;
    var remaining = seconds;
    if (refreshTimer) clearInterval(refreshTimer);
    btn.classList.add('cooldown');
    refreshTimer = setInterval(function () {
        remaining--;
        if (remaining <= 0) {
            clearInterval(refreshTimer); refreshTimer = null; refreshCooldown = false;
            btn.disabled = false; btn.textContent = '刷新'; btn.classList.remove('cooldown');
        } else { btn.textContent = remaining + 's'; }
    }, 1000);
}

async function doOfficialInstallOrUpdate(appId, isUpdate) {
    var btn = document.getElementById('installBtn-' + appId);
    if (btn) { btn.disabled = false; btn.textContent = isUpdate ? '更新' : '安装'; }

    var app = allAppsData.find(function(a) { return a.id === appId; });
    if (!app) { showToast('未找到应用数据', 'error'); return; }

    var urls = app.download_urls || [];
    if (urls.length === 0 && app.download_url) urls = [app.download_url];
    if (urls.length === 0) { showToast('获取下载地址失败', 'error'); return; }

    if (typeof showInstallModal === 'function') showInstallModal(appId, app.name + (isUpdate ? '（更新）' : ''), app.version, app.icon);
    updateInstallButtonUI(appId, 'installing');

    try {
        // ★ 修改点：在 body 中加上了 platform，供服务端计数使用
        var dlResp = await fetch(API_BASE + '/api/download', {
            method: 'POST', headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({ app_id: appId, platform: app.platform || '', urls: urls })
        });
        var dlData = await dlResp.json();
        if (!dlData.success) throw new Error(dlData.message || '启动下载失败');
        var taskId = dlData.task_id;

        var fpkPath = null;
        while (true) {
            await new Promise(r => setTimeout(r, 1000));
            var stResp = await fetch(API_BASE + '/api/download/status?task_id=' + taskId);
            var stData = await stResp.json();
            if (!stData.success) throw new Error(stData.message || '查询下载进度失败');

            var mappedProgress = (stData.progress || 0) * 0.4;
            if (typeof updateInstallModalProgress === 'function') {
                updateInstallModalProgress({ 
                    app_id: appId, 
                    msg: stData.msg, 
                    progress: mappedProgress, 
                    stage: 'download',
                    url_host: stData.url_host,
                    speed_str: stData.speed_str,
                    downloaded: stData.downloaded,
                    total: stData.total
                });
            }

            if (stData.status === 'done') { 
                fpkPath = stData.path; 
                if (typeof updateInstallModalProgress === 'function') {
                    updateInstallModalProgress({ app_id: appId, msg: '正在检查依赖环境...', progress: 40, stage: 'extract' });
                }
                break; 
            }
            else if (stData.status === 'error') { throw new Error(stData.msg || '下载失败'); }
        }

        try {
            var mfResp = await fetch(API_BASE + '/api/read-manifest', {
                method: 'POST', headers: {'Content-Type': 'application/json'},
                body: JSON.stringify({ path: fpkPath })
            });
            var mfData = await mfResp.json();
            if (mfData.success && mfData.dependencies && mfData.dependencies.length > 0) {
                var installedApps = await acGetInstalledApps(true);
                var installedNames = installedApps.map(function(a) { return a.appName || a.name; });
                
                var missing = [];
                mfData.dependencies.forEach(function(dep) {
                    if (installedNames.indexOf(dep) === -1) {
                        missing.push(dep);
                    }
                });

                if (missing.length > 0) {
                    throw new Error('MISSING_DEP:' + missing[0]);
                }
            }
        } catch (checkErr) {
            if (checkErr.message.startsWith('MISSING_DEP:')) {
                throw checkErr;
            }
            console.warn('依赖预检失败，继续走官方安装', checkErr);
        }

        // ★ 判定应用类型，供安装进度文案分流（Docker 提镜像/容器，native 用中性描述）
        var appTypeLower = String(app.type || '').toLowerCase();
        var appTagsLower = (typeof getTagsArray === 'function' ? getTagsArray(app.tags) : [])
            .map(function(t) { return String(t).toLowerCase(); });
        var isDockerApp = appTypeLower === 'docker' || appTypeLower === '容器' ||
            appTagsLower.some(function(t) { return t.indexOf('docker') !== -1 || t.indexOf('容器') !== -1; });

        await runOfficialInstallFlow(appId, fpkPath, {
            baseProgress: 40,
            maxProgress: 100,
            isDocker: isDockerApp,
            onProgress: function(p) {
                if (typeof updateInstallModalProgress === 'function') {
                    updateInstallModalProgress({ app_id: appId, msg: p.msg, progress: p.progress, stage: p.stage });
                }
            },
            onWizard: function(appName, version, items) {
                return new Promise(function(resolve) {
                    if (typeof showOfficialWizard === 'function') showOfficialWizard(appName, version, items, resolve);
                    else resolve(null);
                });
            }
        });

        if (typeof setInstallModalResult === 'function') setInstallModalResult(true, '安装成功');
        updateInstallButtonUI(appId, 'installed');
        showToast(app.name + ' 安装/更新成功', 'success');
        
        app.installed = true; app.installed_version = app.version; app.has_update = false; app._justInstalledAt = Date.now();
        if (currentDetailApp && currentDetailApp.id === appId) {
            currentDetailApp.installed = true;
            currentDetailApp.installed_version = app.version;
            currentDetailApp.has_update = false;
        }
        writeAppsCache(allAppsData);

        // ★ v2.11.6：安装成功后立刻刷新当前详情页，让「启动/卸载/配置修复」等
        // 管理按钮马上出现；并对运行态做轮询，等 Docker 容器真正起来后自动切到
        // 「停止」，不必先返回列表再重新进入。
        if (currentDetailApp && currentDetailApp.id === appId) {
            setTimeout(function () {
                openDetail(appId);
                if (typeof refreshDetailRunningState === 'function') {
                    refreshDetailRunningState(appId, { maxTries: 20, intervalMs: 1500 });
                }
            }, 300);
        }

        setTimeout(function() {
            loadInstalledVersions().then(function() {
                renderFilteredApps();
                if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();
            });
        }, 1500);

    } catch (e) {
        if (e.message === 'USER_CANCELLED') {
            updateInstallButtonUI(appId, isUpdate ? 'update' : 'idle');
            if (typeof closeInstallModal === 'function') closeInstallModal();
            showToast('已取消安装', 'info');
            return;
        }

        var errMsg = e.message || '';

        // ★ v2.11.5：端口占用兜底识别。飞牛各阶段报错文案不一，前面几层已尽量翻译，
        // 这里再兜一层：只要错误信息命中端口冲突特征，就给明确中文指引，
        // 不再把英文 dockerd 原文或纯错误码直接 toast 给用户（那样看起来像「没提示」）。
        if (typeof isPortConflictError === 'function' && isPortConflictError(errMsg)) {
            if (typeof closeInstallModal === 'function') closeInstallModal();
            updateInstallButtonUI(appId, isUpdate ? 'update' : 'idle');
            var portTip = typeof portConflictMessage === 'function' ? portConflictMessage(errMsg) :
                '端口被占用导致容器无法启动，请在向导里换成未被使用的端口后重试。';
            if (typeof setInstallModalResult === 'function') setInstallModalResult(false, portTip);
            showToast(portTip, 'error');
            return;
        }

        if (errMsg.startsWith('MISSING_DEP:')) {
            var depName = errMsg.replace('MISSING_DEP:', '');
            if (typeof closeInstallModal === 'function') closeInstallModal();
            updateInstallButtonUI(appId, isUpdate ? 'update' : 'idle');
            if (typeof showMissingDepModal === 'function') showMissingDepModal(depName);
            else showToast('缺少依赖：' + depName + '，请先在应用中心安装', 'error');
            return;
        }
        
        if (errMsg.includes('依赖') || errMsg.includes('is not installed') || errMsg.includes('Required application')) {
            var match = errMsg.match(/Required application \[(.*?)\] is not installed/);
            var depName = match ? match[1] : '未知组件';
            if (typeof closeInstallModal === 'function') closeInstallModal();
            updateInstallButtonUI(appId, isUpdate ? 'update' : 'idle');
            if (typeof showMissingDepModal === 'function') showMissingDepModal(depName);
            else showToast('缺少依赖：' + depName + '，请先在应用中心安装', 'error');
            return;
        }

        if (errMsg.includes('16005') || errMsg.includes('底层安装脚本执行失败')) {
            if (typeof closeInstallModal === 'function') closeInstallModal();
            updateInstallButtonUI(appId, isUpdate ? 'update' : 'idle');
            var descText = app.desc || '';
            var depMatch = descText.match(/(?:需先安装|依赖|请先安装)\s*([a-zA-Z0-9_\-\s]+)/);
            if (depMatch && depMatch[1]) {
                var guessDep = depMatch[1].trim();
                if (typeof showMissingDepModal === 'function') showMissingDepModal(guessDep);
                else showToast('安装失败：可能缺少 ' + guessDep, 'error');
            } else {
                showToast('安装失败：请检查飞牛系统日志或应用说明', 'error');
            }
            return;
        }

        if (typeof setInstallModalResult === 'function') setInstallModalResult(false, errMsg);
        updateInstallButtonUI(appId, isUpdate ? 'update' : 'idle');
        showToast(errMsg, 'error');
    }
}

function installApp(appId) {
    if (appId === 'fn-appstores-client') { showToast('请到「设置 → 系统」中安装更新', 'info'); switchTab('settings'); setTimeout(function() {switchSettingTab('system');}, 300); return; }
    doOfficialInstallOrUpdate(appId, false);
}
window.installApp = installApp;

function updateApp(appId) {
    if (appId === 'fn-appstores-client') { showToast('请到「设置 → 系统」中检查更新', 'info'); switchTab('settings'); setTimeout(function() {switchSettingTab('system');}, 300); return; }
    if (!confirm('确定要更新该应用吗？')) return;
    doOfficialInstallOrUpdate(appId, true);
}
window.updateApp = updateApp;

function showManageButtons(installed) {
    var ids = ['detailStopBtn', 'detailStartBtn', 'detailRestartBtn', 'detailUninstallBtn', 'detailDiagnoseBtn', 'detailRepairBtn', 'detailBackupBtn', 'detailRestoreBtn'];
    ids.forEach(function(id) {
        var el = document.getElementById(id);
        if (el) el.style.display = installed ? '' : 'none';
    });
}
window.showManageButtons = showManageButtons;

async function manageApp(action, appId) {
    if (!appId) return;
    var actionText = { stop: '停止', start: '启动', restart: '重启', uninstall: '卸载', repair: '修复' }[action] || action;
    var btnMap = { stop: 'detailStopBtn', start: 'detailStartBtn', restart: 'detailRestartBtn', uninstall: 'detailUninstallBtn', repair: 'detailRepairBtn' };

    var appName = currentDetailApp ? (currentDetailApp.name || appId) : appId;

    if (action === 'uninstall') {
        // ★ v2.11.7：卸载 = 飞牛官方 API 优先 + 后端 CLI 兜底。
        // 官方真实接口（抓包确认）：GET uninstall/info → POST uninstall/start
        //   body: { appName, customParameters:[{key:'wizard_data_action',value:'keep'|'delete'}], language }
        // 向导由 runOfficialUninstallFlow 内部按 info 返回的 wizardContent 动态渲染。
        // 官方失败（或应用仍未消失）时才调后端 /api/app/{id}/uninstall 兜底，
        // 兜底文案保持中性，不再出现"兼容方式/官方卸载未成功/受阻"等字样。
        if (typeof showInstallModal === 'function') {
            showInstallModal(appId, appName + '（卸载）', '', currentDetailApp ? currentDetailApp.icon : '');
        }

        var refreshAfterUninstall = function () {
            if (typeof clearInstalledAppsCache === 'function') clearInstalledAppsCache();
            if (currentDetailApp) { currentDetailApp.installed = false; }
            var appInList = allAppsData.find(function(a) { return a.id === appId; });
            if (appInList) { appInList.installed = false; appInList.has_update = false; }
            if (typeof writeAppsCache === 'function') writeAppsCache(allAppsData);
            renderFilteredApps();
            if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();
            if (typeof updateSettingsStats === 'function') updateSettingsStats();
        };
        var finishOk = function (tip) {
            if (typeof setInstallModalResult === 'function') setInstallModalResult(true, '卸载成功');
            showToast(tip, 'success');
            refreshAfterUninstall();
            setTimeout(function() { if (typeof backToAppsList === 'function') backToAppsList(); }, 800);
        };

        var finalDelete = false;
        var officialRemoved = false;
        var officialErr = null;

        // 官方向导回调：按 info 返回的 wizardContent 动态渲染，拿到用户选择
        var wizardCb = function (name, version, wizContent) {
            return new Promise(function (resolve) {
                if (typeof showOfficialWizard === 'function') {
                    showOfficialWizard(name, version || '', wizContent, function (answer) {
                        if (answer) {
                            finalDelete = String(answer.wizard_data_action || 'keep') === 'delete';
                        }
                        resolve(answer);
                    }, { titleSuffix: ' - 卸载向导', submitText: '确认卸载' });
                } else {
                    resolve({ wizard_data_action: 'keep' });
                }
            });
        };

        if (typeof runOfficialUninstallFlow === 'function') {
            try {
                officialRemoved = await runOfficialUninstallFlow(appId, {
                    onProgress: function (p) {
                        if (typeof updateInstallModalProgress === 'function') {
                            updateInstallModalProgress({ app_id: appId, msg: p.msg, progress: p.progress, stage: p.stage || 'install' });
                        }
                    },
                    onWizard: wizardCb
                });
            } catch (e) {
                officialErr = (e && e.message) ? e.message : String(e);
                if (officialErr === 'USER_CANCELLED') return; // 用户在向导里取消
                console.warn('[卸载] 官方接口未成功，转入后端卸载流程:', officialErr);
            }
        }

        if (officialRemoved) {
            finishOk(appName + (finalDelete ? ' 已卸载（数据已清除）' : ' 已卸载（数据已保留）'));
            return;
        }

        // 官方接口失败 / 应用仍未消失 → 后端 CLI 兜底（中性文案）
        if (typeof updateInstallModalProgress === 'function') {
            updateInstallModalProgress({ app_id: appId, msg: '正在完成卸载，请稍候...', progress: 82, stage: 'install' });
        }
        try {
            var resp = await fetch(API_BASE + '/api/app/' + encodeURIComponent(appId) + '/uninstall', { method: 'POST' });
            var data = await resp.json();
            if (data.success) {
                finishOk(appName + ' 已卸载');
            } else {
                if (typeof setInstallModalResult === 'function') setInstallModalResult(false, data.message || '卸载失败，请到飞牛应用中心手动卸载');
                showToast(data.message || '卸载失败，请到飞牛应用中心手动卸载', 'error');
            }
        } catch (err) {
            if (typeof setInstallModalResult === 'function') setInstallModalResult(false, '卸载失败: ' + err.message);
            showToast('卸载失败: ' + err.message, 'error');
        }
        return;
    }

    var allBtns = ['detailStopBtn', 'detailStartBtn', 'detailRestartBtn', 'detailUninstallBtn', 'detailDiagnoseBtn', 'detailRepairBtn', 'detailBackupBtn', 'detailRestoreBtn'];
    var origText = {};
    allBtns.forEach(function(id) {
        var b = document.getElementById(id);
        if (b) { b.disabled = true; origText[id] = b.textContent; }
    });
    var self = document.getElementById(btnMap[action]);
    if (self) self.textContent = actionText + '中...';

    showToast(actionText + '中，请稍候...', 'info');

    try {
        var resp = await fetch(API_BASE + '/api/app/' + encodeURIComponent(appId) + '/' + action, {
            method: 'POST', headers: {'Content-Type': 'application/json'}
        });
        var data = await resp.json();

        if (data.success) {
            showToast(data.message || (actionText + '成功'), 'success');
            setTimeout(function() {
                if (currentDetailApp && currentDetailApp.id === appId) {
                    openDetail(appId);
                    // start/restart 后容器需要几秒才 running；stop 后也要确认真的停了。轮询到底。
                    if (typeof refreshDetailRunningState === 'function') {
                        refreshDetailRunningState(appId, { maxTries: 16, intervalMs: 1500 });
                    }
                }
            }, 500);
            if (typeof updateHomeQuickCards === 'function') updateHomeQuickCards();
        } else { showToast(data.message || (actionText + '失败'), 'error'); }
    } catch (e) { showToast(actionText + '失败: ' + e.message, 'error'); }
    finally {
        allBtns.forEach(function(id) {
            var b = document.getElementById(id);
            if (b) { b.disabled = false; if (origText[id] !== undefined) b.textContent = origText[id]; }
        });
    }
}
window.manageApp = manageApp;

function stopApp() { if (currentDetailApp) manageApp('stop', currentDetailApp.id); }
function startApp() { if (currentDetailApp) manageApp('start', currentDetailApp.id); }
function restartApp() { if (currentDetailApp) manageApp('restart', currentDetailApp.id); }
function uninstallApp() { if (currentDetailApp) manageApp('uninstall', currentDetailApp.id); }
function repairApp() { if (currentDetailApp) manageApp('repair', currentDetailApp.id); }
window.stopApp = stopApp; window.startApp = startApp; window.restartApp = restartApp; window.uninstallApp = uninstallApp; window.repairApp = repairApp;

function downloadDiagnostics() {
    if (!currentDetailApp) return;
    var url = API_BASE + '/api/diagnostics?app_id=' + encodeURIComponent(currentDetailApp.id);
    var a = document.createElement('a'); a.href = url; a.download = 'diagnose_' + currentDetailApp.id + '.txt';
    document.body.appendChild(a); a.click(); document.body.removeChild(a);
    if (typeof showToast === 'function') showToast('诊断报告已开始下载', 'success');
}
window.downloadDiagnostics = downloadDiagnostics;

function backupApp() {
    if (!currentDetailApp) return;
    var url = API_BASE + '/api/app/' + encodeURIComponent(currentDetailApp.id) + '/backup';
    var a = document.createElement('a'); a.href = url;
    document.body.appendChild(a); a.click(); document.body.removeChild(a);
    if (typeof showToast === 'function') showToast('已开始下载配置备份', 'success');
}
window.backupApp = backupApp;

function triggerRestoreSelect() {
    var fileInput = document.getElementById('restoreFileInput');
    if (fileInput) { fileInput.value = ''; fileInput.click(); }
}
window.triggerRestoreSelect = triggerRestoreSelect;

async function restoreApp(event) {
    if (!currentDetailApp) return;
    var file = event.target.files[0];
    if (!file || !file.name.endsWith('.zip')) { showToast('请选择 .zip 格式的备份文件', 'warning'); return; }
    if (!confirm('确定要恢复此配置吗？\n\n当前应用的配置将被覆盖，且应用会重启。')) return;

    var fd = new FormData(); fd.append('file', file);
    showToast('正在上传并恢复配置...', 'info');
    try {
        var resp = await fetch(API_BASE + '/api/app/' + encodeURIComponent(currentDetailApp.id) + '/restore', { method: 'POST', body: fd });
        var data = await resp.json();
        if (data.success) {
            showToast(data.message || '恢复成功', 'success');
            setTimeout(function() { if (currentDetailApp) openDetail(currentDetailApp.id); }, 1000);
        } else { showToast(data.message || '恢复失败', 'error'); }
    } catch (e) { showToast('恢复失败: ' + e.message, 'error'); }
}
window.restoreApp = restoreApp;