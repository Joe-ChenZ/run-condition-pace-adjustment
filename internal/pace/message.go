package pace

import (
	"fmt"
	"strings"
)

func formatMessage(name string, blocks []Block) string {
	var sb strings.Builder
	fmt.Fprintln(&sb, name)
	for _, block := range blocks {
		when := block.Start.Format("3 PM")
		if !block.End.Equal(block.Start) {
			when += "-" + block.End.Format("3 PM")
		}
		pace := formatPace(block.Pace.Fast) + "-" + formatPace(block.Pace.Slow)
		if block.TooHot {
			pace = "too hot outside"
		}

		fmt.Fprintf(&sb, "suggested pace: %s %s\n", when, pace)
	}
	return sb.String()
}
