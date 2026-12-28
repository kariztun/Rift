// Bilingual dictionary (English LTR / Persian RTL) and input normalizers for the control panel.
// Safe to import in Node (testdata/store_test.mjs) as well as browsers.

const LS_KEY = 'panel-lang';

function safeGet(k) {
  try { return typeof localStorage !== 'undefined' ? localStorage.getItem(k) : null; } catch (e) { return null; }
}
function safeSet(k, v) {
  try { if (typeof localStorage !== 'undefined') localStorage.setItem(k, v); } catch (e) {}
}

export function langNow() {
  const v = safeGet(LS_KEY);
  return v === 'fa' ? 'fa' : 'en';
}

export function isRTL() {
  return langNow() === 'fa';
}

export function setLang(l) {
  const next = l === 'fa' ? 'fa' : 'en';
  safeSet(LS_KEY, next);
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.lang = next;
    document.documentElement.dir = next === 'fa' ? 'rtl' : 'ltr';
  }
  if (typeof dispatchEvent !== 'undefined' && typeof Event !== 'undefined') {
    dispatchEvent(new Event('langchange'));
  }
  return next;
}

export function initLang() {
  const l = langNow();
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.lang = l;
    document.documentElement.dir = l === 'fa' ? 'rtl' : 'ltr';
  }
  return l;
}

// Convert Persian (۰-۹) and Arabic-Indic (٠-٩) digits -> ASCII 0-9, strip bidi marks & spaces.
export function normDigits(s) {
  return String(s || '')
    .replace(/[\u200B-\u200F\u202A-\u202E\uFEFF]/g, '')
    .replace(/[\u06F0-\u06F9]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x06F0 + 48))
    .replace(/[\u0660-\u0669]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x0660 + 48))
    .replace(/[\s-]+/g, '');
}

// Normalize confirmation phrases (Persian/Arabic digits -> ASCII, trim, lowercase).
export function normConfirm(s) {
  return String(s || '')
    .replace(/[\u200B-\u200F\u202A-\u202E\uFEFF]/g, '')
    .replace(/[\u06F0-\u06F9]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x06F0 + 48))
    .replace(/[\u0660-\u0669]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x0660 + 48))
    .trim()
    .toLowerCase();
}

