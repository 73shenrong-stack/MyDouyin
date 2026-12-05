package hg

import (
	"regexp"
	"strings"
)

var (
	reAllEps     = regexp.MustCompile(`^(?:全|共)\s*(\d+)\s*集$`)
	reUpdatedEps = regexp.MustCompile(`^更新至\s*第?\s*(\d+)\s*集$`)
	reMonthDay   = regexp.MustCompile(`(\d+)月(\d+)日`)
	reReleaseOn  = regexp.MustCompile(`^(\d{1,2}-\d{1,2})\s*上线$`)
)

var statusEnglish = map[string]string{
	"已完结":  "Completed",
	"连载中":  "Ongoing",
	"已停更":  "Discontinued",
	"今日更新": "Updated today",
	"暂未上线": "Not released yet",
	"待上线":  "Upcoming",
	"已上线":  "Released",
}

// EnglishStatus rewrites the Chinese status strings Hongguo sends ("全80集",
// "更新至第12集", "已完结" ...) into English for display. It is display-only:
// callers must keep comparing against the original text. Unknown text is
// returned unchanged.
func EnglishStatus(s string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	compact := strings.Join(strings.Fields(t), "")
	if v, ok := statusEnglish[compact]; ok {
		return v
	}
	if m := reAllEps.FindStringSubmatch(compact); m != nil {
		return m[1] + " eps"
	}
	if m := reUpdatedEps.FindStringSubmatch(compact); m != nil {
		return "Updated to ep " + m[1]
	}
	if m := reReleaseOn.FindStringSubmatch(compact); m != nil {
		return m[1] + " release"
	}
	return reMonthDay.ReplaceAllString(t, "$1/$2")
}
