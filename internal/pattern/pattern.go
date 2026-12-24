// Package pattern detects intraday chart patterns.
package pattern

import (
	"math"
	"time"

	"niftybot/internal/market"
)

func extremes(c []market.Candle) (hi, lo float64) {
	hi, lo = c[0].H, c[0].L
	for _, k := range c {
		hi, lo = math.Max(hi, k.H), math.Min(lo, k.L)
	}
	return
}

func broke(c []market.Candle, level float64) bool {
	n := len(c)
	return c[n-1].C > level && c[n-2].C <= level
}

// flag: a sharp rise, a tight pullback, then a close above the pullback.
func (Flag) Find(c []market.Candle, a float64) (float64, bool) {
	n := len(c)
	for k := 3; k <= 8 && n-1-k-5 >= 0; k++ {
		cons, pole := c[n-1-k:n-1], c[n-1-k-5:n-1-k]
		gain := pole[4].C - pole[0].O
		hi, lo := extremes(cons)
		if gain >= 3*a && hi-lo <= 0.5*gain && lo >= pole[4].C-0.5*gain &&
			cons[k-1].C <= cons[0].C && broke(c, hi) {
			return lo, true
		}
	}
	return 0, false
}

// ascending triangle: flat resistance touched twice, rising lows, breakout.
func (Triangle) Find(c []market.Candle, a float64) (float64, bool) {
	n := len(c)
	if n < 21 {
		return 0, false
	}
	w := c[n-21 : n-1]
	res, low := extremes(w)
	touches, last := 0, -3
	for i, k := range w {
		if res-k.H <= 0.3*a && i-last >= 3 {
			touches, last = touches+1, i
		}
	}
	_, lo1 := extremes(w[:10])
	_, lo2 := extremes(w[10:])
	_, recent := extremes(w[14:])
	return recent, touches >= 2 && lo2 > lo1+0.3*a && res-low >= 1.5*a && broke(c, res)
}

// double bottom: two similar lows after a fall, then a close above the peak between them.
func (DoubleBottom) Find(c []market.Candle, a float64) (float64, bool) {
	n := len(c)
	if n < 16 {
		return 0, false
	}
	start := n - 31
	if start < 0 {
		start = 0
	}
	w := c[start : n-1]
	i := 0
	for x := range w[:len(w)-3] {
		if w[x].L < w[i].L {
			i = x
		}
	}
	j := -1
	for x := range w[:len(w)-2] {
		if (x-i >= 5 || i-x >= 5) && (j < 0 || w[x].L < w[j].L) {
			j = x
		}
	}
	if j < 0 || w[j].L-w[i].L > 0.5*a {
		return 0, false
	}
	low := w[i].L
	if j < i {
		i, j = j, i
	}
	neck, _ := extremes(w[i : j+1])
	before, _ := extremes(w[:i+1])
	return low, before > neck && neck-low >= 2*a && broke(c, neck)
}

// today keeps only the latest day's candles, so no pattern spans an overnight gap.
func today(c []market.Candle) []market.Candle {
	day := func(t int64) string { return time.Unix(t, 0).In(time.FixedZone("IST", 19800)).Format("0102") }
	i := len(c) - 1
	for i > 0 && day(c[i-1].T) == day(c[len(c)-1].T) {
		i--
	}
	return c[i:]
}

// Detector finds one bullish shape; its mirror image is the bearish one.
type Detector interface {
	Find(day []market.Candle, atr float64) (invalidation float64, ok bool)
	Names() (bull, bear string)
	Continuation() bool // continuation patterns must agree with the trend
}

type (
	Flag         struct{}
	Triangle     struct{}
	DoubleBottom struct{}
)

func (Flag) Names() (string, string)     { return "bull flag", "bear flag" }
func (Triangle) Names() (string, string) { return "ascending triangle", "descending triangle" }
func (DoubleBottom) Names() (string, string) {
	return "double bottom", "double top"
}
func (Flag) Continuation() bool         { return true }
func (Triangle) Continuation() bool     { return true }
func (DoubleBottom) Continuation() bool { return false }

// Engine runs every detector; add a new pattern by adding a Detector.
type Engine struct {
	Detectors []Detector
	Trend     func(c []market.Candle, dir int) bool
}

// Detect returns direction, the price that invalidates the setup and its name.
func (e Engine) Detect(all []market.Candle) (int, float64, string) {
	if len(all) < 35 {
		return 0, 0, ""
	}
	a := market.ATR(all)
	day := today(all)
	if len(day) < 9 || a <= 0 {
		return 0, 0, ""
	}
	flipped := make([]market.Candle, len(day))
	for i, k := range day {
		flipped[i] = market.Candle{T: k.T, O: -k.O, H: -k.L, L: -k.H, C: -k.C, V: k.V}
	}
	for _, d := range e.Detectors {
		bull, bear := d.Names()
		if level, ok := d.Find(day, a); ok && (!d.Continuation() || e.Trend(all, 1)) {
			return 1, level - 0.1*a, bull
		}
		if level, ok := d.Find(flipped, a); ok && (!d.Continuation() || e.Trend(all, -1)) {
			return -1, -level + 0.1*a, bear
		}
	}
	return 0, 0, ""
}
