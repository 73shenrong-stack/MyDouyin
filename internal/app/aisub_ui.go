package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/media"
)

type aiSubOption struct {
	label string
	value string
}

var aiSubLangChoices = []aiSubOption{
	{label: "Auto-detect", value: ""},
	{label: "English (en)", value: "en"},
	{label: "Japanese (ja)", value: "ja"},
	{label: "Korean (ko)", value: "ko"},
	{label: "French (fr)", value: "fr"},
	{label: "German (de)", value: "de"},
	{label: "Spanish (es)", value: "es"},
	{label: "Russian (ru)", value: "ru"},
	{label: "Chinese (zh)", value: "zh"},
}

var aiSubTranslateChoices = []struct {
	label string
	mode  aisub.TranslateMode
}{
	{label: "Built-in free translation", mode: aisub.TranslateFree},
	{label: "Custom AI translation", mode: aisub.TranslateLLM},
	{label: "Transcribe only, no translation", mode: aisub.TranslateOff},
}

var aiSubTargetChoices = []aiSubOption{
	{label: "English", value: "en"},
	{label: "Simplified Chinese", value: "zh-CN"},
	{label: "Traditional Chinese", value: "zh-TW"},
}

// aiSubState owns the single active AI subtitle session and its Settings UI
// controls across all playback modes.
type aiSubState struct {
	cfg        aisub.Config
	autoEnable bool
	on         bool

	// dismissedKey remembers a stream the user explicitly turned AI subtitles
	// off for so autoEnable does not immediately re-enable it on the next frame.
	dismissedKey string

	activeKey   string
	activeMedia *media.Live
	activeCfg   aisub.Config
	session     aisub.Session
	cancel      context.CancelFunc
	startErr    string

	engine aisub.Engine

	// Settings dialog inputs and connection test state.
	urlBox      ui.Handle
	keyBox      ui.Handle
	modelBox    ui.Handle
	llmURLBox   ui.Handle
	llmKeyBox   ui.Handle
	llmModelBox ui.Handle
	showKey     bool
	showLLMKey  bool
	testBusy    bool
	testGen     int
	testOK      bool
	testMsg     string
}

func (a *app) aiSubEngine() aisub.Engine {
	if a.aiSub.engine == nil {
		a.aiSub.engine = aisub.NewEngine()
	}
	return a.aiSub.engine
}

func (a *app) closeAISubSession() {
	if a.aiSub.cancel != nil {
		a.aiSub.cancel()
		a.aiSub.cancel = nil
	}
	if a.aiSub.session != nil {
		a.aiSub.session.Close()
		a.aiSub.session = nil
	}
	a.aiSub.activeKey = ""
	a.aiSub.activeMedia = nil
	a.aiSub.startErr = ""
}

func (a *app) setAISubEnabled(on bool, currentKey string) {
	if on {
		if err := a.aiSub.cfg.Validate(); err != nil {
			a.toast = "Please configure AI subtitles first: " + err.Error()
			a.openSettings(settingsAISub)
			return
		}
		a.aiSub.on = true
		a.aiSub.dismissedKey = ""
		a.aiSub.startErr = ""
		return
	}
	a.aiSub.on = false
	if currentKey != "" {
		a.aiSub.dismissedKey = currentKey
	}
	a.closeAISubSession()
}

func (a *app) testAISubConfig() {
	if a.aiSub.testBusy {
		return
	}
	cfg := a.aiSub.cfg.Normalized()
	if err := cfg.Validate(); err != nil {
		a.aiSub.testOK = false
		a.aiSub.testMsg = err.Error()
		return
	}
	a.aiSub.testGen++
	gen := a.aiSub.testGen
	a.aiSub.testBusy = true
	a.aiSub.testOK = false
	a.aiSub.testMsg = "Testing connection…"
	eng := a.aiSubEngine()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		msg, err := eng.TestConfig(ctx, cfg)
		a.post(func() {
			if a.aiSub.testGen != gen {
				return
			}
			a.aiSub.testBusy = false
			if err != nil {
				a.aiSub.testOK = false
				a.aiSub.testMsg = err.Error()
				return
			}
			a.aiSub.testOK = true
			if strings.TrimSpace(msg) == "" {
				msg = "Connected"
			}
			a.aiSub.testMsg = msg
		})
	}()
}

