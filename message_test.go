package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestFormatMessage(t *testing.T) {
	at := func(hour int) time.Time {
		return time.Date(2026, time.December, 23, hour, 0, 0, 0, time.UTC)
	}
	pace := PaceRange{Fast: 7 * time.Minute, Slow: 8 * time.Minute}

	tests := []struct {
		name   string
		blocks []paceBlock
		want   string
	}{
		{
			name:   "several hours",
			blocks: []paceBlock{{Start: at(10), End: at(15), pace: pace}},
			want:   "austin\nsuggested pace: 10 AM-3 PM 7:00-8:00\n",
		},
		{
			name:   "one hour",
			blocks: []paceBlock{{Start: at(10), End: at(10), pace: pace}},
			want:   "austin\nsuggested pace: 10 AM 7:00-8:00\n",
		},
		{
			name:   "too hot",
			blocks: []paceBlock{{Start: at(10), End: at(15), tooHot: true}},
			want:   "austin\nsuggested pace: 10 AM-3 PM too hot outside\n",
		},
		{
			name: "blocks stay in order",
			blocks: []paceBlock{
				{Start: at(10), End: at(11), pace: pace},
				{Start: at(12), End: at(15), tooHot: true},
			},
			want: "austin\nsuggested pace: 10 AM-11 AM 7:00-8:00\nsuggested pace: 12 PM-3 PM too hot outside\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, formatMessage("austin", tt.blocks))
		})
	}
}
