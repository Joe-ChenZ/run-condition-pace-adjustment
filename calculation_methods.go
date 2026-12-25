package main

import "errors"

var errTooHot = errors.New("too hot for hard running")

// slowdown is how much to slow down, as fractions: 0.03 means 3%.
type slowdown struct {
	Low  float64
	High float64
}

// tempDewBands must stay sorted by maxSum: the first match wins.
var tempDewBands = []struct {
	maxSum float64 // temp + dew point in °F, inclusive
	slow   slowdown
}{
	{100, slowdown{0, 0}},
	{110, slowdown{0, 0.005}},
	{120, slowdown{0.005, 0.01}},
	{130, slowdown{0.01, 0.02}},
	{140, slowdown{0.02, 0.03}},
	{150, slowdown{0.03, 0.045}},
	{160, slowdown{0.045, 0.06}},
	{170, slowdown{0.06, 0.08}},
	{180, slowdown{0.08, 0.10}},
}

// tempDewSlowdown is the default method: temperature plus dew point.
// It returns errTooHot when the sum is above the last band.
func tempDewSlowdown(c Conditions) (slowdown, error) {
	sum := c.TempF + c.DewPointF
	for _, b := range tempDewBands {
		if sum <= b.maxSum {
			return b.slow, nil
		}
	}
	return slowdown{}, errTooHot
}

// var maxWBGTF = 85.0

// func wbgtSlowdown(c Conditions) (slowdown, error) {
// 	if c.WBGTF > maxWBGTF {
// 		return slowdown{}, errTooHot
// 	}
// 	over := max(0, c.WBGTF-50)
// 	hot := max(0, c.WBGTF-75)
// 	extra := 0.0006 * hot * hot
// 	return slowdown{
// 		Low:  over*0.0010 + extra,
// 		High: over*0.0015 + extra,
// 	}, nil
// }