// aiSubSettings renders the 设置 -> AI 字幕 page. Users supply their own cloud
// or local OpenAI-compatible endpoints; no model downloaders are included.
func (a *app) aiSubSettings(c *ui.Context, group func(string, func()), row func(string, string, func())) {
	textField := func(key string, box *ui.Handle, val *string, placeholder, label string, secret bool, show *bool) {
		ui.Row(c.Key(key+"-wrap")).Width(260).Height(32).PaddingX(10).Gap(6).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
			in := ui.TextInputBase(c.Key(key), val).Bind(box).Grow(1).Placeholder(placeholder).FontSize(12.5).Label(label)
			if secret && (show == nil || !*show) {
				in.Password()
			}
			if secret && show != nil {
				toggleLabel := onOff(*show, "Hide", "Show")
				b := ui.ButtonBase(c.Key(key + "-vis")).Height(22).PaddingX(6).Radius(5).Center().FocusRing(false).Label(label + toggleLabel)
				if b.Hovered() || b.FocusVisible() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					ui.Text(c, toggleLabel).FontSize(11.5).TextColor(pal.muted).SingleLine()
				})
				if b.Clicked() {
					*show = !*show
				}
			}
		})
	}

	group("Speech recognition (OpenAI-compatible endpoint)", func() {
		row("Common templates", "Only fills in the address and model name below; nothing is downloaded. You must enter the API Key yourself", func() {
			ui.Row(c.Key("aisub-presets")).Wrap().Gap(6).Justify(ui.End).MaxWidth(280).Children(func() {
				for _, p := range aisub.Presets {
					active := strings.EqualFold(strings.TrimRight(strings.TrimSpace(a.aiSub.cfg.BaseURL), "/"), p.BaseURL)
					b := ui.ButtonBase(c.Key("aisub-preset-"+p.Name)).Height(26).PaddingX(10).Radius(13).Center().FocusRing(false).
						Label("Fill in "+p.Name+" template").Border(1, onOff(active, pal.accent, pal.hairline))
					b.Background(onOff(active, pal.accent.Alpha(0.14), onOff(b.Hovered() || b.FocusVisible(), pal.press, pal.pillBg)))
					b.Children(func() {
						ui.Text(c, p.Name).FontSize(12).FontWeight(onOff(active, 600, 400)).TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
					})
					if b.Clicked() {
						a.aiSub.cfg.BaseURL = p.BaseURL
						a.aiSub.cfg.Model = p.Model
						a.aiSub.testMsg = ""
						a.toast = "Filled in " + p.Name + " template: " + p.Note
					}
				}
			})
		})
		row("Endpoint address", "Compatible with /v1/audio/transcriptions; supports cloud or self-hosted local services", func() {
			textField("aisub-url", &a.aiSub.urlBox, &a.aiSub.cfg.BaseURL, "https://api.groq.com/openai/v1", "Speech recognition endpoint address", false, nil)
		})
		row("API Key", "Stored only in local settings; can be left empty for a local whisper-server", func() {
			textField("aisub-key", &a.aiSub.keyBox, &a.aiSub.cfg.APIKey, "sk-...", "Speech recognition API Key", true, &a.aiSub.showKey)
		})
		row("Model name", "e.g. whisper-large-v3-turbo or FunAudioLLM/SenseVoiceSmall", func() {
			textField("aisub-model", &a.aiSub.modelBox, &a.aiSub.cfg.Model, "whisper-large-v3-turbo", "Speech recognition model name", false, nil)
		})
		row("Source language", "For mixed-language foreign content, keep \"Auto-detect\"", func() {
			labels := make([]string, len(aiSubLangChoices))
			cur := aiSubLangChoices[0].label
			for i, ch := range aiSubLangChoices {
				labels[i] = ch.label
				if ch.value == a.aiSub.cfg.Language {
					cur = ch.label
				}
			}
			if ui.Select(c.Key("aisub-lang"), &cur, labels).Width(150).Label("Recognition source language").Changed() {
				for _, ch := range aiSubLangChoices {
					if ch.label == cur {
						a.aiSub.cfg.Language = ch.value
						break
					}
				}
			}
		})
		row("Connection test", a.aiSubTestSummary(), func() {
			b := ui.Button(c.Key("aisub-test"), onOff(a.aiSub.testBusy, "Testing…", "Test connection"))
			if a.aiSub.testBusy {
				b.Disabled(true)
			} else if b.Clicked() {
				a.testAISubConfig()
			}
		})
	})

	group("Translation & display", func() {
		row("Translation method", "Uses built-in free translation by default; you can switch to a custom LLM endpoint", func() {
			labels := make([]string, len(aiSubTranslateChoices))
			cur := aiSubTranslateChoices[0].label
			for i, ch := range aiSubTranslateChoices {
				labels[i] = ch.label
				if ch.mode == a.aiSub.cfg.TranslateMode {
					cur = ch.label
				}
			}
			if ui.Select(c.Key("aisub-tr-mode"), &cur, labels).Width(150).Label("Subtitle translation method").Changed() {
				for _, ch := range aiSubTranslateChoices {
					if ch.label == cur {
						a.aiSub.cfg.TranslateMode = ch.mode
						break
					}
				}
			}
		})
		if a.aiSub.cfg.TranslateMode != aisub.TranslateOff {
			row("Target language", "Recognized foreign-language subtitles are translated into this language", func() {
				labels := make([]string, len(aiSubTargetChoices))
				target := a.aiSub.cfg.Normalized().TargetLang
				cur := aiSubTargetChoices[0].label
				for i, ch := range aiSubTargetChoices {
					labels[i] = ch.label
					if ch.value == target {
						cur = ch.label
					}
				}
				if ui.Select(c.Key("aisub-target"), &cur, labels).Width(150).Label("Translation target language").Changed() {
					for _, ch := range aiSubTargetChoices {
						if ch.label == cur {
							a.aiSub.cfg.TargetLang = ch.value
							break
						}
					}
				}
			})
			row("Bilingual display", "Also show the recognized original text below the translation", func() {
				ui.Switch(c.Key("aisub-bilingual"), &a.aiSub.cfg.Bilingual).Label("AI subtitles bilingual toggle")
			})
		}
		row("Auto-enable when no subtitles", "Starts automatically when a video has no subtitles and the endpoint above is filled in (off by default to avoid unexpected usage charges)", func() {
			ui.Switch(c.Key("aisub-auto"), &a.aiSub.autoEnable).Label("Auto-enable AI subtitles when there are none")
		})
	})

	if a.aiSub.cfg.TranslateMode == aisub.TranslateLLM {
		group("Custom AI translation endpoint (OpenAI-compatible Chat Completions)", func() {
			row("Endpoint address", "Calls /chat/completions to translate subtitles in batches", func() {
				textField("aisub-llm-url", &a.aiSub.llmURLBox, &a.aiSub.cfg.LLMBaseURL, "https://api.openai.com/v1", "AI translation endpoint address", false, nil)
			})
			row("API Key", "Leave empty to reuse the speech recognition API Key above", func() {
				textField("aisub-llm-key", &a.aiSub.llmKeyBox, &a.aiSub.cfg.LLMAPIKey, "Empty = reuse key above", "AI translation API Key", true, &a.aiSub.showLLMKey)
			})
			row("Model name", "e.g. gpt-4o-mini, deepseek-chat, qwen-turbo", func() {
				textField("aisub-llm-model", &a.aiSub.llmModelBox, &a.aiSub.cfg.LLMModel, "gpt-4o-mini", "AI translation model name", false, nil)
			})
		})
	}
}

