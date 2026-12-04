package theme

import "testing"

// GNU screen drops truecolor unless configured, so its COLORTERM is not trusted; tmux's screen* TERM
// still is, and ORB_TRUE_COLOR overrides both (pi 1.8 #10618).
func TestDetectColorModeUnderScreenAndTmux(t *testing.T) {
	for _, test := range []struct {
		env  map[string]string
		want ColorMode
	}{
		{map[string]string{"TERM": "screen-256color", "COLORTERM": "truecolor"}, Color256},
		{map[string]string{"TERM": "screen.xterm-direct", "COLORTERM": "truecolor"}, TrueColor},
		{map[string]string{"TERM": "screen-256color", "COLORTERM": "truecolor", "TMUX": "/tmp/tmux-1/default,1,0"}, TrueColor},
		{map[string]string{"TERM": "screen-256color", EnvTrueColor: "1"}, TrueColor},
		{map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", EnvTrueColor: "0"}, Color256},
	} {
		if got := DetectColorMode(test.env); got != test.want {
			t.Errorf("DetectColorMode(%v) = %s, want %s", test.env, got, test.want)
		}
	}
}
