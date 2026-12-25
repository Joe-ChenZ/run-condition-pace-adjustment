package main

import (
	"fmt"
	"strings"
)

func formatMessage(name string, blocks []paceBlock) string {
	var sb strings.Builder
	fmt.Fprintln(&sb, name)
	for _, block := range blocks {
		when := block.Start.Format("3 PM")
		if !block.End.Equal(block.Start) {
			when += "-" + block.End.Format("3 PM")
		}
		pace := formatPace(block.pace.Fast) + "-" + formatPace(block.pace.Slow)
		if block.tooHot {
			pace = "too hot outside"
		}

		fmt.Fprintf(&sb, "suggested pace: %s %s\n", when, pace)
	}
	return sb.String()
}
