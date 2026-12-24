package main

import (
	"errors"
	"testing"
	"time"
)

func TestAdjustPace(t *testing.T) {
	base := PaceRange{Fast: 9 * time.Minute, Slow: 10 * time.Minute}

	tests := []struct {
		name     string
		temp     float64
		dewPoint float64
		wantFast string
		wantSlow string
		wantErr  error
	}{
		{"top of no-adjustment band", 60, 40, "9:00", "10:00", nil},
		{"fraction above 100", 60.4, 40, "9:00", "10:03", nil},
		{"top of 101-110 band", 65, 45, "9:00", "10:03", nil},
		{"middle of 141-150 band", 78, 67, "9:16", "10:27", nil},
		{"top of last band", 100, 80, "9:43", "11:00", nil},
		{"above last band", 100.1, 80, "", "", errTooHot},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := adjustPace(base, Conditions{TempF: tt.temp, DewPointF: tt.dewPoint})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if fast := formatPace(got.Fast); fast != tt.wantFast {
				t.Errorf("fast = %s, want %s", fast, tt.wantFast)
			}
			if slow := formatPace(got.Slow); slow != tt.wantSlow {
				t.Errorf("slow = %s, want %s", slow, tt.wantSlow)
			}
		})
	}
}

func TestFormatPace(t *testing.T) {
	tests := []struct {
		in   time.Duration
		want string
	}{
		{9*time.Minute + 5*time.Second, "9:05"},
		{10*time.Minute + 3*time.Second - 1, "10:03"},
		{9*time.Minute + 59*time.Second + 600*time.Millisecond, "10:00"},
	}
	for _, tt := range tests {
		if got := formatPace(tt.in); got != tt.want {
			t.Errorf("formatPace(%v) = %s, want %s", tt.in, got, tt.want)
		}
	}
}
