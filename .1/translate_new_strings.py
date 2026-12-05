import glob,re
M={
"看过的视频":"Watched videos","直播和广告":"Live streams and ads","广告":"Ads","直播":"Live",
"网页全屏":"Web fullscreen","退出网页全屏":"Exit web fullscreen","全屏":"Fullscreen",
"RTX 超分":"RTX upscaling","RTX 显卡，NVIDIA 控制面板里打开「RTX 视频增强」":"RTX graphics card; turn on \"RTX Video Enhancement\" in the NVIDIA Control Panel",
"先把 Anime4K 着色器放进 mpv 配置目录的 shaders 文件夹":"First put the Anime4K shaders in the shaders folder of mpv's config directory",
"SVP 插帧":"SVP frame interpolation","开着 SVP 4，用 SVP 带的 mpv":"Keep SVP 4 running and use the mpv that comes with SVP",
"没找到 mpv、PotPlayer、IINA 或 VLC：在 设置 → 播放 里点「选择程序」指定":"mpv, PotPlayer, IINA or VLC not found: in Settings → Play, click \"Choose program\"",
"正在交给 ":"Handing over to ","没打开：":"did not open: ","已用 ":"Opened with "," 打开":"",
"这一集的密钥读不出来：":"Could not read this episode's key: ","这一集还没有播放地址，等它开始播放后再试":"This episode has no play address yet; try again once it starts playing",
" 第%d集":" Ep %d","视频还没开始播放，等它开始播放后再试":"The video has not started playing; try again once it starts","直播还没开始播放，等它开始播放后再试":"The live stream has not started playing; try again once it starts",
"外部播放":"External player","用 ":"Open with ","（超分、插帧在 设置 → 播放）":" (upscaling and frame interpolation are in Settings → Play)",
"外部播放器（4K 超分 / 插帧）":"External player (4K upscaling / frame interpolation)",
"红果、B 站、YouTube 和人人播放栏的「外部播放」用它打开，从内置播放器停下的地方接着播":"The \"External player\" button on the Hongguo, Bilibili, YouTube and Renren player bars opens with this, resuming where the built-in player stopped",
"没找到 mpv、PotPlayer、IINA 或 VLC。装在别处的点「选择程序」指定":"mpv, PotPlayer, IINA or VLC not found. If installed elsewhere, click \"Choose program\"",
"播放器":"Player","选择程序":"Choose program","重新检测":"Rescan","外部播放器":"External player",
"启动参数":"Launch options","交给播放器的选项，对 mpv、VLC、PotPlayer 和自选的程序有效":"Options passed to the player; work with mpv, VLC, PotPlayer and a program you choose",
"例如 --fullscreen":"e.g. --fullscreen","外部播放器启动参数":"External player launch options","已填入":"Filled in","填入":"Fill in",
"选择外部播放器":"Choose external player","播放器程序":"Player program",
"选季":"Season","没有别的已上线的季":"No other season is out yet","这部剧只有一季":"This drama has only one season",
"全剧播放完毕":"Series finished","已自动连播下一季：":"Playing the next season automatically: ","本季播放完毕，":"Season finished, ","暂未上线":"is not out yet",
"第%d集":"Ep %d",
"抖音":"Douyin","红果":"Hongguo","B站":"Bilibili","人人":"Renren",
"刷抖音 · 直播 · 精选":"Browse Douyin · Live · Featured","免费短剧 · 漫剧 · 榜单":"Free short dramas · Comic dramas · Charts",
"For You · 字幕翻译 · 直播":"For You · Subtitle translation · Live","B站首页 · 热门 · 弹幕":"Bilibili home · Popular · Danmaku",
"YouTube · 双语字幕 · 订阅":"YouTube · Bilingual subtitles · Subscriptions","人人视频 · 美剧韩剧 · 弹幕":"Renren Video · US/Korean dramas · Danmaku",
"TVBox 订阅 · T4 / CMS · 直播":"TVBox subscriptions · T4 / CMS · Live",
"在副栏播放 · 点这里换到主栏":"Playing in the side pane · click to move to the main pane","切换到 ":"Switch to ",
"副栏接着播上次的长视频，主栏照常用":"The side pane resumes the last long video; the main pane works as usual",
"这里在播的挪到副栏，主栏回到上一个模式":"Move what is playing here to the side pane; the main pane returns to the previous mode",
"分屏":"Split screen","固定到分屏":"Pin to split screen","把这里在播的挪到副栏":"Move what is playing here to the side pane",
"退出分屏":"Exit split screen","副栏停止播放，只留主栏":"The side pane stops playing; only the main pane stays",
"切换模式":"Switch mode","·副":" (side)","（":" (","）":")",
"顺序和显示":"Order and visibility","上移":"Move up","下移":"Move down","显示 ":"Show ","恢复默认":"Restore defaults",
"顺序和显示同时用于左上角的模式菜单、左边缘浮窗和「循环切换模式」快捷键，至少留一个":"Order and visibility apply to the mode menu at the top left, the left-edge dock and the \"Cycle mode\" shortcut; keep at least one",
"左边缘浮窗":"Left-edge dock","窗口左边缘呼出模式浮窗":"Show the mode dock at the window's left edge",
"播放时把鼠标停在窗口最左边，弹出上面显示的模式，点一下直接切过去":"While playing, rest the mouse at the far left of the window to pop up the modes shown above; click one to switch","左边缘模式浮窗开关":"Left-edge mode dock switch",
"窗口":"Window","界面大小":"Interface size","文字和按钮一起放大缩小，也可按 ":"Text and buttons scale together; you can also press ",
"自动连播下一季":"Auto-play next season","多季短剧播完一季的最后一集，接着播下一季第 1 集（刷剧时不切换）":"When a multi-season drama finishes a season's last episode, continue with episode 1 of the next season (not while browsing)","自动连播下一季开关":"Auto-play next season switch",
"这不是 MyDouyin 的设置备份":"This is not a MyDouyin settings backup","备份来自更新版本的 MyDouyin，请先更新再恢复":"The backup comes from a newer MyDouyin; update before restoring",
"备份里的设置读不出来，文件可能损坏了":"The settings in the backup cannot be read; the file may be damaged","找不到设置文件夹":"Settings folder not found",
"先填 WebDAV 地址":"Enter the WebDAV address first","WebDAV 地址要以 http:// 或 https:// 开头":"The WebDAV address must start with http:// or https://",
"连不上 WebDAV 服务器：%w":"Cannot reach the WebDAV server: %w","WebDAV 用户名或密码不对":"Wrong WebDAV username or password",
"WebDAV 拒绝访问，看看这个账号有没有这个文件夹的权限":"WebDAV denied access; check that this account has permission for the folder","WebDAV 上一级文件夹不存在，请先在网盘里建好":"The WebDAV parent folder does not exist; create it in the drive first",
"WebDAV 空间不够了":"WebDAV storage is full","WebDAV %s失败（HTTP %d）":"WebDAV %s failed (HTTP %d)",
"连接":"connect","建文件夹":"create folder","上传":"upload","下载":"download",
"云端还没有备份，先在一台电脑上「上传备份」":"There is no backup in the cloud yet; use \"Upload backup\" on a computer first","下载备份没下完：%w":"The backup download did not finish: %w",
"WebDAV 设置没存上：%w":"WebDAV settings were not saved: %w","（备份于 %s，来自 %s）":" (backed up at %s, from %s)","MyDouyin 设置备份":"MyDouyin settings backup",
"导出失败：":"Export failed: ","导出设置":"Export settings","MyDouyin-设置备份-":"MyDouyin-settings-backup-","已导出设置":"Settings exported","导入设置":"Import settings",
"已导入设置":"Settings imported","导入失败：":"Import failed: ","WebDAV 连接正常":"WebDAV connection OK","连接失败：":"Connection failed: ","上传失败：":"Upload failed: ",
"已上传设置备份到 WebDAV":"Settings backup uploaded to WebDAV","用云端的备份替换现在的设置？":"Replace the current settings with the cloud backup?",
"登录信息、密钥、代理和这台电脑专属的设置不会变。":"Logins, keys, proxy and settings specific to this computer will not change.","恢复":"Restore","取消":"Cancel",
"恢复失败：":"Restore failed: ","已从云端恢复设置":"Settings restored from the cloud","本地文件":"Local file",
"存成一个文件，Windows、macOS、Linux 上的 MyDouyin 都能导入；不含登录信息、密钥和代理":"Save as a file that MyDouyin on Windows, macOS and Linux can import; it does not include logins, keys or proxy",
"导出":"Export","导出中…":"Exporting…","用备份文件里的设置替换现在的":"Replace the current settings with those in a backup file","导入":"Import","导入中…":"Importing…",
"WebDAV 云备份":"WebDAV cloud backup","地址":"Address","网盘里的文件夹，如坚果云 https://dav.jianguoyun.com/dav/MyDouyin/":"A folder on your cloud drive, e.g. https://dav.jianguoyun.com/dav/MyDouyin/",
"WebDAV 地址":"WebDAV address","用户名":"Username","WebDAV 用户名":"WebDAV username","密码":"Password","坚果云填第三方应用密码；只存在这台电脑上，不进备份":"For Jianguoyun use the third-party app password; stored only on this computer, not in backups",
"WebDAV 密码":"WebDAV password","备份":"Backup","测试连接":"Test connection","连接中…":"Connecting…","上传备份":"Upload backup","上传中…":"Uploading…","从云端恢复":"Restore from cloud","恢复中…":"Restoring…",
"打开/关闭评论":"Open/close comments","换一部（刷剧里的下一部，别处进入刷剧）":"Next drama (the next one while browsing; starts browsing elsewhere)","追剧/取消追剧":"Follow / unfollow drama",
"选集：方向键挑、回车播放、Esc 关闭":"Episodes: arrow keys to pick, Enter to play, Esc to close","选季：换到下一季":"Season: switch to the next season","循环切换模式":"Cycle mode",
"抖音 / TikTok":"Douyin / TikTok","红果短剧":"Hongguo Short Dramas","切换抖音 / 红果短剧 / TikTok / 哔哩哔哩 / YouTube / 人人视频 / MyTV":"Switch Douyin / Hongguo Short Dramas / TikTok / Bilibili / YouTube / Renren Video / MyTV",
"窗口置顶":"Pin window on top","置顶窗口和小窗更不透明 / 更透明（会先置顶）":"Make the pinned window and mini-window more opaque / more transparent (pins first)","放大 / 缩小 / 还原界面":"Zoom in / out / reset interface",
" 只能放主栏：在这里选好内容后，点「固定到分屏」放回副栏":" can only go in the main pane: choose content here, then click \"Pin to split screen\" to put it back in the side pane",
" · 第%d集":" · Ep %d","分屏分隔条":"Split divider","副栏搜索":"Side pane search","副栏取消静音":"Unmute side pane","副栏静音":"Mute side pane","交换主副栏":"Swap main and side panes",
"退出副栏全屏":"Exit side pane fullscreen","副栏全屏":"Side pane fullscreen","改为左右分屏":"Switch to side-by-side","改为上下分屏":"Switch to top-and-bottom","关闭分屏":"Close split screen","副栏画面":"Side pane video",
"播放出错：":"Playback error: ","副栏播放":"Play side pane","副栏暂停":"Pause side pane","副栏上一集":"Side pane previous episode","副栏下一集":"Side pane next episode","正在打开…":"Opening…","副栏还没有内容":"The side pane is empty",
" 现在没有在播":" is not playing right now","在主栏打开红果、B站、YouTube、人人或影视的视频，点左上角菜单里的「固定到分屏」放到这里":"Open a video from Hongguo, Bilibili, YouTube, Renren or MyTV in the main pane, then choose \"Pin to split screen\" from the top-left menu to put it here",
"副栏看 ":"Side pane: ",
"正在打开「":"Opening \"","网盘配置":"cloud drive config","」…":"\"…","操作失败：":"Action failed: ","这部影片没有可播放的剧集":"This title has no playable episodes","倒序":"Reverse","正序":"Normal order",
"选择安卓源引擎安装包":"Choose the Android source engine package","引擎 ZIP 安装包":"Engine ZIP package","无法选择引擎安装包：":"Could not choose the engine package: ","下载中":"Downloading","导入中":"Importing",
"安装失败：":"Install failed: ","安装超时。可打开「下载链接」，用浏览器下载后再从文件安装":"Install timed out. Open \"Download link\", download in a browser, then install from file",
"正在读取网盘…":"Reading cloud drive…","下载链接":"Download link","从文件安装":"Install from file","手动配置":"Manual config","本机安装包 · ":"Installer for this PC · ","正在读取下载链接…":"Reading download link…",
"复制链接":"Copy link","复制失败：":"Copy failed: ","已复制引擎下载链接":"Engine download link copied","浏览器下载":"Download in browser","重试":"Retry","GitHub 备用下载":"GitHub backup download",
"真人剧":"Live-action","漫剧":"Comic",
"tvbox: 暂时没有适用于 %s 的安卓源引擎安装包":"tvbox: no Android source engine package for %s yet","tvbox: 安卓源引擎下载地址无效":"tvbox: the Android source engine download address is invalid","tvbox: 安卓源引擎下载校验值无效":"tvbox: the Android source engine download checksum is invalid",
"tvbox: 引擎正在安装或安装目录已更改，请重试":"tvbox: the engine is being installed or the install folder changed; retry","tvbox: 无法写入引擎目录：%w；旧引擎保留在 %s，恢复失败：%v":"tvbox: cannot write the engine folder: %w; the old engine is kept at %s, restore failed: %v",
"tvbox: 无法读取引擎安装包：%w":"tvbox: cannot read the engine package: %w","tvbox: 请选择不超过 1 GB 的引擎 ZIP 安装包":"tvbox: choose an engine ZIP package no larger than 1 GB","tvbox: 安装包包含非法路径 %q":"tvbox: the package contains an illegal path %q",
"tvbox: 安装包里没有 %s":"tvbox: %s is not in the package","tvbox: %s 不是有效的 JAR：%w":"tvbox: %s is not a valid JAR: %w","tvbox: %s 缺少启动清单":"tvbox: %s has no launch manifest","tvbox: %s 缺少启动类":"tvbox: %s has no launch class",
"tvbox: 安装包自带的 Java 无法在 %s-%s 上运行，请下载适用于本机的安装包":"tvbox: the Java bundled in the package cannot run on %s-%s; download the package for this machine",
}
KEEP={"真人剧","漫剧"}  # data in core/mode_hongguo.go matching
files=[l.split(':')[0] for l in open('.1/new_han.txt',encoding='utf-8').read().split('\n') if l]
files=sorted(set(files))
miss=set()
for f in files:
    if f.endswith('mode_hongguo.go') or f.endswith('feed_seen.go') or f.endswith('watched.go'):continue
    s=open(f,encoding='utf-8',newline='').read(); s0=s
    # replace string literal contents containing Han
    def sub(m):
        body=m.group(1)
        if body in M: return '"'+M[body].replace('"',chr(92)+'"')+'"'
        if re.search(r'[\u4e00-\u9fff]',body): miss.add((f,body))
        return m.group(0)
    s=re.sub(r'"((?:[^"\\\n]|\\.)*)"',sub,s)
    if s!=s0: open(f,'w',encoding='utf-8',newline='').write(s)
for x in sorted(miss): print(x)
