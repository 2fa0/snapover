(() => {
  const REPO = '2fa0/snapover';
  const LATEST_PAGE = `https://github.com/${REPO}/releases/latest`;
  const FALLBACK_VERSION = 'v0.13.2';
  const REDUCED_MOTION = window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  const i18n = {
    zh: {
      pageTitle: 'Snapover — 在 Mac 上 ⌘C，在 Windows 上 Ctrl+V',
      pageDesc: 'Snapover 是一款使用 Go 与原生控件构建的局域网剪贴板同步工具。支持 macOS 13+ 与 Windows 10/11，文字、截图、文件与整个文件夹直连同步，无需账号，免费开源。',
      skip: '跳到正文',
      'nav.label': '主导航',
      'nav.history': '复制历史',
      'nav.setup': '安装配对',
      'nav.security': '隐私安全',
      'nav.more': '更多功能',
      'theme.toggle': '切换浅色或深色主题',
      'theme.dark': '深色',
      'theme.light': '浅色',
      'hero.meta': '· macOS 13+ / Windows 10/11 · Apache-2.0 开源',
      'hero.title': '在 Mac 上 <kbd>⌘C</kbd>，<br>在 Windows 上 <kbd>Ctrl+V</kbd>。',
      'hero.lead': '文字、截图、文件与整个文件夹。同一局域网配对一次，复制即粘贴。',
      'hero.dlDefault': '下载最新版本',
      'hero.dlMacArm': '下载 macOS 版（Apple Silicon）',
      'hero.dlMacIntel': '下载 macOS 版（Intel）',
      'hero.dlWin': '下载 Windows 版（x64）',
      'hero.allPlatforms': '查看全部安装包',
      'bridge.tabText': '文字与代码',
      'bridge.tabImage': '截图',
      'bridge.tabFolder': '整个文件夹',
      'history.title': '剪贴板历史与快速粘贴',
      'history.desc': '复制过的内容都留在本机。随时唤出搜索，回车直接贴进当前应用。',
      'history.li1': '图片悬停出大图，支持独立窗口缩放与平移',
      'history.li2': '默认保留 1000 条 / 30 天 / 2 GB，置顶条目不自动清理',
      'history.li3': '全部快捷键可在设置里自定义；macOS 快捷粘贴需辅助功能权限',
      'history.tableTitle': '默认快捷键',
      'shortcuts.open': '唤出快速历史',
      'shortcuts.manual': '手动模式下复制并同步',
      'shortcuts.pinned': '粘贴前九个置顶条目',
      'shortcuts.copyOnly': '只写入剪贴板，不直接粘贴',
      'shortcuts.pin': '置顶 / 取消置顶选中条目',
      'shortcuts.del': '删除选中条目',
      'setup.title': '安装与配对，三步开始',
      'setup.macArm': 'macOS 13+，M 系列芯片',
      'setup.macIntel': 'macOS 13+，x86_64 芯片',
      'setup.win': 'Windows 10/11，支持便携模式',
      'setup.s1Title': '两台电脑安装',
      'setup.s1Desc': 'macOS 拖入「应用程序」；Windows 解压运行 <code>Snapover.exe</code>。',
      'setup.s2Title': '核对六位配对码',
      'setup.s2Desc': '同一局域网内点击「配对」，两端核对相同六位码并分别确认。',
      'setup.s3Title': '复制，切过去，粘贴',
      'setup.s3Desc': '以后自动重连，休眠唤醒或切换网络无需重新操作。',
      'setup.noticeSummary': '首次启动遇到系统安全拦截或防火墙提示？',
      'setup.noticeMac': '<strong>macOS：</strong>使用固定自签名证书，尚未经 Apple 公证。首次打开请右键 <code>Snapover.app</code> 选择「打开」，或执行 <code>xattr -cr /Applications/Snapover.app</code>。系统询问「本地网络」权限时请允许。',
      'setup.noticeWin': '<strong>Windows：</strong>尚未进行代码签名，SmartScreen 可选择「更多信息 → 仍要运行」。防火墙需放行入站 TCP <code>47821</code>（自动发现另需 UDP <code>5353</code>），可在「连接设备」页一键添加规则。',
      'security.title': '隐私与安全，默认拉满',
      'security.desc': '不设中转服务器，不收集遥测，数据只留在你的电脑上。',
      'security.i1Title': '点对点 TLS 1.3 直连',
      'security.i1Desc': '首次核对六位校验码，后续校验固定证书指纹，解绑立即断开。',
      'security.i2Title': '自动跳过密码',
      'security.i2Desc': '密码管理器标记的敏感条目不入历史，也不发送。',
      'security.i3Title': '一键隐私模式',
      'security.i3Desc': '开启期间不记录、不收发，关闭后不补发期间内容。',
      'security.i4Title': '纯本地，零遥测',
      'security.i4Desc': '日志不记录剪贴板正文、图片字节或私钥。',
      'limits.summary': '查看默认容量上限与已知限制（文字 1 MB / 图片 20 MB / RDP 说明）',
      'limits.colItem': '项目',
      'limits.colDefault': '默认值',
      'limits.colNote': '说明',
      'limits.r1Item': '文字',
      'limits.r1Note': '可在设置中调整至 1–20 MB',
      'limits.r2Item': '图片',
      'limits.r2Note': '超出后仅留在本机历史',
      'limits.r3Item': '剪贴板文件批次',
      'limits.r3Note': '可调，不影响主动发送大文件',
      'limits.r4Item': '历史存储',
      'limits.r4Note': '超限先清未置顶，置顶永久保留',
      'limits.foot': 'Windows 远程桌面（RDP）请关闭剪贴板共享，避免 rdpclip.exe 覆盖已接收内容；暂不内置公网中继与富文本同步。',
      'more.title': '不止剪贴板：大文件、手机与命令行',
      'more.m1Title': '主动发送大文件',
      'more.m1Desc': '直发对端接收目录，不改剪贴板，支持断点续传且无大小上限。',
      'more.m2Title': '按习惯控制同步',
      'more.m2Desc': '手动同步、暂停、只同步文字、应用黑白名单，独立开关。',
      'more.m3Title': 'Tailscale 跨网络直连',
      'more.m3Desc': '不在同一局域网时，开启 Tailscale 即可继续点对点加密同步。',
      'more.m4Title': 'LocalSend 互通',
      'more.m4Desc': '开启兼容后可直接与附近的 LocalSend 设备互传文件。',
      'more.m5Title': '手机扫码与网页访问',
      'more.m5Desc': '单条 5 分钟扫码分享，或按需开启局域网网页与手机互传。',
      'more.m6Title': '单机模式',
      'more.m6Desc': '仅保留本机历史与快速粘贴，不监听端口也不广播设备。',
      'cli.title': '内置命令行 snapover-cli',
      'cli.desc': '直接复用桌面应用已建立的配对与连接，适合脚本与终端日志推送。',
      'cli.copy': '复制示例',
      'cli.copied': '已复制',
      'cli.foot': '文件落入对端接收目录，文字与图片写入对端剪贴板。',
      'cli.link': '查看命令行指南',
      'compare.summary': '和 Maccy、Ditto、LocalSend 有什么区别？',
      'compare.colNeed': '你的主要需求',
      'compare.colFit': '更合适的选择',
      'compare.r1': '只在一台 Mac 上管理复制历史',
      'compare.r2': '只在一台 Windows 上管理复制历史',
      'compare.r3': '偶尔在手机与电脑之间发文件',
      'compare.r4': '两台电脑摆在同一个桌面，文字、截图、文件、历史、终端高频来回走',
      'closing.title': '在两台电脑上装上 Snapover',
      'closing.desc': '免费开源，Go 原生构建，下载即可使用。',
      'closing.docs': '阅读功能文档',
      'footer.build': '构建与发布',
      'footer.security': '安全反馈',
      'footer.issues': '提交 Issue',
      showcaseAlt: 'Snapover 主界面与快速粘贴面板'
    },
    en: {
      pageTitle: 'Snapover — Copy on Mac with ⌘C, Paste on Windows with Ctrl+V',
      pageDesc: 'Snapover is a native LAN clipboard sync tool built with Go for macOS 13+ and Windows 10/11. Sync text, screenshots, files and whole folders directly over your local network with no account.',
      skip: 'Skip to content',
      'nav.label': 'Main navigation',
      'nav.history': 'History',
      'nav.setup': 'Install',
      'nav.security': 'Privacy',
      'nav.more': 'More',
      'theme.toggle': 'Toggle color theme',
      'theme.dark': 'Dark',
      'theme.light': 'Light',
      'hero.meta': '· macOS 13+ / Windows 10/11 · Apache-2.0 Open Source',
      'hero.title': 'Copy on Mac with <kbd>⌘C</kbd>.<br>Paste on Windows with <kbd>Ctrl+V</kbd>.',
      'hero.lead': 'Text, screenshots, files, and whole folders. Pair once on your LAN, then copy here and paste there.',
      'hero.dlDefault': 'Download Latest',
      'hero.dlMacArm': 'Download for macOS (Apple Silicon)',
      'hero.dlMacIntel': 'Download for macOS (Intel)',
      'hero.dlWin': 'Download for Windows (x64)',
      'hero.allPlatforms': 'All installers',
      'bridge.tabText': 'Text & Code',
      'bridge.tabImage': 'Screenshot',
      'bridge.tabFolder': 'Whole Folder',
      'history.title': 'Clipboard history and quick paste',
      'history.desc': 'Everything you copy stays local. Pull up search and press Enter to paste right into the active app.',
      'history.li1': 'Hover image previews plus a zoomable standalone viewer',
      'history.li2': 'Keeps 1000 items / 30 days / 2 GB; pinned items stay',
      'history.li3': 'All shortcuts are customizable; macOS quick paste needs Accessibility permission',
      'history.tableTitle': 'Default shortcuts',
      'shortcuts.open': 'Open quick history',
      'shortcuts.manual': 'Copy and sync in manual mode',
      'shortcuts.pinned': 'Paste first nine pinned items',
      'shortcuts.copyOnly': 'Write to clipboard without pasting',
      'shortcuts.pin': 'Pin / unpin selected item',
      'shortcuts.del': 'Delete selected item',
      'setup.title': 'Install and pair in three steps',
      'setup.macArm': 'macOS 13+, Apple Silicon',
      'setup.macIntel': 'macOS 13+, Intel x86_64',
      'setup.win': 'Windows 10/11, portable mode supported',
      'setup.s1Title': 'Install on both computers',
      'setup.s1Desc': 'Drag into Applications on macOS; extract and run <code>Snapover.exe</code> on Windows.',
      'setup.s2Title': 'Verify the six-digit code',
      'setup.s2Desc': 'Click Pair on one machine over the same LAN, then confirm the matching code on both.',
      'setup.s3Title': 'Copy, switch, paste',
      'setup.s3Desc': 'Reconnects automatically after sleep or network changes.',
      'setup.noticeSummary': 'Hit a security prompt or firewall block on first launch?',
      'setup.noticeMac': '<strong>macOS:</strong> builds use a fixed self-signed certificate and are not notarized by Apple. Right-click <code>Snapover.app</code> → Open, or run <code>xattr -cr /Applications/Snapover.app</code>. Allow Local Network access when prompted.',
      'setup.noticeWin': '<strong>Windows:</strong> unsigned build, so SmartScreen may require More info → Run anyway. Allow inbound TCP <code>47821</code> (and UDP <code>5353</code> for discovery); the Devices page can add the rule for you.',
      'security.title': 'Private and local by design',
      'security.desc': 'No relay server, zero telemetry, and all data stays on your machines.',
      'security.i1Title': 'Direct TLS 1.3 encryption',
      'security.i1Desc': 'Six-digit code on first pair, pinned certificate afterwards; unpairing revokes trust immediately.',
      'security.i2Title': 'Passwords stay out',
      'security.i2Desc': 'Sensitive items from password managers are never saved or sent.',
      'security.i3Title': 'One-click Privacy Mode',
      'security.i3Desc': 'Pauses recording and sync; turning it off never replays skipped copies.',
      'security.i4Title': 'Local storage, zero telemetry',
      'security.i4Desc': 'Logs never include clipboard text, image bytes, or private keys.',
      'limits.summary': 'View default size limits & known notes (1 MB text / 20 MB image / RDP)',
      'limits.colItem': 'Item',
      'limits.colDefault': 'Default',
      'limits.colNote': 'Notes',
      'limits.r1Item': 'Text',
      'limits.r1Note': 'Adjustable 1–20 MB in Settings',
      'limits.r2Item': 'Images',
      'limits.r2Note': 'Larger images stay in local history only',
      'limits.r3Item': 'Clipboard file batch',
      'limits.r3Note': 'Adjustable; does not affect Send File',
      'limits.r4Item': 'History storage',
      'limits.r4Note': 'Unpinned items prune first; pinned stay',
      'limits.foot': 'Disable clipboard sharing in Windows RDP sessions so rdpclip.exe does not overwrite received items. Internet relaying and rich-text sync are not built in.',
      'more.title': 'Beyond clipboard: large files, phones, and CLI',
      'more.m1Title': 'Send large files on purpose',
      'more.m1Desc': 'Drop straight into the peer folder without touching your clipboard, with resume and no size cap.',
      'more.m2Title': 'Sync on your terms',
      'more.m2Desc': 'Manual sync, pause, text-only, and per-app allow or exclude lists.',
      'more.m3Title': 'Tailscale across networks',
      'more.m3Desc': 'Keep encrypted peer-to-peer sync working across networks when enabled.',
      'more.m4Title': 'LocalSend interop',
      'more.m4Desc': 'Send and receive files with nearby LocalSend devices when enabled.',
      'more.m5Title': 'Phone QR & web access',
      'more.m5Desc': 'Share one item via a 5-minute QR code, or opt into LAN web access from Android and iPhone.',
      'more.m6Title': 'Standalone mode',
      'more.m6Desc': 'Local history and quick paste only, with no listening port or network broadcast.',
      'cli.title': 'Built-in snapover-cli',
      'cli.desc': 'Reuses the desktop app pairing and active connection — ideal for scripts and terminal logs.',
      'cli.copy': 'Copy commands',
      'cli.copied': 'Copied',
      'cli.foot': 'Files land in the peer receiving folder; text and images go to its clipboard.',
      'cli.link': 'Read CLI guide',
      'compare.summary': 'How does it compare to Maccy, Ditto, or LocalSend?',
      'compare.colNeed': 'What you mostly need',
      'compare.colFit': 'Better fit',
      'compare.r1': 'Clipboard history on one Mac',
      'compare.r2': 'Clipboard history on one Windows PC',
      'compare.r3': 'Occasional file transfers between devices',
      'compare.r4': 'Two computers on one desk moving text, screenshots, files, history, and CLI output both ways',
      'closing.title': 'Put Snapover on both computers',
      'closing.desc': 'Free, open source, and natively built with Go.',
      'closing.docs': 'Read feature docs',
      'footer.build': 'Build & Release',
      'footer.security': 'Security',
      'footer.issues': 'Report an Issue',
      showcaseAlt: 'Snapover main window and quick paste panel'
    }
  };

  const demos = {
    text: {
      kind: 'TEXT',
      title: 'https://example.com/docs/sync-protocol',
      zh: {
        caption: '常驻菜单栏与系统托盘，关掉窗口也照常同步。',
        srcMeta: '38 B · Browser',
        dstMeta: '已同步至剪贴板 · 12 ms'
      },
      en: {
        caption: 'Runs quietly in the menu bar or tray, even when closed.',
        srcMeta: '38 B · Browser',
        dstMeta: 'Ready in clipboard · 12 ms'
      }
    },
    image: {
      kind: 'PNG IMAGE',
      title: 'ui-diff-2026-12-28.png',
      zh: {
        caption: '无损 PNG 直传，保留透明通道，不再翻找下载目录。',
        srcMeta: '1920 × 1080 · 420 KB · 含透明通道',
        dstMeta: '已同步至剪贴板 · PNG Alpha 完整'
      },
      en: {
        caption: 'Lossless PNG with alpha intact — nothing left in Downloads.',
        srcMeta: '1920 × 1080 · 420 KB · Alpha',
        dstMeta: 'Ready in clipboard · PNG alpha intact'
      }
    },
    folder: {
      kind: 'FOLDER',
      title: 'demo-app/release-assets/',
      zh: {
        caption: 'Finder 复制、资源管理器粘贴，目录结构与空目录原样落地。',
        srcMeta: '14 个文件 · 3 个子目录 · 6.4 MB',
        dstMeta: '目录结构原样落地 · 直接 Ctrl+V'
      },
      en: {
        caption: 'Copy in Finder, paste in Explorer — nested folders land intact.',
        srcMeta: '14 files · 3 subfolders · 6.4 MB',
        dstMeta: 'Folder tree intact · Ready for Ctrl+V'
      }
    }
  };

  const demoKeys = ['text', 'image', 'folder'];
  let currentLang = detectInitialLang();
  let detectedPlatform = detectPlatform();
  let currentDemo = 'text';
  let bridgeTimers = [];
  let bridgeAutoTimer = null;
  let bridgeHovering = false;

  const releaseLinks = {
    version: FALLBACK_VERSION,
    macArm: LATEST_PAGE,
    macIntel: LATEST_PAGE,
    win: LATEST_PAGE
  };

  function detectInitialLang() {
    const params = new URLSearchParams(window.location.search);
    const q = params.get('lang');
    if (q === 'en' || q === 'zh') return q;
    const saved = localStorage.getItem('snapover_lang');
    if (saved === 'en' || saved === 'zh') return saved;
    const navLang = (navigator.language || '').toLowerCase();
    return navLang.startsWith('zh') ? 'zh' : 'en';
  }

  function detectPlatform() {
    const ua = navigator.userAgent || '';
    const platform = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || '';
    if (/win/i.test(platform) || /windows/i.test(ua)) return 'win';
    if (/mac/i.test(platform) || /macintosh/i.test(ua)) return 'macArm';
    return 'default';
  }

  function moveSegThumb(container) {
    if (!container) return;
    const thumb = container.querySelector('.seg-thumb');
    const active = container.querySelector('.seg-btn.is-active');
    if (!thumb || !active) return;
    thumb.style.width = `${active.offsetWidth}px`;
    thumb.style.transform = `translateX(${active.offsetLeft - 3}px)`;
  }

  function formatKbdCombo(text) {
    return text
      .split(/(\s*\/\s*|\s*–\s*)/)
      .map((part) => (/^\s*(\/|–)\s*$/.test(part) ? part : `<kbd>${part.trim()}</kbd>`))
      .join('');
  }

  function applyShortcutsOS(os) {
    const container = document.getElementById('os-tabs');
    document.querySelectorAll('#os-tabs .seg-btn[data-os]').forEach((btn) => {
      const active = btn.dataset.os === os;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-selected', String(active));
    });
    moveSegThumb(container);
    document.querySelectorAll('.shortcut-row dd').forEach((dd) => {
      const combo = os === 'win' ? dd.dataset.win : dd.dataset.mac;
      if (combo) dd.innerHTML = formatKbdCombo(combo);
    });
  }

  function clearBridgeTimers() {
    bridgeTimers.forEach((id) => window.clearTimeout(id));
    bridgeTimers = [];
  }

  function renderBridgeStatic(key) {
    const item = demos[key] || demos.text;
    const locale = item[currentLang];
    document.getElementById('bridge-caption').textContent = locale.caption;
    document.getElementById('mac-kind').textContent = item.kind;
    document.getElementById('mac-title').textContent = item.title;
    document.getElementById('mac-meta').textContent = locale.srcMeta;
    document.getElementById('win-kind').textContent = item.kind;
    document.getElementById('win-title').textContent = item.title;
    document.getElementById('win-meta').textContent = locale.dstMeta;
  }

  function runBridgeDemo(key) {
    currentDemo = key;
    clearBridgeTimers();

    const tabs = document.getElementById('bridge-tabs');
    document.querySelectorAll('#bridge-tabs .seg-btn[data-demo]').forEach((btn) => {
      const active = btn.dataset.demo === key;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-selected', String(active));
    });
    moveSegThumb(tabs);

    const keyCopy = document.getElementById('key-copy');
    const keyPaste = document.getElementById('key-paste');
    const beam = document.getElementById('wire-beam');
    const winPayload = document.getElementById('win-payload');
    const pasteDone = document.getElementById('paste-done');

    if (REDUCED_MOTION) {
      renderBridgeStatic(key);
      if (pasteDone) pasteDone.classList.add('is-shown');
      return;
    }

    keyCopy.classList.remove('is-pressed');
    keyPaste.classList.remove('is-pressed');
    pasteDone.classList.remove('is-shown');
    beam.classList.remove('is-flying');
    void beam.offsetWidth;

    renderBridgeStatic(key);
    winPayload.classList.add('is-swapping');

    bridgeTimers.push(window.setTimeout(() => {
      keyCopy.classList.add('is-pressed');
    }, 30));

    bridgeTimers.push(window.setTimeout(() => {
      keyCopy.classList.remove('is-pressed');
      beam.classList.add('is-flying');
    }, 210));

    bridgeTimers.push(window.setTimeout(() => {
      keyPaste.classList.add('is-pressed');
      winPayload.classList.remove('is-swapping');
    }, 580));

    bridgeTimers.push(window.setTimeout(() => {
      keyPaste.classList.remove('is-pressed');
      pasteDone.classList.add('is-shown');
    }, 760));
  }

  function scheduleBridgeAuto() {
    if (REDUCED_MOTION) return;
    if (bridgeAutoTimer) window.clearInterval(bridgeAutoTimer);
    bridgeAutoTimer = window.setInterval(() => {
      if (bridgeHovering || document.hidden) return;
      const nextIdx = (demoKeys.indexOf(currentDemo) + 1) % demoKeys.length;
      runBridgeDemo(demoKeys[nextIdx]);
    }, 4600);
  }

  function applyDownloadTargets() {
    const dict = i18n[currentLang];
    const primaryTargets = [
      [document.getElementById('primary-download'), document.getElementById('primary-download-label')],
      [document.getElementById('closing-download'), document.getElementById('closing-download-label')]
    ];
    const macArmCard = document.getElementById('dl-mac-arm');
    const macIntelCard = document.getElementById('dl-mac-intel');
    const winCard = document.getElementById('dl-win');

    if (macArmCard) macArmCard.href = releaseLinks.macArm;
    if (macIntelCard) macIntelCard.href = releaseLinks.macIntel;
    if (winCard) winCard.href = releaseLinks.win;

    [macArmCard, macIntelCard, winCard].forEach((el) => el && el.classList.remove('is-recommended'));

    let href = LATEST_PAGE;
    let label = dict['hero.dlDefault'];
    if (detectedPlatform === 'win') {
      href = releaseLinks.win;
      label = dict['hero.dlWin'];
      if (winCard) winCard.classList.add('is-recommended');
    } else if (detectedPlatform === 'macArm') {
      href = releaseLinks.macArm;
      label = dict['hero.dlMacArm'];
      if (macArmCard) macArmCard.classList.add('is-recommended');
    }

    primaryTargets.forEach(([btn, lbl]) => {
      if (btn) btn.href = href;
      if (lbl) lbl.textContent = label;
    });
  }

  function syncThemeLabel() {
    const label = document.getElementById('theme-label');
    if (!label) return;
    const current = document.documentElement.getAttribute('data-theme');
    const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
    const isDark = current ? current === 'dark' : prefersDark;
    label.textContent = i18n[currentLang][isDark ? 'theme.light' : 'theme.dark'];
  }

  function applyLanguage(lang) {
    currentLang = lang;
    const dict = i18n[lang];
    document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';
    document.title = dict.pageTitle;

    const metaDesc = document.querySelector('meta[name="description"]');
    if (metaDesc) metaDesc.setAttribute('content', dict.pageDesc);

    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const key = el.getAttribute('data-i18n');
      if (dict[key] !== undefined) el.textContent = dict[key];
    });

    document.querySelectorAll('[data-i18n-html]').forEach((el) => {
      const key = el.getAttribute('data-i18n-html');
      if (dict[key] !== undefined) el.innerHTML = dict[key];
    });

    document.querySelectorAll('[data-i18n-aria]').forEach((el) => {
      const key = el.getAttribute('data-i18n-aria');
      if (dict[key] !== undefined) el.setAttribute('aria-label', dict[key]);
    });

    const showcase = document.getElementById('showcase-img');
    if (showcase) {
      showcase.src = lang === 'zh' ? './assets/showcase_zh.png' : './assets/showcase.png';
      showcase.alt = dict.showcaseAlt;
    }

    const suffix = lang === 'zh' ? '' : '_en';
    const docCli = document.getElementById('doc-cli-link');
    const docFeatures = document.getElementById('doc-features-link');
    const footerBuild = document.getElementById('footer-build-link');
    if (docCli) docCli.href = `https://github.com/${REPO}/blob/main/docs/cli${suffix}.md`;
    if (docFeatures) docFeatures.href = `https://github.com/${REPO}/blob/main/docs/features${suffix}.md`;
    if (footerBuild) footerBuild.href = `https://github.com/${REPO}/blob/main/docs/build${suffix}.md`;

    const langLabel = document.querySelector('#lang-toggle .lang-label');
    if (langLabel) langLabel.textContent = lang === 'zh' ? 'EN' : '中文';

    syncThemeLabel();
    applyDownloadTargets();
    renderBridgeStatic(currentDemo);
    window.requestAnimationFrame(() => {
      moveSegThumb(document.getElementById('bridge-tabs'));
      moveSegThumb(document.getElementById('os-tabs'));
    });
  }

  function initTheme() {
    const saved = localStorage.getItem('snapover_theme');
    if (saved === 'light' || saved === 'dark') {
      document.documentElement.setAttribute('data-theme', saved);
    }
    const toggle = document.getElementById('theme-toggle');
    if (!toggle) return;
    toggle.addEventListener('click', () => {
      const current = document.documentElement.getAttribute('data-theme');
      const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
      const isDark = current ? current === 'dark' : prefersDark;
      const next = isDark ? 'light' : 'dark';
      document.documentElement.setAttribute('data-theme', next);
      localStorage.setItem('snapover_theme', next);
      syncThemeLabel();
    });
  }

  function initScrollChoreography() {
    const header = document.getElementById('site-header');
    const updateHeader = () => {
      if (header) header.classList.toggle('is-scrolled', window.scrollY > 8);
    };
    updateHeader();
    window.addEventListener('scroll', updateHeader, { passive: true });

    const revealEls = document.querySelectorAll('[data-reveal]');
    if (REDUCED_MOTION || !('IntersectionObserver' in window)) {
      revealEls.forEach((el) => el.classList.add('is-in'));
    } else {
      const io = new IntersectionObserver(
        (entries) => {
          entries.forEach((entry) => {
            if (entry.isIntersecting) {
              entry.target.classList.add('is-in');
              io.unobserve(entry.target);
            }
          });
        },
        { threshold: 0.08, rootMargin: '0px 0px -32px 0px' }
      );
      revealEls.forEach((el) => io.observe(el));
    }

    const navLinks = Array.from(document.querySelectorAll('.site-nav a[data-section]'));
    const sections = navLinks
      .map((a) => document.getElementById(a.dataset.section))
      .filter(Boolean);
    if ('IntersectionObserver' in window && sections.length) {
      const spy = new IntersectionObserver(
        (entries) => {
          entries.forEach((entry) => {
            if (!entry.isIntersecting) return;
            const id = entry.target.id;
            navLinks.forEach((a) => a.classList.toggle('is-active', a.dataset.section === id));
          });
        },
        { rootMargin: '-35% 0px -55% 0px', threshold: 0 }
      );
      sections.forEach((sec) => spy.observe(sec));
    }
  }

  async function fetchLatestRelease() {
    const cacheKey = 'snapover_latest_release_v1';
    try {
      const cached = sessionStorage.getItem(cacheKey);
      if (cached) {
        const parsed = JSON.parse(cached);
        if (Date.now() - parsed.ts < 5 * 60 * 1000 && parsed.data) {
          applyReleaseData(parsed.data);
          return;
        }
      }
      const res = await fetch(`https://api.github.com/repos/${REPO}/releases/latest`, {
        headers: { Accept: 'application/vnd.github+json' }
      });
      if (!res.ok) return;
      const data = await res.json();
      sessionStorage.setItem(cacheKey, JSON.stringify({ ts: Date.now(), data }));
      applyReleaseData(data);
    } catch {
      // Keep fallback links silently.
    }
  }

  function applyReleaseData(data) {
    if (data && data.tag_name) {
      releaseLinks.version = data.tag_name;
      const versionEl = document.getElementById('release-version');
      if (versionEl) versionEl.textContent = data.tag_name;
    }
    const assets = Array.isArray(data && data.assets) ? data.assets : [];
    for (const asset of assets) {
      const name = String(asset.name || '').toLowerCase();
      const url = asset.browser_download_url;
      if (!url) continue;
      if (name.endsWith('arm64.dmg')) releaseLinks.macArm = url;
      else if (name.endsWith('amd64.dmg')) releaseLinks.macIntel = url;
      else if (name.includes('windows') && name.endsWith('.zip')) releaseLinks.win = url;
    }
    applyDownloadTargets();
  }

  function initControls() {
    const langBtn = document.getElementById('lang-toggle');
    if (langBtn) {
      langBtn.addEventListener('click', () => {
        const next = currentLang === 'zh' ? 'en' : 'zh';
        localStorage.setItem('snapover_lang', next);
        applyLanguage(next);
      });
    }

    document.querySelectorAll('#os-tabs .seg-btn[data-os]').forEach((btn) => {
      btn.addEventListener('click', () => applyShortcutsOS(btn.dataset.os));
    });

    document.querySelectorAll('#bridge-tabs .seg-btn[data-demo]').forEach((btn) => {
      btn.addEventListener('click', () => {
        runBridgeDemo(btn.dataset.demo);
        scheduleBridgeAuto();
      });
    });

    const bridge = document.getElementById('sync-bridge');
    if (bridge) {
      bridge.addEventListener('mouseenter', () => { bridgeHovering = true; });
      bridge.addEventListener('mouseleave', () => { bridgeHovering = false; });
    }

    const copyBtn = document.getElementById('copy-cli');
    const copyText = document.getElementById('copy-cli-text');
    const cliCode = document.getElementById('cli-code');
    if (copyBtn && copyText && cliCode) {
      let copyTimer = null;
      copyBtn.addEventListener('click', async () => {
        try {
          await navigator.clipboard.writeText(cliCode.textContent || '');
          copyBtn.classList.add('is-copied');
          copyText.textContent = i18n[currentLang]['cli.copied'];
          if (copyTimer) window.clearTimeout(copyTimer);
          copyTimer = window.setTimeout(() => {
            copyBtn.classList.remove('is-copied');
            copyText.textContent = i18n[currentLang]['cli.copy'];
          }, 1800);
        } catch {
          // Ignore clipboard write failure on non-secure context.
        }
      });
    }

    window.addEventListener('resize', () => {
      moveSegThumb(document.getElementById('bridge-tabs'));
      moveSegThumb(document.getElementById('os-tabs'));
    });
  }

  initTheme();
  initControls();
  initScrollChoreography();
  applyShortcutsOS(detectedPlatform === 'win' ? 'win' : 'mac');
  applyLanguage(currentLang);
  runBridgeDemo('text');
  scheduleBridgeAuto();
  fetchLatestRelease();
})();
