package main

import (
	"testing"
	"time"
)

func TestChatTurnTimeout(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  time.Duration
		bad   bool
	}{
		{"", 0, false},
		{"1h", time.Hour, false},
		{"30m", 30 * time.Minute, false},
		{"1.5s", 1500 * time.Millisecond, false},
		{"invalid", 0, true},
		{"0", 0, true},
		{"0s", 0, true},
		{"-1m", 0, true},
		{"1", 0, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			got, err := chatTurnTimeout(tc.value)
			if (err != nil) != tc.bad || got != tc.want {
				t.Fatalf("chatTurnTimeout(%q)=(%v,%v), want (%v, error=%t)", tc.value, got, err, tc.want, tc.bad)
			}
		})
	}
}
