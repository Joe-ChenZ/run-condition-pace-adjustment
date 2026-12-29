// Package pace adjusts a running pace for heat.
package pace

import (
	"fmt"
	"slices"
	"time"
)

type Range struct {
	Fast time.Duration
	Slow time.Duration
}

type Conditions struct {
	TempF     float64
	DewPointF float64
	// WBGTF     float64
	// maybe add more fields later
}

// alertAbove is the temp + dew point sum (°F) above which a notification is
// worth sending. Below it, the slowdown is only a few seconds per mile.
const alertAbove = 120

func (c Conditions) heatSum() float64 {
	return c.TempF + c.DewPointF
}

// needsAlert reports whether the heat slows people down enough to mention it.
func needsAlert(c Conditions) bool {
	return c.heatSum() > alertAbove
}

// AnyWarm reports whether any hour is warm enough for an alert.
func AnyWarm(hours []ForecastHour) bool {
	return slices.ContainsFunc(hours, func(h ForecastHour) bool { return needsAlert(h.Conditions) })
}

func adjustPace(base Range, condition Conditions) (Range, error) {
	slow, err := tempDewSlowdown(condition)
	if err != nil {
		return Range{}, err
	}
	return Range{
		Fast: time.Duration(float64(base.Fast) * (1 + slow.Low)),
		Slow: time.Duration(float64(base.Slow) * (1 + slow.High)),
	}, nil
}

// formatPace formats a pace as m:ss, rounded to the nearest second.
func formatPace(d time.Duration) string {
	secs := int(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}
