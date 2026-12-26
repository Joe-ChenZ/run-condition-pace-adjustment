package pace

import (
	"errors"
	"fmt"
	"time"
)

// ForecastHour is the forecast for one hour, always in °F.
type ForecastHour struct {
	Start      time.Time
	Conditions // direct embeddings, f.Conditions and f.TempF both work
}

func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func restOfDay(hours []ForecastHour) []ForecastHour {
	// drop forecasts that are not in the same day
	var out []ForecastHour
	for _, hour := range hours {
		if !sameDate(hours[0].Start, hour.Start) {
			return out
		}
		out = append(out, hour)
	}
	return out
}

// Block is a run of hours with the same pace. End is the start of the last hour.
type Block struct {
	Start, End time.Time
	Pace       Range
	TooHot     bool
}

// Group merges consecutive hours with the same pace.
func Group(base Range, hours []ForecastHour) ([]Block, error) {
	var blocks []Block
	for _, h := range hours {
		pace, err := adjustPace(base, h.Conditions)
		tooHot := errors.Is(err, errTooHot)
		if err != nil && !tooHot {
			return nil, fmt.Errorf("adjust pace at %s: %w", h.Start, err)
		}

		// Same pace as the previous hour: extend that block.
		if n := len(blocks); n > 0 && blocks[n-1].Pace == pace && blocks[n-1].TooHot == tooHot {
			blocks[n-1].End = h.Start
			continue
		}
		blocks = append(blocks, Block{Start: h.Start, End: h.Start, Pace: pace, TooHot: tooHot})
	}
	return blocks, nil
}
