// Package schedule：重复规则 / 免打扰已下沉至 core/foundation/recurrence，此处保留别名与转发以兼容现有引用方。
package schedule

import (
	"math"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/recurrence"
)

type Repeat = recurrence.Repeat
type QuietHours = recurrence.QuietHours

var RepeatLabel = recurrence.RepeatLabel

func jsRound(f float64) float64   { return math.Floor(f + 0.5) }
func local(ms int64) time.Time    { return time.UnixMilli(ms).In(time.Local) }
func DescribeRepeat(r *Repeat) string         { return recurrence.DescribeRepeat(r) }
func SanitizeRepeat(raw any) *Repeat          { return recurrence.SanitizeRepeat(raw) }
func NextOccurrence(r Repeat, a, b int64) int64 { return recurrence.NextOccurrence(r, a, b) }
func ValidHHMM(v any) bool                    { return recurrence.ValidHHMM(v) }
func InQuiet(q QuietHours, at int64) bool     { return recurrence.InQuiet(q, at) }
func QuietEndsAt(q QuietHours, at int64) int64 { return recurrence.QuietEndsAt(q, at) }
func FirstRun(hhmm string, r Repeat, now int64) int64 {
	return recurrence.FirstRun(hhmm, r, now)
}
