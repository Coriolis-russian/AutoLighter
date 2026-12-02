// Package light measures brightness and decides when to switch themes.
package light

import (
	"errors"
	"math"
)

type Source string

var ErrIncompleteFrame = errors.New("incomplete camera frame")

const (
	Frame  Source = "frame"
	Sensor Source = "sensor"
)

type Reading struct {
	Source  Source
	Percent float64
	Lux     float64 // Available for Sensor readings.
}

// Lux readings span several orders of magnitude. A logarithmic scale preserves
// the difference between dim indoor readings as well as readings in daylight.
func FromLux(lux float64) (Reading, error) {
	if lux < 0 || math.IsNaN(lux) || math.IsInf(lux, 0) {
		return Reading{}, errors.New("invalid ambient light reading")
	}
	return Reading{Sensor, min(100, 100*math.Log1p(lux)/math.Log1p(100000)), lux}, nil
}

// FramePercent maps mean pixel brightness (0–100, with 100 for white) to the
// webcam scale. A frame averaging half of full white fills the meter.
func FramePercent(meanPercent float64) float64 {
	return min(100, 2*meanPercent)
}

// MeanBGRA respects the bitmap's row padding and orientation. Integer Rec.709
// weights sum to 10,000. The alpha channel does not describe illumination.
func MeanBGRA(data []byte, start, width, height, stride int32) (Reading, error) {
	rowBytes := int64(width) * 4
	first := int64(start)
	last := first + int64(height-1)*int64(stride)
	if width <= 0 || height <= 0 || min(first, last) < 0 ||
		max(first, last)+rowBytes > int64(len(data)) ||
		(height > 1 && int64(stride) < rowBytes && int64(stride) > -rowBytes) {
		return Reading{}, ErrIncompleteFrame
	}
	var sum uint64
	for y := int32(0); y < height; y++ {
		offset := first + int64(y)*int64(stride)
		row := data[offset : offset+rowBytes]
		for x := 0; x < len(row); x += 4 {
			sum += 722*uint64(row[x]) + 7152*uint64(row[x+1]) + 2126*uint64(row[x+2])
		}
	}
	const weightedWhite = 255 * 10_000
	pixels := float64(width) * float64(height)
	meanPercent := float64(sum) / ((weightedWhite / 100) * pixels)
	return Reading{Source: Frame, Percent: FramePercent(meanPercent)}, nil
}

// Band holds the light-theme threshold and the width of the buffer below it.
// Both are measured on the 0–100 brightness scale.
type Band struct {
	Threshold int
	Tolerance int
}

const MinTolerance = 5

func NewBand(threshold, tolerance int) Band {
	threshold = max(MinTolerance, min(100, threshold))
	tolerance = max(MinTolerance, min(tolerance, threshold))
	return Band{threshold, tolerance}
}

func (b Band) Lower() int { return b.Threshold - b.Tolerance }

// Target keeps the current theme in [Lower(), Threshold). The lower edge
// itself is still in the buffer. Reaching Threshold selects light.
func (b Band) Target(percent float64) (light, decided bool) {
	switch {
	case percent < float64(b.Lower()):
		return false, true
	case percent >= float64(b.Threshold):
		return true, true
	default:
		return false, false
	}
}
