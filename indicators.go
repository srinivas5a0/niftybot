package main

import "math"

type Candle struct {
	T             int64 // start time, unix seconds
	O, H, L, C, V float64
}

func ema(v []float64, n int) []float64 {
	out := make([]float64, len(v))
	k := 2 / float64(n+1)
	out[0] = v[0]
	for i := 1; i < len(v); i++ {
		out[i] = v[i]*k + out[i-1]*(1-k)
	}
	return out
}

// macdHist is MACD(12,26,9) line minus signal line, for the latest candle.
func macdHist(cl []float64) float64 {
	fast, slow := ema(cl, 12), ema(cl, 26)
	line := make([]float64, len(cl))
	for i := range cl {
		line[i] = fast[i] - slow[i]
	}
	sig := ema(line, 9)
	return line[len(line)-1] - sig[len(sig)-1]
}

// rsi uses Wilder smoothing.
func rsi(cl []float64, n int) float64 {
	var up, down float64
	for i := 1; i < len(cl); i++ {
		d := cl[i] - cl[i-1]
		g, l := math.Max(d, 0), math.Max(-d, 0)
		if i <= n {
			up += g / float64(n)
			down += l / float64(n)
		} else {
			up = (up*float64(n-1) + g) / float64(n)
			down = (down*float64(n-1) + l) / float64(n)
		}
	}
	if up+down == 0 {
		return 50
	}
	return 100 * up / (up + down)
}

func bollinger(cl []float64, n int, mult float64) (lower, mid, upper float64) {
	w := cl[len(cl)-n:]
	for _, x := range w {
		mid += x / float64(n)
	}
	var variance float64
	for _, x := range w {
		variance += (x - mid) * (x - mid) / float64(n)
	}
	sd := math.Sqrt(variance)
	return mid - mult*sd, mid, mid + mult*sd
}

// superTrendUp reports whether SuperTrend(n, mult) is in an uptrend.
func superTrendUp(c []Candle, n int, mult float64) bool {
	var atr, fu, fl float64
	up := true
	for i := 1; i < len(c); i++ {
		tr := math.Max(c[i].H-c[i].L, math.Max(math.Abs(c[i].H-c[i-1].C), math.Abs(c[i].L-c[i-1].C)))
		if i <= n {
			atr += tr / float64(n)
			if i < n {
				continue
			}
		} else {
			atr = (atr*float64(n-1) + tr) / float64(n)
		}
		mid := (c[i].H + c[i].L) / 2
		bu, bl := mid+mult*atr, mid-mult*atr
		if i == n || bu < fu || c[i-1].C > fu {
			fu = bu
		}
		if i == n || bl > fl || c[i-1].C < fl {
			fl = bl
		}
		if c[i].C > fu {
			up = true
		} else if c[i].C < fl {
			up = false
		}
	}
	return up
}

// regime returns +1 (bullish), -1 (bearish) or 0 (mixed).
func regime(c []Candle) int {
	cl := make([]float64, len(c))
	for i := range c {
		cl[i] = c[i].C
	}
	up := superTrendUp(c, 10, 3)
	hist, r, last := macdHist(cl), rsi(cl, 14), cl[len(cl)-1]
	lower, mid, upper := bollinger(cl, 20, 2)
	// Bollinger: must be on the right side of the mid band but not already stretched past the outer band.
	switch {
	case up && hist > 0 && r > 50 && r < 70 && last > mid && last <= upper:
		return 1
	case !up && hist < 0 && r < 50 && r > 30 && last < mid && last >= lower:
		return -1
	}
	return 0
}
