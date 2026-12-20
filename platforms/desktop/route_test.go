package main

import (
	"math"
	"slices"
	"testing"
)

// The route's stops share its width: an equal pitch while every stop fits its share, natural
// widths with gaps of at least 12 otherwise, and when even that overflows the model gives way
// first, then the folder, the device and the reasoning, each down to 56.
func TestRouteLayout(t *testing.T) {
	near := func(got, want []float32) bool {
		return slices.EqualFunc(got, want, func(a, b float32) bool { return math.Abs(float64(a-b)) < 0.01 })
	}
	for _, tc := range []struct {
		name            string
		w               float32
		natural         []float32
		widths, centers []float32
		gap             float32
	}{
		{"equal pitch", 700, []float32{90, 60, 120, 40}, []float32{175, 175, 175, 175}, []float32{87.5, 262.5, 437.5, 612.5}, 0},
		{"equal pitch, three stops", 600, []float32{90, 60, 200}, []float32{200, 200, 200}, []float32{100, 300, 500}, 0},
		{"natural widths", 400, []float32{90, 60, 130, 50}, []float32{90, 60, 130, 50}, []float32{45, 143.33, 261.67, 375}, 23.33},
		{"natural widths, gaps at their least", 366, []float32{90, 60, 130, 50}, []float32{90, 60, 130, 50}, []float32{45, 132, 239, 341}, 12},
		{"the model gives way first", 340, []float32{90, 60, 130, 50}, []float32{90, 60, 104, 50}, []float32{45, 132, 226, 315}, 12},
		{"then the folder and the device", 300, []float32{90, 80, 130, 70}, []float32{82, 56, 56, 70}, []float32{41, 122, 190, 265}, 12},
		{"the reasoning last, all at 56", 180, []float32{90, 80, 130, 70}, []float32{56, 56, 56, 56}, []float32{28, 96, 164, 232}, 12},
		{"three stops skip the reasoning", 200, []float32{90, 80, 130}, []float32{64, 56, 56}, []float32{32, 104, 172}, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			widths, gap := routeLayout(tc.w, tc.natural)
			if !near(widths, tc.widths) || math.Abs(float64(gap-tc.gap)) > 0.01 {
				t.Fatalf("widths %v gap %v, want %v gap %v", widths, gap, tc.widths, tc.gap)
			}
			if xs := routeCenters(widths, gap); !near(xs, tc.centers) {
				t.Fatalf("centres %v, want %v", xs, tc.centers)
			}
		})
	}
}

// A hop rises 5% of the length it draws, kept between 4 and 8.
func TestHopHeight(t *testing.T) {
	for span, want := range map[float32]float32{40: 4, 120: 6, 400: 8} {
		if got := hopHeight(span); got != want {
			t.Fatalf("hop over %v rises %v, want %v", span, got, want)
		}
	}
}
