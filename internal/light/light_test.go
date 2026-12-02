package light

import (
	"math"
	"testing"
)

func TestBandLimits(t *testing.T) {
	for threshold := -5; threshold <= 105; threshold++ {
		for tolerance := -1; tolerance <= 101; tolerance++ {
			b := NewBand(threshold, tolerance)
			if b.Threshold != max(5, min(100, threshold)) || b.Tolerance != max(5, min(tolerance, b.Threshold)) ||
				b.Lower() < 0 || b.Threshold-b.Lower() != b.Tolerance {
				t.Fatalf("invalid band for threshold %d, width %d: %+v", threshold, tolerance, b)
			}
		}
	}
	if b := NewBand(99, 30); b.Lower() != 69 || b.Threshold != 99 {
		t.Fatal(b)
	}
}

func TestHysteresisAtEdges(t *testing.T) {
	b := NewBand(50, 5)
	for _, tc := range []struct {
		reading        float64
		light, decided bool
	}{
		{0, false, true}, {math.Nextafter(45, 0), false, true}, {45, false, false}, {47, false, false},
		{math.Nextafter(50, 0), false, false}, {50, true, true}, {51, true, true}, {100, true, true},
	} {
		l, ok := b.Target(tc.reading)
		if ok != tc.decided || l != tc.light {
			t.Errorf("at %v: %v, %v", tc.reading, l, ok)
		}
	}
	for _, threshold := range []int{5, 100} {
		edge := NewBand(threshold, 5)
		if _, set := edge.Target(float64(edge.Lower())); set {
			t.Fatalf("the left handle must hold the current theme: %+v", edge)
		}
		if l, set := edge.Target(float64(threshold)); !l || !set {
			t.Fatalf("the threshold must select light: %+v", edge)
		}
	}
}

func TestPixelMeanAndSensorScale(t *testing.T) {
	// Black and 60%-gray rows average to 30% of full white. Apply the scale
	// after averaging so the brighter row contributes its full value.
	pixels := []byte{0, 0, 0, 255, 255, 0, 255, 0, 153, 153, 153, 0}
	for _, layout := range [][2]int32{{0, 8}, {8, -8}} {
		r, err := MeanBGRA(pixels, layout[0], 1, 2, layout[1])
		if err != nil || r.Percent != 60 {
			t.Fatalf("row padding: %+v %v", r, err)
		}
	}
	r, err := MeanBGRA([]byte{0, 0, 255, 0}, 0, 1, 1, 4)
	if err != nil || math.Abs(r.Percent-42.52) > 1e-8 {
		t.Fatalf("red luma: %+v %v", r, err)
	}
	if _, err := MeanBGRA(pixels, 0, 2, 2, 4); err == nil {
		t.Fatal("accepted overlapping pixel rows")
	}
	if _, err := MeanBGRA(pixels, 0, 1, 2, -8); err == nil {
		t.Fatal("accepted out-of-bounds row")
	}
	dim, _ := FromLux(1)
	bright, _ := FromLux(500)
	sun, _ := FromLux(120000)
	if dim.Percent >= bright.Percent || bright.Percent >= sun.Percent || sun.Percent != 100 {
		t.Fatal(dim, bright, sun)
	}
	if _, err := FromLux(math.NaN()); err == nil {
		t.Fatal("accepted invalid sensor report")
	}
}

func TestWebcamBrightnessScale(t *testing.T) {
	for _, tc := range []struct {
		gray byte
		want float64
	}{
		{0, 0},
		{120, 94.117647}, // About 47% of full white.
		{127, 99.607843},
		{128, 100},
		{255, 100},
	} {
		frame := []byte{tc.gray, tc.gray, tc.gray, 255}
		r, err := MeanBGRA(frame, 0, 1, 1, 4)
		if err != nil || r.Source != Frame || math.Abs(r.Percent-tc.want) > 1e-6 {
			t.Errorf("gray %d: got %+v, %v; want %f%%", tc.gray, r, err, tc.want)
		}
	}
}
