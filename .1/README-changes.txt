MyDouyin English build - what was changed and how to re-apply after an update
=============================================================================

Repo layout
  origin   = https://github.com/73shenrong-stack/MyDouyin   (your fork, still at 0.2.83)
  upstream = https://github.com/margbug01/MyDouyin          (the real project; the app's own updater pulls from here)
  branch feat/english-ui-0.2.86 = upstream v0.2.86 + all English changes (current build)
  branch feat/english-ui        = same work on top of 0.2.83

IMPORTANT - the app must never update itself
  The upstream updater downloads the Chinese release and replaces the English
  exe (this is what rolled your build back). internal/app/update.go
  watchUpdates() now starts with `if true || !mygo.Updater.Enabled()`, so it
  never checks. Keep that line when re-applying. To update, use the steps below.

HOW TO UPDATE (what to ask Claude: "re-apply my English changes onto the new upstream")
  1. git fetch upstream --tags
  2. git checkout -b feat/english-ui-<version> feat/english-ui-0.2.86
  3. git merge upstream/main
     - Conflicts: take the upstream side, then re-translate (step 4).
  4. python .1/find_untranslated.py   -> lists new Chinese strings in internal/**/*.go
     (compare against .1/known-chinese-data-baseline.txt; those are DATA that must stay Chinese)
     Translate the new ones; .1/translate_new_strings.py holds the dictionary
     used last time (Chinese literal -> English); extend it and re-run.
  5. Re-check the "keep Chinese" list below was not broken, then build:
     set GOROOT/GOPATH/GOCACHE/GOTMPDIR/TEMP/TMP to the folders under D:\Home\Mydouyin\.tools, GOTOOLCHAIN=local
     .tools\go\bin\go tool mygo build -platform windows/amd64 -o .tools\tmp\stage -skip-installer
     copy .tools\tmp\stage\windows-amd64\* into build.noindex\MyDouyin-portable\ (keep its data\ folder)
  Patch fallbacks (if git merge is not possible):
     english-on-top-of-upstream-0.2.86.patch  = `git diff upstream/main(0.2.86) HEAD` (Go code + tests)
     android-tv-strings-0.2.83.patch          = Android TV (Kotlin) strings, NOT rebuilt

WHAT WAS CHANGED
  1. All user-visible Chinese text in internal/app, internal/core (incl. remote.html),
     internal/hg, internal/rr, internal/tvbox, internal/tiktok, internal/bili, internal/yt,
     internal/aisub, internal/dy. Strings are hard-coded (no i18n system).
  2. Content translation (new): internal/titletr/titletr.go + internal/app/title_translate.go
     (trText / trEmoji). Uses Google's free endpoints, no API key, cached, persisted next to
     settings as title-translations.json. Setting: Settings > Play > "Translate content to
     English" (default ON; sends text to Google). Applied to titles, synopses, actors, tags,
     comments, captions, hot searches, bios in Hongguo, Douyin, TikTok, Bilibili, Renren, TVBox,
     YouTube. Hongguo reviews that contain emoji go through trEmoji (emoji codes kept).
  3. Subtitles: internal/app/subtrans.go. Existing non-English subtitle tracks (TikTok, YouTube,
     Bilibili, TVBox) auto-translate to English (aisub.TranslateTexts, free). English is the default
     language everywhere (aisub default TargetLang "en", tvbox online subtitle ranking, etc.).
     AI (speech-to-text) subtitles still need an API key or a local whisper server.
  4. internal/hg/localize.go: EnglishStatus() for 全N集 / 更新至第N集 / 已完结 (display only);
     heat text "1.2K heat".
  5. Self-update disabled (see above). Version in mygo.json is upstream's (0.2.86).

KEEP IN CHINESE (data used for matching - translating these breaks things)
  - internal/hg/client.go, types.go; internal/rr/client.go, types.go (server response matching)
  - internal/tvbox discover/merge/online_subs/live/builtin/decoder
  - emoji codes like "[哈哈]" (comment_compose.go) and the emojiName pattern
  - cloud-drive brand aliases (tv_quark.go, tv_state.go), Bilibili "大会员"/"登录" matches
  - JS selectors in internal/dy/web_login.go and write.go, "大家都在搜", "IP属地："
  - Hongguo channel/category values "推荐", "真人剧", "漫剧" (labels are shown as English;
    values stay Chinese - hgDiscoverChannels, hgFeedScopes, fastcache.go)
  - bili/space.go parse suffixes, core/mode_youtube.go unit suffixes "万"/"亿"

KNOWN GAPS
  - ~88 UI tests in internal/app still fail (mostly stale Chinese assertions, plus some
    network/timing tests and Windows file-permission tests). `go build` and `go vet` pass.
  - The app was not launched/visually checked by Claude; no live translation call was observed.
  - Android TV app: strings translated in the patch but never rebuilt.
  - Not done: Hongguo episode names / search suggestions / filter chips, a title glossary,
    pinyin for actor names, first-run privacy notice.


--- Added after the 0.2.86 merge ---
* ui.go: barWidth table widened for English labels ({76,61,72,80,119,101,39,39,36,270});
  fitButtonW 90 and the visible label "Fit video"; rail caption "Listen" (the accessible label stays "Listen to Douyin").
* bili_player.go: bar widths for Speed/Subtitle/Clear screen widened for English.
* update.go: compact update pill reads "Update".
* Test fixes: tests that need the whole English bar use a 1400x820 window; hg/core tests restored to the Chinese data they match.
* Helper scripts: translate_tests.py, audit_matching.py (alongside translate_new_strings.py, find_untranslated.py).
Known failures that are not English-related: TestCompanionServiceServesAPairedTV and core login tests (real local login files),
Windows 0600 file-mode tests, and network/timing tests (TestStreamPlayerDrawsAndLoops, TestNewCollectFolder, YT tests, ...).

* hg_feed.go/hg_state.go: Browse-dramas resets the anonymous Hongguo device once when a channel page fails with "anonymous response was empty" (the Comic channel gets refused per device; plain retries never help, a reset does). Not an English change; worth sending upstream.

* hg_ui.go: hgPill/hgUnderlineTab translate their label (server genre/chart names), rank score, and follows/recent titles go through trText.
