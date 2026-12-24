package main

import (
	"math"
	"niftybot/internal/market"
	"testing"
	"time"
)

// bars builds candles from closing prices; each opens at the previous close.
func bars(closes ...float64) []market.Candle {
	var c []market.Candle
	prev := closes[0]
	for i, x := range closes {
		c = append(c, market.Candle{int64(3000000 + i*900), prev, math.Max(prev, x) + 0.2, math.Min(prev, x) - 0.2, x, 100})
		prev = x
	}
	return c
}

func mirror(c []market.Candle) []market.Candle {
	out := make([]market.Candle, len(c))
	for i, k := range c {
		out[i] = market.Candle{k.T, 200 - k.O, 200 - k.L, 200 - k.H, 200 - k.C, k.V}
	}
	return out
}

func quiet(n int, tail ...float64) []market.Candle {
	var p []float64
	for i := 0; i < n; i++ {
		p = append(p, 100+0.2*float64(i%2))
	}
	return bars(append(p, tail...)...)
}

var fixtures = map[string][]market.Candle{
	"bull flag":          quiet(40, 101, 102, 103, 104, 105, 104.6, 104.4, 104.2, 106),
	"ascending triangle": quiet(40, 100, 101, 102, 103, 102, 101, 100.5, 101, 102, 103, 102, 101.5, 101.3, 101.8, 102.2, 103, 102.4, 102, 102.2, 102.6, 104),
	"double bottom":      quiet(30, 104, 103, 102, 101, 100, 98, 96, 97, 98, 99, 100, 99, 98, 97, 96.1, 97, 98, 99, 101),
}

var mirrored = map[string]string{"bull flag": "bear flag", "ascending triangle": "descending triangle", "double bottom": "double top"}

func TestScenarioBreakouts(t *testing.T) {
	old := candleSecs
	candleSecs = 900
	defer func() { candleSecs = old }()
	for name, c := range fixtures {
		for _, tc := range []struct {
			name string
			c    []market.Candle
			dir  int
		}{{name, c, 1}, {mirrored[name], mirror(c), -1}} {
			t.Run("Given a "+tc.name+" When it breaks out Then it signals", func(t *testing.T) {
				dir, level, got := detect(tc.c)
				last := tc.c[len(tc.c)-1].C
				if dir != tc.dir || got != tc.name || float64(dir)*(last-level) <= 0 {
					t.Fatalf("got dir=%d name=%q level=%.2f", dir, got, level)
				}
			})
			t.Run("Given a "+tc.name+" When it has not broken out Then no signal", func(t *testing.T) {
				if dir, _, got := detect(tc.c[:len(tc.c)-1]); dir != 0 {
					t.Fatalf("unexpected %s", got)
				}
			})
		}
	}
}

func TestScenarioVolume(t *testing.T) {
	c := quiet(30)
	for _, tc := range []struct {
		vol  float64
		want bool
	}{{149, false}, {150, true}} {
		c[len(c)-1].V = tc.vol
		if volumeOK(c) != tc.want {
			t.Fatalf("volume %v", tc.vol)
		}
	}
}

func reset() {
	positions, pnl, trades, halted = map[string]*Position{}, 0, 0, false
}

func TestScenarioPatternStopAndTarget(t *testing.T) {
	reset()
	open("P", 1, 100, 0.05, 99.5)
	p := positions["P"]
	if p == nil || math.Abs(p.stopAt-99.5) > 1e-9 || math.Abs(p.tgtAt-101) > 1e-9 {
		t.Fatalf("%+v", p)
	}
	reset()
}

func TestScenarioTimeout(t *testing.T) {
	reset()
	*maxHold = time.Hour
	defer func() { *maxHold = 0; reset() }()
	open("H", 1, 100, 0.05)
	positions["H"].opened = time.Now().Add(-2 * time.Hour)
	manage("H", 100.1)
	if positions["H"] != nil || closed[len(closed)-1].Why != "timeout" {
		t.Fatal("not closed")
	}
}
