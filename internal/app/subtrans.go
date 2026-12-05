package app

import (
	"testing"
	"unicode"
	"context"
	"strings"
	"time"

	"douyin/internal/aisub"
	"douyin/internal/bili"
	"douyin/internal/tvbox"
)

// isEnglishSubtitleLang reports whether a subtitle track's language code or
// name is English, i.e. needs no translation.
func isEnglishSubtitleLang(lang string) bool {
	low := strings.ToLower(strings.TrimSpace(lang))
	return low == "en" || strings.HasPrefix(low, "en-") || strings.HasPrefix(low, "en_") ||
		low == "eng" || low == "english" || strings.HasPrefix(low, "english")
}

// subtitleSourceCode maps a track language to a translation source code, "auto"
// when it is unknown.
func subtitleSourceCode(lang string) string {
	low := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case strings.HasPrefix(low, "zh"), strings.HasPrefix(low, "ai-zh"), strings.Contains(low, "chinese"), strings.Contains(low, "中"):
		return "zh-CN"
	case strings.HasPrefix(low, "ja"):
		return "ja"
	case strings.HasPrefix(low, "ko"):
		return "ko"
	}
	return "auto"
}

// wantSubTranslation says whether a track in lang is translated to English.
func (a *app) wantSubTranslation(lang string) bool {
	return !testing.Testing() && !a.subTranslateOff && !isEnglishSubtitleLang(lang) // tests never call the translator
}

// translateLines translates subtitle lines to English; lines that are plain
// ASCII are left alone.
func translateLines(ctx context.Context, lines []string, lang string) ([]string, error) {
	var idx []int
	var send []string
	for i, s := range lines {
		if strings.TrimSpace(s) == "" || isASCIIText(s) {
			continue
		}
		idx = append(idx, i)
		send = append(send, s)
	}
	out := append([]string(nil), lines...)
	if len(send) == 0 {
		return out, nil
	}
	res, err := aisub.TranslateTexts(ctx, send, subtitleSourceCode(lang), "en")
	if err != nil {
		return nil, err
	}
	for k, i := range idx {
		out[i] = res[k]
	}
	return out, nil
}

func isASCIIText(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func translateBiliCues(lang string, cues []bili.SubtitleCue) ([]bili.SubtitleCue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	lines := make([]string, len(cues))
	for i, c := range cues {
		lines[i] = c.Text
	}
	res, err := translateLines(ctx, lines, lang)
	if err != nil {
		return nil, err
	}
	out := append([]bili.SubtitleCue(nil), cues...)
	for i := range out {
		out[i].Text = res[i]
	}
	return out, nil
}

func translateTVCues(lang string, cues []tvbox.SubtitleCue) ([]tvbox.SubtitleCue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	lines := make([]string, len(cues))
	for i, c := range cues {
		lines[i] = c.Text
	}
	res, err := translateLines(ctx, lines, lang)
	if err != nil {
		return nil, err
	}
	out := append([]tvbox.SubtitleCue(nil), cues...)
	for i := range out {
		out[i].Text = res[i]
	}
	return out, nil
}

// needsEnglish reports whether text has letters outside ASCII (Chinese,
// Japanese, Korean, accented Latin, ...) and so is worth translating.
func needsEnglish(text string) bool {
	for _, r := range text {
		if r > 127 && unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// translateTextEN translates one text to English with the built-in free
// translator; target is ignored.
func translateTextEN(text, _ string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := aisub.TranslateTexts(ctx, []string{text}, "auto", "en")
	if err != nil {
		return "", err
	}
	return res[0], nil
}