func (a *app) aiSubTestSummary() string {
	if a.aiSub.testMsg != "" {
		if a.aiSub.testBusy {
			return a.aiSub.testMsg
		}
		if a.aiSub.testOK {
			return "Available: " + a.aiSub.testMsg
		}
		return "Failed: " + a.aiSub.testMsg
	}
	if err := a.aiSub.cfg.Validate(); err != nil {
		return err.Error()
	}
	return "Configuration complete. Click to verify the endpoint"
}

// aiSubMenuItems appends the shared AI real-time subtitle toggle and settings
// shortcut to any player's subtitle menu.
func (a *app) aiSubMenuItems(c *ui.Context, keyPrefix, currentKey string, closeMenu, onEnable func()) {
	ui.Box(c).FillWidth().Height(1).Margin(3, 0, 3, 0).Background(ui.RGBA(255, 255, 255, 0.12))
	label := "AI live subtitles"
	if !a.aiSub.cfg.Ready() {
		label = "AI live subtitles (not configured)"
	}
	if choice(c.Key(keyPrefix+"-ai-toggle"), label, a.aiSub.on).Clicked() {
		if closeMenu != nil {
			closeMenu()
		}
		if a.aiSub.on {
			a.setAISubEnabled(false, currentKey)
		} else {
			a.setAISubEnabled(true, currentKey)
			if a.aiSub.on && onEnable != nil {
				onEnable()
			}
		}
	}
	if choice(c.Key(keyPrefix+"-ai-settings"), "Configure AI subtitles…", false).Clicked() {
		if closeMenu != nil {
			closeMenu()
		}
		a.openSettings(settingsAISub)
	}
}

