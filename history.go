package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"niftybot/internal/broker"
	"niftybot/internal/market"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"
)

var (
	candleFlag = flag.String("candle", "5m", "candle length: 1m, 3m, 5m or 15m")
	syncOnly   = flag.Bool("sync", false, "download history into data/ and exit")

	intervals        = map[string]string{"1m": "minute", "3m": "3minute", "5m": "5minute", "15m": "15minute"}
	candleSecs int64 = 300
)

const (
	keep    = 600 // candles held per symbol; enough for the 15m trend even on 1m candles
	htfSecs = 900
)

func setCandle() error {
	secs := map[string]int64{"1m": 60, "3m": 180, "5m": 300, "15m": 900}[*candleFlag]
	if secs == 0 {
		return errors.New("-candle must be 1m, 3m, 5m or 15m")
	}
	candleSecs = secs
	return nil
}

func parseTime(v interface{}) (int64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	for _, f := range []string{"2006-01-02T15:04:05-0700", time.RFC3339, "2006-01-02 15:04:05-07:00"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.Unix(), true
		}
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, ist)
	return t.Unix(), err == nil
}

// parseCandles accepts rows as arrays [time,o,h,l,c,v] or as objects.
func parseCandles(v interface{}) []market.Candle {
	var out []market.Candle
	var find func(interface{})
	find = func(x interface{}) {
		switch t := x.(type) {
		case []interface{}:
			if len(t) >= 6 {
				if ts, ok := parseTime(t[0]); ok {
					out = append(out, market.Candle{ts, broker.Num(t[1]), broker.Num(t[2]), broker.Num(t[3]), broker.Num(t[4]), broker.Num(t[5])})
					return
				}
			}
			for _, c := range t {
				find(c)
			}
		case map[string]interface{}:
			for _, k := range []string{"date", "timestamp", "time"} {
				if ts, ok := parseTime(t[k]); ok && broker.Num(t["close"]) > 0 {
					out = append(out, market.Candle{ts, broker.Num(t["open"]), broker.Num(t["high"]), broker.Num(t["low"]), broker.Num(t["close"]), broker.Num(t["volume"])})
					return
				}
			}
			for _, c := range t {
				find(c)
			}
		}
	}
	find(v)
	sort.Slice(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

func fetch(token string, from, to time.Time) ([]market.Candle, error) {
	time.Sleep(350 * time.Millisecond) // historical limit is about 3 requests/sec
	const f = "2006-01-02 15:04:05"
	v, err := client.Run("historical", "candles", "--instrument-token", token, "--interval", intervals[*candleFlag],
		"--from", from.In(ist).Format(f), "--to", to.In(ist).Format(f))
	if err != nil {
		return nil, err
	}
	return parseCandles(v), nil
}

func readCache(path string) []market.Candle {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil // damaged file: download again
	}
	var out []market.Candle
	for _, r := range rows {
		if len(r) != 6 {
			return nil
		}
		t, _ := strconv.ParseInt(r[0], 10, 64)
		out = append(out, market.Candle{t, broker.Num(r[1]), broker.Num(r[2]), broker.Num(r[3]), broker.Num(r[4]), broker.Num(r[5])})
	}
	return out
}

func writeCache(path string, c []market.Candle) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	g := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	for _, k := range c {
		w.Write([]string{strconv.FormatInt(k.T, 10), g(k.O), g(k.H), g(k.L), g(k.C), g(k.V)})
	}
	w.Flush()
	err = w.Error()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// history returns completed candles, fetching only what the cache is missing.
func history(sym, token string, now time.Time) ([]market.Candle, error) {
	path := filepath.Join("data", intervals[*candleFlag], sym+".csv")
	cached := readCache(path)
	full := now.AddDate(0, 0, -15)
	from := full
	if n := len(cached); n > 0 && cached[n-1].T > full.Unix() {
		from = time.Unix(cached[n-1].T, 0) // overlap one candle to detect price adjustments
	} else {
		cached = nil
	}
	fresh, err := fetch(token, from, now)
	if err != nil {
		return nil, err
	}
	if n := len(cached); n > 0 && len(fresh) > 0 && fresh[0].T == cached[n-1].T {
		if math.Abs(fresh[0].C/cached[n-1].C-1) > 0.005 { // split or bonus: start over
			cached = nil
			if fresh, err = fetch(token, full, now); err != nil {
				return nil, err
			}
		}
	}
	for _, c := range fresh {
		if c.T+candleSecs > now.Unix() {
			continue // still forming
		}
		if n := len(cached); n == 0 || c.T > cached[n-1].T {
			cached = append(cached, c)
		} else if c.T == cached[n-1].T {
			cached[n-1] = c
		}
	}
	if len(cached) > 1500 {
		cached = cached[len(cached)-1500:]
	}
	if len(cached) == 0 {
		return nil, fmt.Errorf("no candles returned")
	}
	return cached, writeCache(path, cached)
}

func preload(symbols []string, tokens map[string]string) map[string]*State {
	states := map[string]*State{}
	failed := 0
	log.Printf("loading %s candles for %d symbols...", *candleFlag, len(symbols))
	for i, sym := range symbols {
		c, err := history(sym, tokens[sym], time.Now())
		if err != nil {
			if failed++; failed <= 3 {
				log.Printf("%s: %v", sym, err)
			}
			if i == 2 && failed == 3 {
				log.Fatal("history is failing; check `kite auth login` and historical data access")
			}
			continue
		}
		states[sym] = seed(c)
		if (i+1)%100 == 0 {
			log.Printf("loaded %d/%d", i+1, len(symbols))
		}
	}
	log.Printf("history ready: %d symbols, %d failed (failed ones are not traded)", len(states), failed)
	return states
}

// seed builds the starting state, including the last clear regime.
func seed(c []market.Candle) *State {
	if len(c) > keep {
		c = c[len(c)-keep:]
	}
	s := &State{candles: c}
	for n := len(c); n >= 35 && n > len(c)-75 && s.regime == 0; n-- {
		s.regime = market.Regime(c[:n])
	}
	return s
}

// trendAgrees checks the 15-minute SuperTrend, using completed 15m candles only.
func trendAgrees(c []market.Candle, dir int) bool {
	if candleSecs >= htfSecs {
		return true
	}
	var h []market.Candle
	for _, k := range c {
		b := k.T / htfSecs * htfSecs
		if n := len(h); n > 0 && h[n-1].T == b {
			h[n-1].H, h[n-1].L, h[n-1].C = math.Max(h[n-1].H, k.H), math.Min(h[n-1].L, k.L), k.C
		} else {
			h = append(h, market.Candle{b, k.O, k.H, k.L, k.C, 0})
		}
	}
	if n := len(h); n > 0 && c[len(c)-1].T+candleSecs < h[n-1].T+htfSecs {
		h = h[:n-1]
	}
	return len(h) >= 35 && market.SuperTrendUp(h, 10, 3) == (dir > 0)
}
