//go:build android || (!darwin && !windows && !linux)

package media

import (
	"context"
	"errors"
	"time"
)

func decodeSubtitlePCM(context.Context, string, time.Duration, func(time.Duration, []int16) bool) error {
	return errors.New("This platform has no system audio decoder available for AI subtitles")
}