// syncAndDrawAISubtitle advances the active AI subtitle session for src and
// renders either the active bilingual cue or a compact status badge.
// It returns true while AI subtitles are enabled for this stream.
func (a *app) syncAndDrawAISubtitle(c *ui.Context, keyPrefix string, src aisub.StreamSource, at time.Duration, paused, hasNativeSubtitle bool, bottomInset, stageH float32) bool {
	if src.Key == "" {
		a.closeAISubSession()
		return false
	}
	if !a.aiSub.on {
		if a.aiSub.autoEnable && !hasNativeSubtitle && a.aiSub.cfg.Ready() && a.aiSub.dismissedKey != src.Key {
			a.aiSub.on = true
		} else {
			if a.aiSub.session != nil {
				a.closeAISubSession()
			}
			return false
		}
	}

	cfg := a.aiSub.cfg.Normalized()
	if !cfg.Ready() {
		a.aiSub.on = false
		a.closeAISubSession()
		return false
	}

	playback, _ := src.Media.(*media.Live)
	needStart := a.aiSub.activeKey != src.Key || a.aiSub.activeMedia != playback || a.aiSub.activeCfg != cfg || (a.aiSub.session == nil && a.aiSub.startErr == "")
	if needStart {
		a.closeAISubSession()
		ctx, cancel := context.WithCancel(context.Background())
		sess, err := a.aiSubEngine().Start(ctx, cfg, src, func() {
			a.post(func() {})
		})
		a.aiSub.activeKey = src.Key
		a.aiSub.activeMedia = playback
		a.aiSub.activeCfg = cfg
		if err != nil {
			cancel()
			a.aiSub.startErr = err.Error()
		} else {
			a.aiSub.cancel = cancel
			a.aiSub.session = sess
		}
	}

	if a.aiSub.session != nil {
		a.aiSub.session.UpdatePlayhead(at, paused)
		st, cue, ok := a.aiSub.session.Snapshot(at)
		if !a.clear {
			if ok {
				a.drawAISubCue(c, keyPrefix, cue, cfg.Bilingual, bottomInset, stageH)
			} else if st.Kind == aisub.StatusPreparing || st.Kind == aisub.StatusError {
				a.drawAISubStatus(c, keyPrefix, st, bottomInset)
			}
		}
		return true
	}

	if a.aiSub.startErr != "" && !a.clear {
		a.drawAISubStatus(c, keyPrefix, aisub.Status{Kind: aisub.StatusError, Detail: a.aiSub.startErr}, bottomInset)
	}
	return true
}

func (a *app) drawAISubCue(c *ui.Context, keyPrefix string, cue aisub.Cue, bilingual bool, bottomInset, stageH float32) {
	primary := strings.TrimSpace(cue.Translated)
	secondary := ""
	if primary == "" {
		primary = strings.TrimSpace(cue.Text)
	} else if bilingual && strings.TrimSpace(cue.Text) != "" && strings.TrimSpace(cue.Text) != primary {
		secondary = strings.TrimSpace(cue.Text)
	}
	if primary == "" {
		return
	}
	ui.Column(c.Key(keyPrefix + "-ai-sub-layer")).Absolute().Left(48).Right(48).Bottom(bottomInset).
		AlignItems(ui.Center).PassThrough().ZIndex(18).Children(func() {
		size := a.subtitleFont(stageH)
		ui.Column(c.Key(keyPrefix+"-ai-sub-pill")).MaxWidth(size*44).Padding(size*0.38, size*0.85).Gap(3).Radius(10).
			AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.72)).PassThrough().Children(func() {
			ui.Text(c, primary).FontSize(size).FontWeight(600).TextColor(white).TextAlign(ui.Center).MaxLines(3).PassThrough()
			if secondary != "" {
				ui.Text(c, secondary).FontSize(size * 0.78).TextColor(ui.RGBA(255, 255, 255, 0.78)).TextAlign(ui.Center).MaxLines(2).PassThrough()
			}
		})
	})
}

func (a *app) drawAISubStatus(c *ui.Context, keyPrefix string, st aisub.Status, bottomInset float32) {
	msg := strings.TrimSpace(st.Detail)
	if msg == "" {
		if st.Kind == aisub.StatusPreparing {
			msg = "AI subtitles starting…"
		} else {
			return
		}
	}
	bg := ui.RGBA(0, 0, 0, 0.62)
	fg := ui.RGBA(255, 255, 255, 0.85)
	if st.Kind == aisub.StatusError {
		bg = ui.RGBA(127, 29, 29, 0.78)
		fg = ui.RGB(254, 226, 226)
		if !strings.HasPrefix(msg, "AI subtitles") {
			msg = "AI subtitles: " + msg
		}
	}
	ui.Row(c.Key(keyPrefix + "-ai-sub-status")).Absolute().Left(48).Right(48).Bottom(bottomInset).
		Justify(ui.Center).AlignItems(ui.End).PassThrough().ZIndex(18).Children(func() {
		ui.Box(c).Padding(5, 12).Radius(8).Background(bg).PassThrough().Children(func() {
			ui.Text(c, msg).FontSize(12).FontWeight(500).TextColor(fg).MaxLines(2).TextAlign(ui.Center).PassThrough()
		})
	})
}