const DICT = {
  en: {
    overview: 'Overview', tunnels: 'Tunnels', servers: 'Servers', traffic: 'Traffic',
    jobs: 'Jobs', activity: 'Activity', settings: 'Settings',
    quickActions: 'Quick actions', signOut: 'Sign out',
    lightTheme: 'Light theme', darkTheme: 'Dark theme',
    live: 'Live', reconnecting: 'Reconnecting',
    signInTitle: 'Sign in',
    signInSub: 'Private control panel for this server and paired exits.',
    username: 'Username', password: 'Password',
    loginLimit: '5 tries, then a 15 min wait',
    twoStepTitle: 'Two-step code',
    twoStepSub: 'Enter the 6 digits from your authenticator app.',
    recoveryCode: 'Recovery code',
    useRecovery: 'Use a recovery code instead',
    use6Digit: 'Use the 6-digit code',
    back: '← Back',
    entryServer: 'Entry server', exitServer: 'Exit server', mixedServer: 'Entry & exit server',
    online: 'Online', offline: 'Down', degraded: 'Degraded',
    sumTunnels: 'Tunnels', sumServers: 'Servers', sumConns: 'Conns', sumCarriers: 'Carriers',
    uptimeTitle: 'Uptime & throughput',
    quotaUsed: 'Quota used', quotaLeft: 'left', quotaOf: 'of',
    liveJobs: 'Live jobs', allJobs: 'All jobs',
    earthView: 'Earth view', mapView: '2D map', allTunnels: 'All tunnels',
    legend1: 'Arc pulse = live throughput',
    legend2: 'Pin glow = regional link health',
    latencyTitle: 'Tunnel latency',
    trafficToday: 'Traffic today',
    running: 'Running', stopped: 'Stopped', checking: 'Checking', lossy: 'Lossy',
    noTunnelsTitle: 'No tunnel yet',
    noTunnelsSub: 'Pair an exit server and create your first tunnel to bring the globe alive.',
    newTunnel: 'New tunnel', addServer: 'Add exit server',
    restart: 'Restart', stop: 'Stop', start: 'Start', delete: 'Delete',
    cancel: 'Cancel', close: 'Close', save: 'Save', confirm: 'Confirm',
    typeToConfirm: 'Type {name} to confirm',
    ready: '✓ Ready', waiting: 'Waiting',
    normHint: 'Persian/Arabic digits (۰-۹), extra spaces, and letter case are normalized automatically. Press Enter when ready.',
    lastLinkWarn: 'This is the last active link to {host}. After deleting it, {host} can only be managed from its own console.',
    alsoDeleteTwin: 'Also delete {twin} on {host} (timeout-safe)',
    language: 'Language', languageDesc: 'Interface language and reading direction.',
    english: 'English', persian: 'فارسی',
    speedTest: 'Speed test', runTest: 'Run test', more: 'More',
    entryHub: 'Entry hub',
    noJobsYet: 'No jobs yet.',
    done: 'Done', failed: 'Failed', inspect: 'Inspect',
    updateAvail: 'Version {v} is out', updateBtn: 'Update',
    deletePermanently: 'Delete permanently',
    portsLabel: 'ports',
    // Tunnels Split Command Deck
    filterAll: 'All', filterHealthy: 'Healthy', filterAttention: 'Attention', filterStopped: 'Stopped',
    findTunnelPh: 'Find tunnel, carrier, or port…',
    activeTunnelsSub: '{up} of {total} active',
    noLinkSub: 'No link',
    portsRefused: 'Ports refused',
    carrierLabel: 'Carrier', directionLabel: 'Direction', exitLabel: 'Exit', entryLabel: 'Entry',
    uptime24h: 'Uptime · 24h', latencyLabel: 'Latency', throughputLabel: 'Throughput',
    downloadLabel: 'Download', uploadLabel: 'Upload', lossLabel: 'Loss', todayLabel: 'Today',
    avgLabel: 'Avg', peakLabel: 'Peak', nowLabel: 'Now',
    liveSpeed: 'Live speed (5 min)',
    connsLabel: 'Conns', shareQuota: 'Share & quota',
    openFullTools: 'All tools', tunnelSettings: 'Settings',
    allowRefused: 'Allow {ports}', refusedBanner: 'The exit server refuses port {ports}. Allowing needs no restart.',
    showAllPorts: 'Show all {n} ports', showTopPorts: 'Show top 8',
    noPortsYet: 'No ports configured.',
    addPortPh: '443, 8443:443, 51820/udp',
    addBtn: 'Add',
    addLeg: 'Add leg',
    reverseLabel: 'reverse', directLabel: 'direct',
    linkDetails: 'Carrier & route',
    logsTitle: 'Live log', logsWarnings: 'Warnings', logsAll: 'All',
    copyLog: 'Copy',
    autoTune: 'Auto tune', testCarriers: 'Test carriers', whySlow: 'Why slow?',
    noMatchFilter: 'No tunnels match this filter.',
    last24h: 'last 24 h',
    noOutages: 'No outages', outagesCount: '{n} outages', outageOne: '1 outage',
    downFor: 'Down for {d}',
    viewDeck: 'Deck', viewLive: 'Tunnel', viewSettings: 'Settings',
    // Servers Fleet Boxes
    fleetEntry: 'Entry', fleetExit: 'Exit', fleetMixed: 'Mixed',
    serversSub: '{online} of {total} online',
    latestVer: 'Latest', updateAvailShort: 'Update {v}',
    checkUpdates: 'Check updates', addExitServer: 'Add exit server',
    updateAllBtn: 'Update all',
    cpuLabel: 'CPU', memLabel: 'Memory', diskLabel: 'Disk', netLabel: 'Network', swapLabel: 'Swap',
    engineMode: 'Engine', singleProc: 'Single process', perUnitProc: 'Per-unit services',
    linksLabel: 'Links', procsBtn: 'Processes', backupBtn: 'Back up',
    openBtn: 'Open', telemetry24h: '24h Telemetry',
    collectingSamples: 'Collecting telemetry samples — first line appears within 2 minutes.',
    noExitYet: 'No exit server paired yet',
    noExitDesc: 'Pair an exit server using its token to manage tunnels, updates, and backups together.',
    serverSwitches: 'Host switches',
    restartEngineTitle: 'Restart needed', restartEngineDesc: 'Tunnels still run the previous version.',
    singleEngineTitle: 'Single-process engine', singleEngineDesc: 'Runs all tunnels in one daemon for lower RAM.',
    fastNetTitle: 'Fast network mode', fastNetDesc: 'BBR congestion control and 64 MB socket buffers.',
    iranOnlyTitle: 'Iranian users only', iranOnlyDesc: 'Firewall restricts user ports to Iranian IPs.',
    nightlyOptTitle: 'Nightly carrier check', nightlyOptDesc: 'Re-tests auto tunnels and switches when faster.',
    turnOn: 'Turn on', undoBtn: 'Undo', allowAll: 'Allow all', runNow: 'Run now',
    backupsTitle: 'Backups', backupsSub: 'settings & keys', backupNow: 'Back up now',
    restoreFile: 'Restore file', scheduleBtn: 'Schedule', dropHint: 'or drop a backup archive here',
    noBackupsYet: 'No backups yet. Create one to save tunnel settings and keys.',
    scheduledTag: 'scheduled', uploadedTag: 'uploaded', manualTag: 'manual',
    pairingTitle: 'Pairing',
    // Traffic Spatial Bandwidth Deck
    periodToday: 'Today', period7d: '7 days', period30d: '30 days',
    totalTransfer: 'Total transfer', downUpSplit: 'Down / Up split',
    peakRate: 'Peak speed', avgPerDay: 'Daily average',
    usualDay: 'usual {v}',
    availabilityLabel: 'Availability',
    showDeleted: 'Show deleted ({n})', hideDeleted: 'Hide deleted ({n})',
    bandwidthTimeline: 'Bandwidth timeline',
    shareByTunnel: 'Share by tunnel',
    peakHeatmap: 'Peak hours heatmap',
    peakHeatmapSub: '7 days × 2 h',
    topPorts: 'Top ports', topPortsSub: 'all time',
    benchmarksTitle: 'Speed benchmarks', benchmarksSub: 'latest runs',
    outagesTitle: 'Outages', outagesSub: '30 days',
    noOutages30d: 'No outages recorded in 30 days.',
    noSpeedTestsYet: 'No speed tests yet.',
    noTrafficData: 'No traffic data for this window yet.',
    noPortData: 'No port has carried traffic yet.',
    allTime: 'all time',
    bestLabel: 'Best', medianLabel: 'Median', lowestLabel: 'Lowest',
    lowLabel: 'Low', highLabel: 'High',
    uptimeStripTitle: 'Uptime',
    // Jobs Operations Deck
    jobsSubtitle: 'Every test, tune, update, and backup — inspect live logs or past runs.',
    filterSpeed: 'Speed', filterTest: 'Carriers', filterTune: 'Tune', filterOther: 'Other', filterFailed: 'Failed',
    jobsRunningKpi: 'Running', jobsDoneKpi: 'Completed', jobsFailedKpi: 'Failed', jobsTotalKpi: 'Total',
    comingUp: 'Automation schedule', runsByItself: 'runs automatically', schedulesBtn: 'Schedules',
    pickJobPrompt: 'Select a job on the left to inspect its output.',
    noJobsMatch: 'No jobs match this filter.',
    jobSpeedSched: 'Speed test (all tunnels)', jobBackupSched: 'Server backup', jobCertSched: 'Certificate renewal',
    dueNow: 'due now', offLabel: 'off',
    // Activity Timeline
    activitySubtitle: 'Outages, system alerts, and every change made in this panel.',
    filterProblems: 'Problems', filterChanges: 'Changes',
    actOpenAlerts: 'Open alerts', actOutages24h: 'Outages (24h)', actChangesToday: 'Changes today', actHealthScore: '24h health',
    needsYouTitle: 'Action center', allNominalTitle: 'All systems nominal', allNominalSub: 'Zero open alerts across tunnels and paired hosts.',
    detailsBtn: 'Details', showMoreBtn: 'Show more',
    noProblemsRecord: 'No problems on record.', nothingHappened: 'Nothing has happened yet.',
    couldNotLoadActivity: 'Could not load activity log.', retryBtn: 'Try again',
    tunnelHealth24h: '24h tunnel health', outages30d: '30-day outages', latestJobsTitle: 'Recent jobs',
    // Settings Console
    settingsSubtitle: 'Access control, panel endpoint, TLS certificate, alert thresholds, and preferences.',
    secAccount: 'Account', secPanel: 'Panel address', secCert: 'Certificate',
    secSchedules: 'Alerts & schedules', secLook: 'This browser', secAll: 'Show all',
    secStatusOn: '2FA on', secStatusOff: '2FA off',
    secStatusOk: 'Valid', secStatusWarn: 'Expiring', secStatusBad: 'Expired',
    secStatusHidden: 'Protected',
    signedInSessions: 'Active sessions', signOutEverywhere: 'Sign out everywhere',
    showAllSessions: 'Show all {n}', hereBadge: 'This device',
    panelName: 'Panel name', panelAddress: 'Secret endpoint', panelAllow: 'IP allowlist',
    showBtn: 'Show', hideBtn: 'Hide', changeBtn: 'Change', limitBtn: 'Limit',
    issuedFor: 'Issued for', issuedBy: 'Issued by', validUntil: 'Valid until', expiredLabel: 'Expired',
    fingerprintLabel: 'Fingerprint', renewNow: 'Renew now', whatWentWrong: 'What went wrong',
    downloadCa: 'Download CA certificate',
    alertRulesTitle: 'Alert thresholds', automationTitle: 'Automated tasks',
    themeLabel: 'Theme', themeDesc: 'Stored in this browser only.',
    calLabel: 'Persian calendar', calDesc: 'Show Jalali dates like 2 Dey 1405.',
    notifyLabel: 'Browser notifications', notifyDesc: 'Push alert banner while this tab stays open.',
    aboutLabel: 'Version & source',
    savedLabel: 'Saved',
    // Shared status
    unreachable: 'Unreachable',
    backLabel: 'Back',
    restartAll: 'Restart all',
    startAll: 'Start all',
    stopAll: 'Stop all',
    hoursLabel: 'h',
  },
  fa: {
    overview: 'نمای کلی', tunnels: 'تانل‌ها', servers: 'سرورها', traffic: 'ترافیک',
    jobs: 'عملیات', activity: 'رویدادها', settings: 'تنظیمات',
    quickActions: 'دسترسی سریع', signOut: 'خروج',
    lightTheme: 'تم روشن', darkTheme: 'تم تیره',
    live: 'زنده', reconnecting: 'اتصال مجدد',
    signInTitle: 'ورود به پنل',
    signInSub: 'کنترل پنل اختصاصی برای مدیریت این سرور و سرورهای خارج جفت‌شده.',
    username: 'نام کاربری', password: 'رمز عبور',
    loginLimit: '۵ تلاش، سپس ۱۵ دقیقه توقف',
    twoStepTitle: 'کد تایید دوعاملی',
    twoStepSub: 'کد ۶ رقمی برنامه احراز هویت را وارد کنید.',
    recoveryCode: 'کد بازیابی',
    useRecovery: 'استفاده از کد بازیابی',
    use6Digit: 'استفاده از کد ۶ رقمی',
    back: '→ بازگشت',
    entryServer: 'سرور ورودی', exitServer: 'سرور خارج', mixedServer: 'سرور ترکیبی',
    online: 'آنلاین', offline: 'قطع', degraded: 'ناپایدار',
    sumTunnels: 'تانل', sumServers: 'سرور', sumConns: 'اتصال', sumCarriers: 'کریر',
    uptimeTitle: 'پایداری و سرعت کل',
    quotaUsed: 'سهمیه مصرفی', quotaLeft: 'باقی‌مانده', quotaOf: 'از',
    liveJobs: 'عملیات زنده', allJobs: 'همه عملیات',
    earthView: 'نمای کره زمین', mapView: 'نقشه دوبعدی', allTunnels: 'همه تانل‌ها',
    legend1: 'ضربان کمان = سرعت لحظه‌ای تانل',
    legend2: 'درخشش نقطه = سلامت اتصال منطقه',
    latencyTitle: 'تاخیر تانل‌ها',
    trafficToday: 'ترافیک امروز',
    running: 'متصل', stopped: 'متوقف', checking: 'در حال بررسی', lossy: 'افت بسته',
    noTunnelsTitle: 'هنوز تانلی ساخته نشده',
    noTunnelsSub: 'یک سرور خارج را جفت کنید و اولین تانل خود را بسازید تا کره زمین زنده شود.',
    newTunnel: 'تانل جدید', addServer: 'افزودن سرور خارج',
    restart: 'ری‌استارت', stop: 'توقف', start: 'شروع', delete: 'حذف',
    cancel: 'انصراف', close: 'بستن', save: 'ذخیره', confirm: 'تایید',
    typeToConfirm: 'برای تایید عبارت {name} را بنویسید',
    ready: '✓ آماده', waiting: 'در انتظار تایید',
    normHint: 'ارقام فارسی/عربی (۰-۹)، فاصله‌های اضافه و حروف بزرگ/کوچک خودکار اصلاح می‌شوند. پس از تایید، Enter کار می‌کند.',
    lastLinkWarn: 'این آخرین لینک فعال به {host} است. پس از حذف، مدیریت {host} فقط از کنسول خودش ممکن است.',
    alsoDeleteTwin: 'نسخه متناظر {twin} روی {host} هم حذف شود (با تایم‌اوت ایمن)',
    language: 'زبان پنل', languageDesc: 'زبان رابط کاربری و جهت چیدمان صفحه.',
    english: 'English', persian: 'فارسی',
    speedTest: 'تست سرعت', runTest: 'شروع تست', more: 'بیشتر',
    entryHub: 'سرور ورودی',
    noJobsYet: 'هنوز عملیاتی ثبت نشده.',
    done: 'انجام شد', failed: 'ناموفق', inspect: 'بررسی',
    updateAvail: 'نسخه {v} منتشر شده', updateBtn: 'آپدیت',
    deletePermanently: 'حذف نهایی',
    portsLabel: 'پورت',
    // Tunnels Split Command Deck
    filterAll: 'همه', filterHealthy: 'سالم', filterAttention: 'نیازمند بررسی', filterStopped: 'متوقف',
    findTunnelPh: 'جستجوی تانل، کریر یا پورت…',
    activeTunnelsSub: '{up} از {total} فعال',
    noLinkSub: 'بدون لینک',
    portsRefused: 'پورت مسدود',
    carrierLabel: 'کریر', directionLabel: 'مسیر', exitLabel: 'خارج', entryLabel: 'ورودی',
    uptime24h: 'پایداری · ۲۴ ساعت', latencyLabel: 'تاخیر', throughputLabel: 'سرعت کل',
    downloadLabel: 'دانلود', uploadLabel: 'آپلود', lossLabel: 'افت بسته', todayLabel: 'امروز',
    avgLabel: 'میانگین', peakLabel: 'اوج', nowLabel: 'اکنون',
    liveSpeed: 'سرعت لحظه‌ای (۵ دقیقه)',
    connsLabel: 'اتصال', shareQuota: 'سهمیه و محدودیت',
    openFullTools: 'همه ابزارها', tunnelSettings: 'تنظیمات',
    allowRefused: 'باز کردن {ports}', refusedBanner: 'سرور خارج پورت {ports} را مسدود کرده. باز کردن بدون ری‌استارت انجام می‌شود.',
    showAllPorts: 'نمایش همه {n} پورت', showTopPorts: 'نمایش ۸ پورت اول',
    noPortsYet: 'هنوز پورتی ثبت نشده.',
    addPortPh: '443, 8443:443, 51820/udp',
    addBtn: 'افزودن',
    addLeg: 'افزودن مسیر',
    reverseLabel: 'ریورس', directLabel: 'مستقیم',
    linkDetails: 'کریر و مسیر اتصال',
    logsTitle: 'لاگ زنده', logsWarnings: 'هشدارها', logsAll: 'همه',
    copyLog: 'کپی',
    autoTune: 'تیون خودکار', testCarriers: 'تست کریرها', whySlow: 'چرا کنده؟',
    noMatchFilter: 'تانلی با این فیلتر پیدا نشد.',
    last24h: '۲۴ ساعت اخیر',
    noOutages: 'بدون قطعی', outagesCount: '{n} قطعی', outageOne: '۱ قطعی',
    downFor: 'قطع به مدت {d}',
    viewDeck: 'نمای اصلی', viewLive: 'تانل', viewSettings: 'تنظیمات',
    // Servers Fleet Boxes
    fleetEntry: 'ورودی', fleetExit: 'خارج', fleetMixed: 'ترکیبی',
    serversSub: '{online} از {total} آنلاین',
    latestVer: 'به‌روز', updateAvailShort: 'آپدیت {v}',
    checkUpdates: 'بررسی آپدیت', addExitServer: 'افزودن سرور خارج',
    updateAllBtn: 'آپدیت همه',
    cpuLabel: 'پردازنده', memLabel: 'حافظه', diskLabel: 'دیسک', netLabel: 'شبکه', swapLabel: 'سواپ',
    engineMode: 'موتور', singleProc: 'تک‌پردازه', perUnitProc: 'سرویس مجزا',
    linksLabel: 'لینک‌ها', procsBtn: 'پردازش‌ها', backupBtn: 'بکاپ',
    openBtn: 'جزئیات', telemetry24h: 'تله‌متری ۲۴ ساعته',
    collectingSamples: 'در حال ثبت نمونه‌ها — اولین نمودار تا ۲ دقیقه آینده نمایش داده می‌شود.',
    noExitYet: 'هنوز سرور خارج جفت نشده',
    noExitDesc: 'یک سرور خارج با توکن جفت‌سازی اضافه کنید تا تانل‌ها، آپدیت و بکاپ را یکجا مدیریت کنید.',
    serverSwitches: 'کلیدهای سرور',
    restartEngineTitle: 'نیاز به ری‌استارت', restartEngineDesc: 'تانل‌ها هنوز روی نسخه قبلی اجرا می‌شوند.',
    singleEngineTitle: 'موتور تک‌پردازه', singleEngineDesc: 'اجرای همه تانل‌ها در یک پردازه برای کاهش شدید رم.',
    fastNetTitle: 'حالت شبکه سریع', fastNetDesc: 'فعال‌سازی BBR و بافر ۶۴ مگابایتی سوکت.',
    iranOnlyTitle: 'فقط کاربران ایران', iranOnlyDesc: 'محدود کردن پورت کاربران به آی‌پی‌های ایران.',
    nightlyOptTitle: 'بررسی شبانه کریرها', nightlyOptDesc: 'تست مجدد تانل‌های خودکار و جابه‌جایی به مسیر سریع‌تر.',
    turnOn: 'فعال‌سازی', undoBtn: 'برگرداندن', allowAll: 'آزاد برای همه', runNow: 'اجرا',
    backupsTitle: 'بکاپ‌ها', backupsSub: 'تنظیمات و کلیدها', backupNow: 'بکاپ جدید',
    restoreFile: 'بازیابی فایل', scheduleBtn: 'زمان‌بندی', dropHint: 'یا فایل بکاپ را اینجا رها کنید',
    noBackupsYet: 'هنوز بکاپی ساخته نشده. با یک بکاپ تنظیمات و کلیدها ذخیره می‌شوند.',
    scheduledTag: 'زمان‌بندی‌شده', uploadedTag: 'آپلودشده', manualTag: 'دستی',
    pairingTitle: 'جفت‌سازی',
    // Traffic Spatial Bandwidth Deck
    periodToday: 'امروز', period7d: '۷ روز', period30d: '۳۰ روز',
    totalTransfer: 'حجم کل مصرف', downUpSplit: 'نسبت دانلود / آپلود',
    peakRate: 'حداکثر سرعت', avgPerDay: 'میانگین روزانه',
    usualDay: 'روز عادی {v}',
    availabilityLabel: 'دسترس‌پذیری',
    showDeleted: 'نمایش حذف‌شده‌ها ({n})', hideDeleted: 'مخفی کردن حذف‌شده‌ها ({n})',
    bandwidthTimeline: 'نمودار مصرف پهنای باند',
    shareByTunnel: 'سهم هر تانل',
    peakHeatmap: 'نقشه حرارتی ساعات اوج',
    peakHeatmapSub: '۷ روز × ۲ ساعت',
    topPorts: 'پرمصرف‌ترین پورت‌ها', topPortsSub: 'کل دوره',
    benchmarksTitle: 'بنچمارک سرعت', benchmarksSub: 'آخرین تست‌ها',
    outagesTitle: 'قطعی‌ها', outagesSub: '۳۰ روز اخیر',
    noOutages30d: 'در ۳۰ روز گذشته قطعی ثبت نشده است.',
    noSpeedTestsYet: 'هنوز تست سرعتی ثبت نشده.',
    noTrafficData: 'هنوز داده‌ای برای این بازه ثبت نشده.',
    noPortData: 'هنوز پورتی ترافیک مصرف نکرده.',
    allTime: 'کل دوره',
    bestLabel: 'بهترین', medianLabel: 'میانه', lowestLabel: 'کمترین',
    lowLabel: 'کم', highLabel: 'زیاد',
    uptimeStripTitle: 'پایداری تانل‌ها',
    // Jobs Operations Deck
    jobsSubtitle: 'تمام تست‌ها، تیون، آپدیت و بکاپ‌ها — لاگ زنده یا نتیجه اجراهای قبلی.',
    filterSpeed: 'سرعت', filterTest: 'کریرها', filterTune: 'تیون', filterOther: 'سایر', filterFailed: 'ناموفق',
    jobsRunningKpi: 'در حال اجرا', jobsDoneKpi: 'موفق', jobsFailedKpi: 'ناموفق', jobsTotalKpi: 'کل',
    comingUp: 'زمان‌بندی خودکار', runsByItself: 'اجرای خودکار', schedulesBtn: 'تنظیم زمان‌بندی',
    pickJobPrompt: 'یک عملیات از لیست انتخاب کنید تا جزئیات و لاگ آن نمایش داده شود.',
    noJobsMatch: 'عملیاتی با این فیلتر پیدا نشد.',
    jobSpeedSched: 'تست سرعت همه تانل‌ها', jobBackupSched: 'بکاپ خودکار سرور', jobCertSched: 'تمدید گواهی SSL',
    dueNow: 'آماده اجرا', offLabel: 'خاموش',
    // Activity Timeline
    activitySubtitle: 'قطعی‌ها، هشدارهای سیستم و تمام تغییرات ثبت‌شده در این پنل.',
    filterProblems: 'مشکلات', filterChanges: 'تغییرات',
    actOpenAlerts: 'هشدار باز', actOutages24h: 'قطعی ۲۴ ساعته', actChangesToday: 'تغییرات امروز', actHealthScore: 'سلامت ۲۴ ساعت',
    needsYouTitle: 'مرکز اقدام', allNominalTitle: 'همه سرویس‌ها عادی است', allNominalSub: 'هیچ هشدار فعالی روی تانل‌ها و سرورها وجود ندارد.',
    detailsBtn: 'جزئیات', showMoreBtn: 'نمایش بیشتر',
    noProblemsRecord: 'هیچ مشکلی ثبت نشده است.', nothingHappened: 'هنوز رویدادی ثبت نشده.',
    couldNotLoadActivity: 'خواندن رویدادها انجام نشد.', retryBtn: 'تلاش مجدد',
    tunnelHealth24h: 'سلامت ۲۴ ساعته تانل‌ها', outages30d: 'قطعی‌های ۳۰ روز اخیر', latestJobsTitle: 'آخرین عملیات',
    // Settings Console
    settingsSubtitle: 'کنترل دسترسی، آدرس مخفی، گواهی TLS، هشدارها و تنظیمات این مرورگر.',
    secAccount: 'حساب کاربری', secPanel: 'آدرس پنل', secCert: 'گواهی SSL',
    secSchedules: 'هشدار و زمان‌بندی', secLook: 'این مرورگر', secAll: 'نمایش همه',
    secStatusOn: 'دوعاملی فعال', secStatusOff: 'دوعاملی خاموش',
    secStatusOk: 'معتبر', secStatusWarn: 'نزدیک انقضا', secStatusBad: 'منقضی',
    secStatusHidden: 'مخفی',
    signedInSessions: 'نشست‌های فعال', signOutEverywhere: 'خروج از همه دستگاه‌ها',
    showAllSessions: 'نمایش همه {n}', hereBadge: 'همین دستگاه',
    panelName: 'نام پنل', panelAddress: 'آدرس مخفی', panelAllow: 'فهرست مجاز آی‌پی',
    showBtn: 'نمایش', hideBtn: 'مخفی', changeBtn: 'تغییر', limitBtn: 'محدودسازی',
    issuedFor: 'صادر شده برای', issuedBy: 'صادرکننده', validUntil: 'معتبر تا', expiredLabel: 'منقضی شده',
    fingerprintLabel: 'اثر انگشت', renewNow: 'تمدید فوری', whatWentWrong: 'علت خطا',
    downloadCa: 'دانلود گواهی ریشه',
    alertRulesTitle: 'آستانه هشدارها', automationTitle: 'کارهای خودکار',
    themeLabel: 'تم ظاهری', themeDesc: 'فقط در همین مرورگر ذخیره می‌شود.',
    calLabel: 'تقویم شمسی', calDesc: 'نمایش تاریخ‌ها مانند ۲ دی ۱۴۰۵.',
    notifyLabel: 'اعلان مرورگر', notifyDesc: 'ارسال پیام برای هشدارهای جدید هنگام باز بودن پنل.',
    aboutLabel: 'نسخه و منبع',
    savedLabel: 'ذخیره شد',
    // Shared status
    unreachable: 'غیرقابل دسترس',
    backLabel: 'بازگشت',
    restartAll: 'ری‌استارت همه',
    startAll: 'شروع همه',
    stopAll: 'توقف همه',
    hoursLabel: ' ساعت',
  }
};

export function t(key, vars) {
  const l = langNow();
  let s = (DICT[l] && DICT[l][key]) || DICT.en[key] || key;
  if (vars) {
    for (const [k, v] of Object.entries(vars)) {
      s = s.replaceAll('{' + k + '}', String(v));
    }
  }
  return s;
}
