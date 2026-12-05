package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.WebLoginSite
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors

// ------------------------------------------------------------------ search

private val LETTER_KEYS = ("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789").map { it.toString() }

/** Remote keyboard (T9 pinyin initials or A–Z), candidates, and results per source. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SearchPane(vm: AppViewModel) {
    if (!LocalIsTv.current) {
        TouchSearchPane(vm)
        return
    }
    val s = vm.search
    Row(Modifier.fillMaxSize().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
        Column(Modifier.width(264.dp).focusRestorer(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            val shown = when (s.layout) {
                KeyboardLayout.T9 -> if (s.t9Digits.isEmpty()) "Press number keys to pick the first letter" else s.t9Digits.map { T9.KEYS[it.toString()].orEmpty().ifEmpty { it.toString() } }.joinToString(" ")
                KeyboardLayout.LETTERS -> s.text.ifEmpty { "Type pinyin initials or English" }
            }
            Text(
                shown,
                style = MaterialTheme.typography.titleMedium,
                color = if (s.text.isEmpty() && s.t9Digits.isEmpty()) TvColors.textFaint else TvColors.text,
                maxLines = 1,
                modifier = Modifier.fillMaxWidth().background(TvColors.surface, RoundedCornerShape(10.dp)).padding(14.dp),
            )
            val keys = if (s.layout == KeyboardLayout.T9) T9.KEYS.keys.toList() else LETTER_KEYS
            val perRow = if (s.layout == KeyboardLayout.T9) 3 else 6
            keys.chunked(perRow).forEach { row ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    row.forEach { k ->
                        TvSurface(
                            onClick = { vm.typeKey(k) },
                            modifier = Modifier.size(width = if (perRow == 3) 82.dp else 37.dp, height = if (perRow == 3) 54.dp else 37.dp),
                            shape = RoundedCornerShape(8.dp),
                        ) {
                            Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.Center, horizontalAlignment = Alignment.CenterHorizontally) {
                                Text(k, style = MaterialTheme.typography.titleSmall, color = TvColors.text)
                                if (perRow == 3) Text(T9.KEYS[k].orEmpty(), style = MaterialTheme.typography.labelSmall, color = TvColors.textDim)
                            }
                        }
                    }
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PillButton("⌫", vm::backspace)
                PillButton("Clear", vm::clearInput)
                PillButton(if (s.layout == KeyboardLayout.T9) "A–Z" else "T9", vm::toggleKeyboard)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (s.layout == KeyboardLayout.LETTERS) PillButton("Search", { vm.submitSearch(s.text) }, selected = true)
                PillButton("Phone input", vm::openPhoneRemote, leading = "📱")
            }
        }
        val candidates = vm.candidates()
        LazyColumn(
            Modifier.width(200.dp).fillMaxHeight().focusRestorer(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
            contentPadding = PaddingValues(vertical = 4.dp, horizontal = 4.dp),
        ) {
            item { Text(if (s.t9Digits.isEmpty() && s.text.isEmpty()) "Trending & recent" else "You might want to search", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim) }
            items(candidates, key = { it }) { word ->
                val recent = word in s.suggest.recent
                PillButton(
                    word,
                    { vm.submitSearch(word) },
                    Modifier.fillMaxWidth(),
                    leading = if (recent) "↺" else if (word in s.suggest.hot) "🔥" else null,
                )
            }
            if (s.suggest.recent.isNotEmpty()) item { PillButton("Clear recent searches", { vm.deleteRecent("") }) }
        }
        Column(Modifier.weight(1f).fillMaxHeight(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            val submission = s.submission
            val query = submission?.query ?: s.text.trim()
            SearchScopeButton(query, submission, vm::submitSearch)
            if (submission == null) {
                StatusMessage("Pick a term, or scan with your phone to type it in")
            } else when (val r = submission.load) {
                Load.Loading -> StatusMessage("Searching for “${submission.query}”…")
                is Load.Failed -> ErrorPane(vm, r.error, retry = vm::retrySearch)
                is Load.Ready -> CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.4f)) {
                    LazyColumn(Modifier.fillMaxSize().focusRestorer(), verticalArrangement = Arrangement.spacedBy(16.dp), contentPadding = PaddingValues(bottom = 120.dp)) {
                        searchResultItems(vm, submission, r.value)
                    }
                }
            }
        }
    }
}

@Composable
private fun SearchScopeButton(query: String, submission: SearchSubmission?, submit: (String, Boolean) -> Unit) {
    if (query.isEmpty()) return
    val all = submission != null && submission.query == query && submission.mode == null
    PillButton(if (all) "Search current mode only" else "Search all sources", { submit(query, !all) })
}

private fun LazyListScope.searchResultItems(vm: AppViewModel, submission: SearchSubmission, result: SearchResponse) {
    val scope = submission.mode?.let { vm.modeInfo(it).label } ?: "All sources"
    item { Text("Results for “${submission.query}” · $scope", style = MaterialTheme.typography.titleLarge, color = TvColors.text) }
    items(result.sections, key = { it.source.id }) { section ->
        Column {
            SectionTitle("${section.label} · ${section.items.size}")
            if (section.error.isNotEmpty()) {
                Text(section.error, style = MaterialTheme.typography.bodySmall, color = TvColors.textFaint)
            } else {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(14.dp), contentPadding = PaddingValues(vertical = 8.dp, horizontal = 6.dp), modifier = Modifier.focusRestorer()) {
                    items(section.items, key = { "${it.source.id}:${it.id}" }) { card ->
                        val aspect = if (card.source.vertical || card.isVertical) Aspect.VERTICAL else card.aspect
                        MediaCardView(card, aspect, onClick = { vm.openCard(card, section.items) }, width = if (aspect == Aspect.LANDSCAPE) 160.dp else 104.dp)
                    }
                }
            }
        }
    }
}

@Composable
private fun TouchSearchPane(vm: AppViewModel) {
    val state = vm.search
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = LocalFocusManager.current
    val accent = LocalAccent.current
    fun submit(word: String, allSources: Boolean = false) {
        if (word.isBlank()) return
        if (word != state.text) vm.setSearchText(word)
        vm.submitSearch(word, allSources)
        keyboard?.hide()
        focus.clearFocus()
    }
    Column(Modifier.fillMaxSize().imePadding(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(
            Modifier.fillMaxWidth().background(TvColors.surface, RoundedCornerShape(12.dp)).padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            BasicTextField(
                value = state.text,
                onValueChange = vm::setSearchText,
                modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                singleLine = true,
                textStyle = MaterialTheme.typography.bodyLarge.copy(color = TvColors.text),
                cursorBrush = SolidColor(accent),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { submit(state.text) }),
                decorationBox = { field ->
                    Box(contentAlignment = Alignment.CenterStart) {
                        if (state.text.isEmpty()) Text("Search videos, dramas or authors", color = TvColors.textDim, style = MaterialTheme.typography.bodyLarge)
                        field()
                    }
                },
            )
            if (state.text.isNotEmpty()) PillButton("Clear", vm::clearInput)
            PillButton("Search", { submit(state.text) }, selected = true)
        }
        LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(12.dp), contentPadding = PaddingValues(bottom = 20.dp)) {
            if (state.text.isBlank()) {
                if (state.suggest.recent.isNotEmpty()) item {
                    SearchWords("Recent searches", state.suggest.recent, ::submit)
                    PillButton("Clear recent searches", { vm.deleteRecent("") })
                }
                if (state.suggest.hot.isNotEmpty()) item { SearchWords("Trending", state.suggest.hot, ::submit) }
            } else if (state.suggest.suggestions.isNotEmpty()) {
                item { SearchWords("You might want to search", state.suggest.suggestions, ::submit) }
            }
            val submission = state.submission
            val query = state.text.trim().ifEmpty { submission?.query.orEmpty() }
            if (query.isNotEmpty()) item { SearchScopeButton(query, submission, ::submit) }
            if (submission != null) when (val result = submission.load) {
                Load.Loading -> item { StatusMessage("Searching for “${submission.query}”…") }
                is Load.Failed -> item { ErrorPane(vm, result.error, retry = vm::retrySearch) }
                is Load.Ready -> searchResultItems(vm, submission, result.value)
            }
        }
    }
}

@Composable
private fun SearchWords(title: String, words: List<String>, search: (String) -> Unit) {
    Text(title, style = MaterialTheme.typography.titleSmall, color = TvColors.textDim)
    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(vertical = 8.dp)) {
        items(words.distinct(), key = { it }) { word -> PillButton(word, { search(word) }) }
    }
}

// ------------------------------------------------------------------ history

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun HistoryPane(vm: AppViewModel) {
    val isTv = LocalIsTv.current
    Column(Modifier.fillMaxSize().padding(top = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Continue watching · 7-device sync", style = MaterialTheme.typography.headlineSmall, color = TvColors.text)
            Spacer(Modifier.width(16.dp))
            if (isTv) KeyHint("Long-press OK", "Delete record")
            else Text("Long-press to delete", style = MaterialTheme.typography.labelSmall, color = TvColors.textDim)
        }
        when (val h = vm.history) {
            Load.Loading -> StatusMessage("Loading…")
            is Load.Failed -> ErrorPane(vm, h.error, retry = vm::refreshHistory)
            is Load.Ready -> if (h.value.isEmpty()) {
                StatusMessage("No watch records yet")
            } else {
                BoxWithConstraints(Modifier.fillMaxSize()) {
                    val columns = if (isTv) 4 else tabletColumns(maxWidth - 12.dp, cardWidth(Aspect.LANDSCAPE), 16.dp)
                    CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.4f)) {
                        LazyVerticalGrid(
                            GridCells.Fixed(columns),
                            Modifier.fillMaxSize().focusRestorer(),
                            contentPadding = PaddingValues(top = 16.dp, bottom = if (isTv) 120.dp else 20.dp, start = 6.dp, end = 6.dp),
                            horizontalArrangement = Arrangement.spacedBy(16.dp),
                            verticalArrangement = Arrangement.spacedBy(18.dp),
                        ) {
                            itemsIndexed(h.value, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { i, card ->
                                val focusKey = "history/${card.source.id}/${card.id}/$i"
                                MediaCardView(
                                    card.copy(badge = card.badge.ifEmpty { vm.modeInfo(card.source).label }),
                                    Aspect.LANDSCAPE,
                                    width = null,
                                    onClick = { vm.openCard(card) },
                                    onLongClick = { vm.deleteHistory(card) },
                                    onFocused = { vm.onCardFocused(card, focusKey) },
                                    restoreFocus = vm.restoreFocusKey == focusKey,
                                    onRestored = { vm.restoreFocusKey = null },
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

// ------------------------------------------------------------------ settings

private fun <T> cycle(options: List<T>, current: T): T = options[(options.indexOf(current) + 1).mod(options.size)]

private fun pct(v: Float) = "${(v * 100).toInt()}%"

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SettingsPane(vm: AppViewModel) {
    val s = vm.settings
    val isTv = LocalIsTv.current
    fun set(t: (TvSettings) -> TvSettings) = vm.updateSettings(t)
    CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.4f)) {
        LazyColumn(Modifier.fillMaxSize().padding(top = 8.dp).focusRestorer(), verticalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(bottom = if (isTv) 120.dp else 20.dp, end = if (isTv) 120.dp else 0.dp)) {
            item { Text("Settings", style = MaterialTheme.typography.headlineSmall, color = TvColors.text) }
            item { SettingsHeader("Play") }
            item { SettingRow("Autoplay next episode", onOff(s.autoplayNext)) { set { it.copy(autoplayNext = !it.autoplayNext) } } }
            item { SettingRow("Skip intro/outro", onOff(s.skipIntroOutro)) { set { it.copy(skipIntroOutro = !it.skipIntroOutro) } } }
            item { SettingRow("Skip live streams while browsing videos", onOff(s.skipLive)) { set { it.copy(skipLive = !it.skipLive) } } }
            item { SettingRow("Portrait ambient light", if (s.oledPureBlack) "OLED pure black" else "Soft glow") { set { it.copy(oledPureBlack = !it.oledPureBlack) } } }
            item { SettingsHeader("Danmaku") }
            item { SettingRow("Danmaku", onOff(s.danmakuEnabled)) { set { it.copy(danmakuEnabled = !it.danmakuEnabled) } } }
            item { SettingRow("Density", pct(s.danmakuDensity)) { set { it.copy(danmakuDensity = cycle(listOf(0.3f, 0.6f, 1f), it.danmakuDensity)) } } }
            item { SettingRow("Font size", pct(s.danmakuFontScale)) { set { it.copy(danmakuFontScale = cycle(listOf(0.8f, 1f, 1.2f, 1.4f), it.danmakuFontScale)) } } }
            item { SettingRow("Opacity", pct(s.danmakuOpacity)) { set { it.copy(danmakuOpacity = cycle(listOf(0.5f, 0.7f, 0.85f, 1f), it.danmakuOpacity)) } } }
            item { SettingRow("Display area", "Top ${pct(s.danmakuArea)}") { set { it.copy(danmakuArea = cycle(listOf(0.25f, 0.35f, 0.5f, 1f), it.danmakuArea)) } } }
            item { SettingsHeader("Subtitles") }
            item { SettingRow("Subtitles", onOff(s.subtitlesEnabled)) { set { it.copy(subtitlesEnabled = !it.subtitlesEnabled) } } }
            item { SettingRow("Chinese-English bilingual", onOff(s.subtitlesBilingual)) { set { it.copy(subtitlesBilingual = !it.subtitlesBilingual) } } }
            item { SettingRow("Font size", pct(s.subtitleFontScale)) { set { it.copy(subtitleFontScale = cycle(listOf(0.8f, 1f, 1.2f, 1.5f), it.subtitleFontScale)) } } }
            item { SettingsHeader("Network & region") }
            item { SettingRow("Proxy", s.proxyUrl.ifEmpty { "Follow system" } + " · edit on your phone") { vm.openPhoneRemote() } }
            item { SettingRow("TikTok region", s.tiktokRegion) { set { it.copy(tiktokRegion = cycle(listOf("US", "JP", "GB", "SG", "TW", "KR", "DE"), it.tiktokRegion)) } } }
            item { SettingRow("Default start platform", vm.modeInfo(s.defaultMode).label) { set { it.copy(defaultMode = cycle(Mode.entries, it.defaultMode)) } } }
            item { SettingsHeader("Account") }
            items(Mode.entries.filter { it != Mode.TVBOX }, key = { "acct-${it.id}" }) { m -> // MyTV has no account
                val st = vm.auth.modes[m.id]
                val info = vm.modeInfo(m)
                val signedIn = st?.signedIn ?: info.signedIn
                val action = when {
                    signedIn -> listOfNotNull("Logged in", st?.account?.takeIf { it.isNotBlank() }, "Manage").joinToString(" · ")
                    isTv -> "Not logged in · OK to scan"
                    WebLoginSite.forMode(m) != null -> "Not logged in · Web login"
                    else -> "Not logged in · Scan to log in"
                }
                SettingRow(info.label, action) {
                    if (signedIn) vm.openAccount(m) else vm.startLogin(m, preferWeb = !isTv)
                }
            }
        }
    }
}

private fun onOff(v: Boolean) = if (v) "On" else "Off"

@Composable
private fun SettingsHeader(text: String) {
    Text(text, style = MaterialTheme.typography.titleMedium, color = LocalAccent.current, modifier = Modifier.padding(top = 14.dp, bottom = 2.dp))
}

@Composable
private fun SettingRow(label: String, value: String, onClick: () -> Unit) {
    TvSurface(onClick = onClick, modifier = Modifier.fillMaxWidth().height(52.dp), shape = RoundedCornerShape(12.dp)) {
        Row(Modifier.fillMaxSize().padding(horizontal = 18.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(label, style = MaterialTheme.typography.bodyLarge, color = TvColors.text, modifier = Modifier.weight(1f))
            Text(value, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
        }
    }
}

// ------------------------------------------------------------------ companion

@Composable
fun CompanionPane(vm: AppViewModel) {
    val c = vm.companion
    val pairing = vm.pairing
    Column(Modifier.fillMaxSize().padding(top = 8.dp, end = if (LocalIsTv.current) 80.dp else 0.dp).focusRestorer(), verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Text("Desktop / NAS companion", style = MaterialTheme.typography.headlineSmall, color = TvColors.text)
        Text(
            "After you turn on \"Living room companion service\" in MyDouyin on the computer, the TV can sync subscriptions, logins and watch records in one click, and hand YouTube signing, Douyin/TikTok signing and the MyTV engine to the computer. When the computer is off, the TV works standalone as usual.",
            style = MaterialTheme.typography.bodyMedium,
            color = TvColors.textDim,
        )
        Row(
            Modifier.background(TvColors.surface, RoundedCornerShape(14.dp)).padding(18.dp).fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(12.dp).background(if (c.online) TvColors.ok else if (c.paired) Color(0xFFFFB020) else TvColors.textFaint, RoundedCornerShape(6.dp)))
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    when {
                        c.online -> "Connected to ${c.peerName}"
                        c.paired -> "Paired with ${c.peerName}, currently offline"
                        else -> "Not paired"
                    },
                    style = MaterialTheme.typography.titleMedium,
                    color = TvColors.text,
                )
                if (c.capabilities.isNotEmpty()) Text("Capabilities: " + c.capabilities.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                if (c.lastSyncAt.isNotEmpty()) Text("Last sync: ${c.lastSyncAt}", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
            }
            if (c.paired) {
                PillButton("Sync now", vm::syncCompanion, selected = true)
                Spacer(Modifier.width(10.dp))
                PillButton("Unpair", vm::unpairCompanion)
            }
        }
        if (pairing != null) {
            PairingPad(vm, pairing)
            return@Column
        }
        PillButton(if (vm.peers == Load.Loading) "Searching the local network…" else "Search computers on the local network", vm::discoverCompanions, leading = "⌕")
        when (val p = vm.peers) {
            null, Load.Loading -> Unit
            is Load.Failed -> Text(p.error.message, color = TvColors.danger)
            is Load.Ready -> if (p.value.isEmpty()) {
                Text("Not found. Make sure the computer and TV are on the same Wi-Fi and \"Living room companion service\" is on.", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
            } else {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(12.dp), contentPadding = PaddingValues(4.dp)) {
                    items(p.value, key = { "${it.host}:${it.port}" }) { peer ->
                        TvSurface(onClick = { vm.beginPairing(peer) }, modifier = Modifier.size(width = 220.dp, height = 84.dp), shape = RoundedCornerShape(14.dp)) {
                            Column(Modifier.padding(14.dp)) {
                                Text(peer.name.ifEmpty { peer.host }, style = MaterialTheme.typography.titleSmall, color = TvColors.text)
                                Text("${peer.host}:${peer.port} · ${peer.version}", style = MaterialTheme.typography.labelSmall, color = TvColors.textDim)
                            }
                        }
                    }
                }
            }
        }
    }
}

/** 6-digit pairing code typed with the D-pad (and the number keys on remotes that have them). */
@Composable
private fun PairingPad(vm: AppViewModel, p: PairUi) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text("Enter the 6-digit pairing code shown on “${p.peer.name.ifEmpty { p.peer.host }}”", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            (0 until 6).forEach { i ->
                Text(
                    p.code.getOrNull(i)?.toString() ?: "",
                    style = MaterialTheme.typography.headlineMedium,
                    color = TvColors.text,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.size(width = 52.dp, height = 64.dp).background(TvColors.surface, RoundedCornerShape(10.dp)).padding(top = 10.dp),
                )
            }
        }
        if (p.error.isNotEmpty()) Text(p.error, color = TvColors.danger, style = MaterialTheme.typography.bodySmall)
        if (p.busy) Text("Pairing…", color = TvColors.textDim, style = MaterialTheme.typography.bodySmall)
        listOf(listOf("1", "2", "3", "4", "5"), listOf("6", "7", "8", "9", "0", "⌫")).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { d -> PillButton(d, { vm.pairDigit(d) }) }
            }
        }
        PillButton("Cancel", vm::cancelPairing)
    }
}
