package main

import (
	"flag"
	"log"
	"niftybot/internal/market"
	"time"

	"niftybot/internal/pattern"
)

var (
	strategy = flag.String("strategy", "indicators", "indicators or patterns")
	rr       = flag.Float64("rr", 2, "patterns: target as a multiple of the risk")
	volMult  = flag.Float64("vol-mult", 1.5, "patterns: breakout volume vs 20-candle average")
)

var engine = pattern.Engine{
	Detectors: []pattern.Detector{pattern.Flag{}, pattern.Triangle{}, pattern.DoubleBottom{}},
	Trend:     trendAgrees,
}

func detect(c []market.Candle) (int, float64, string) { return engine.Detect(c) }

const minRiskPct = 0.3 // tighter stops are mostly noise and charges

func volumeOK(c []market.Candle) bool {
	n := len(c)
	var avg float64
	for _, k := range c[n-21 : n-1] {
		avg += k.V / 20
	}
	return avg > 0 && c[n-1].V >= *volMult*avg
}

// tryPattern screens on polled candles, then confirms on Kite's official ones,
// which carry volume.
func tryPattern(sym, token string, s *State, price, tick float64) {
	if halted || len(positions) >= *maxOpen || trades >= *maxTrades || pnl <= -*maxLoss {
		return
	}
	if d, _, _ := detect(s.candles); d == 0 {
		return
	}
	c, err := history(sym, token, time.Now())
	if err != nil {
		log.Printf("%s: %v", sym, err)
		return
	}
	if len(c) < 35 || c[len(c)-1].T != (s.bucket-1)*candleSecs || !volumeOK(c) {
		return
	}
	dir, level, name := detect(c)
	if dir == 0 {
		return
	}
	risk := 100 * float64(dir) * (price - level) / price
	if risk < minRiskPct || risk > *stop {
		log.Printf("skip %s %s: stop distance %.2f%% outside %.1f-%.1f%%", sym, name, risk, minRiskPct, *stop)
		return
	}
	log.Printf("SETUP %s %s", sym, name)
	open(sym, dir, price, tick, level)
}
