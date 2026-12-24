package main

import (
	"flag"
	"log"
	"math"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var (
	file      = flag.String("symbols", "ind_nifty500list.csv", "Nifty 500 constituents CSV")
	live      = flag.Bool("live", false, "send REAL orders (default is paper trading)")
	target    = flag.Float64("target", 1.0, "take profit, percent")
	stop      = flag.Float64("stop", 1.0, "stop loss, percent")
	capital   = flag.Float64("capital", 10000, "rupees per trade")
	maxOpen   = flag.Int("max-open", 3, "max open positions")
	maxTrades = flag.Int("max-trades", 10, "max entries per day")
	maxLoss   = flag.Float64("max-daily-loss", 500, "stop new entries after this realised loss, rupees")
)

var ist = time.FixedZone("IST", 19800)

type State struct {
	cur     Candle
	bucket  int64
	candles []Candle
	regime  int  // last non-neutral regime
	partial bool // current candle was joined midway
}

type Position struct {
	qty                  int // negative means short
	entry, stopAt, tgtAt float64
	stopID               string
	checked              time.Time
	opened               time.Time
	rsi, macd, bbPct     float64
}

var (
	positions = map[string]*Position{}
	pnl       float64
	trades    int
	halted    bool // set when the broker state is uncertain
)

func halt(sym string, err error) {
	halted = true
	unresolved = append(unresolved, sym)
	log.Printf("!!! %s: %v. No new entries. CHECK KITE NOW.", sym, err)
}

// add feeds a price sample; it returns +1/-1 when a closed candle flips the regime.
func (s *State) add(p float64, now time.Time) int {
	b := now.Unix() / candleSecs
	if b == s.bucket {
		s.cur.H, s.cur.L, s.cur.C = math.Max(s.cur.H, p), math.Min(s.cur.L, p), p
		return 0
	}
	signalled := 0
	if s.bucket == 0 {
		s.partial = now.Unix()%candleSecs > 5
	} else {
		s.candles = append(s.candles, s.cur)
		if len(s.candles) > keep {
			s.candles = s.candles[1:]
		}
		if len(s.candles) >= 35 {
			r := regime(s.candles)
			switch {
			case r == 0 || r == s.regime:
			case s.regime == 0:
				s.regime = r
			case trendAgrees(s.candles, r): // otherwise the flip stays pending until 15m agrees
				if b == s.bucket+1 && !s.partial {
					signalled = r
				}
				s.regime = r
			}
		}
		s.partial = false
	}
	s.bucket, s.cur = b, Candle{T: b * candleSecs, O: p, H: p, L: p, C: p}
	return signalled
}

func round(p, tick float64) float64 { return math.Round(p/tick) * tick }

func open(sym string, dir int, price, tick float64) {
	qty := int(*capital / price)
	if halted || positions[sym] != nil || len(positions) >= *maxOpen || trades >= *maxTrades ||
		pnl <= -*maxLoss || qty < 1 || tick <= 0 {
		return
	}
	side, exit := "BUY", "SELL"
	if dir < 0 {
		side, exit = "SELL", "BUY"
	}
	entry := price
	if *live {
		id, err := place(sym, side, "MARKET", qty, 0)
		if err != nil {
			halt(sym, err) // the order may or may not have reached the exchange
			return
		}
		o, err := settle(id)
		if err != nil {
			halt(sym, err)
			return
		}
		if o.Filled == 0 {
			log.Printf("%s entry not filled (%s)", sym, o.Status)
			return
		}
		qty, entry = o.Filled, o.AvgPrice
	}
	d := float64(dir)
	p := &Position{qty: dir * qty, entry: entry, opened: time.Now(),
		stopAt: round(entry*(1-d**stop/100), tick),
		tgtAt:  round(entry*(1+d**target/100), tick)}
	positions[sym] = p
	trades++
	log.Printf("ENTER %s %s qty=%d @%.2f stop=%.2f target=%.2f", side, sym, qty, entry, p.stopAt, p.tgtAt)
	if *live {
		id, err := place(sym, exit, "SL-M", qty, p.stopAt)
		if err != nil {
			halt(sym, err)
			closePos(sym, price, "no protective stop")
			return
		}
		p.stopID = id
	}
}

func record(sym string, p *Position, exit float64, qty int, why string) {
	gain := (exit - p.entry) * float64(qty)
	if p.qty < 0 {
		gain = -gain
	}
	side, buy, sell := "BUY", p.entry*float64(qty), exit*float64(qty)
	if p.qty < 0 {
		side, buy, sell = "SELL", sell, buy
	}
	t := Trade{sym, side, why, qty, p.entry, exit, gain, charges(buy, sell), p.opened, time.Now(), p.rsi, p.macd, p.bbPct}
	closed = append(closed, t)
	saveCSV(t)
	pnl += gain - t.Charges
	log.Printf("EXIT %s @%.2f (%s) gross=%.2f charges=%.2f net=%.2f day=%.2f", sym, exit, why, gain, t.Charges, gain-t.Charges, pnl)
}

// closePos cancels the exchange stop first, then exits only what is still open.
func closePos(sym string, price float64, why string) {
	p := positions[sym]
	qty, side := p.qty, "SELL"
	if qty < 0 {
		qty, side = -qty, "BUY"
	}
	if !*live {
		record(sym, p, price, qty, why)
		delete(positions, sym)
		return
	}
	if p.stopID != "" {
		kite("orders", "cancel", "--order-id", p.stopID, "--confirm") // result is verified below
		o, err := settle(p.stopID)
		if err != nil {
			halt(sym, err)
			return
		}
		if o.Filled > 0 {
			record(sym, p, o.AvgPrice, o.Filled, "exchange stop")
			qty -= o.Filled
			if p.qty > 0 {
				p.qty = qty
			} else {
				p.qty = -qty
			}
		}
		p.stopID = ""
	}
	if qty > 0 {
		id, err := place(sym, side, "MARKET", qty, 0)
		var o Order
		if err == nil {
			o, err = settle(id)
		}
		if err != nil || o.Filled != qty {
			// Never retry blindly: a duplicate exit would open the opposite position.
			log.Printf("!!! %s exit status=%s filled=%d/%d", sym, o.Status, o.Filled, qty)
			halt(sym, err)
			delete(positions, sym)
			return
		}
		record(sym, p, o.AvgPrice, qty, why)
	}
	delete(positions, sym)
}

func manage(sym string, price float64) {
	p := positions[sym]
	d := 1.0
	if p.qty < 0 {
		d = -1
	}
	hitStop, hitTarget := d*(price-p.stopAt) <= 0, d*(price-p.tgtAt) >= 0
	if *live && p.stopID != "" && !hitTarget && (hitStop || time.Since(p.checked) > 10*time.Second) {
		p.checked = time.Now()
		o, err := orderState(p.stopID)
		if err != nil {
			log.Printf("%s: %v", sym, err)
			return
		}
		if o.done() {
			closePos(sym, price, "stop order finished")
		} else if hitStop && d*(price-p.stopAt) < -0.002*p.entry {
			closePos(sym, price, "stop did not fill")
		}
		return
	}
	if hitTarget {
		closePos(sym, price, "target")
	} else if hitStop && !*live {
		closePos(sym, price, "stop")
	}
}

func main() {
	flag.Parse()
	symbols, err := loadSymbols(*file)
	if err != nil {
		log.Fatal(err)
	}
	if err := setCandle(); err != nil {
		log.Fatal(err)
	}
	ticks, tokens, err := loadInstruments()
	if err != nil {
		log.Fatal(err)
	}
	states := preload(symbols, tokens)
	if *syncOnly {
		return
	}
	last := map[string]float64{}
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	signal.Ignore(syscall.SIGPIPE) // keep squaring off even if the log pipe or terminal goes away
	log.Printf("watching %d symbols, candle=%s, live=%v", len(states), *candleFlag, *live)

	squareOff := func(why string) {
		for sym := range positions {
			closePos(sym, last[sym], why)
		}
		checkFlat()
		summary()
	}
	for range time.Tick(1200 * time.Millisecond) { // quote limit is about 1 request/sec
		select {
		case <-interrupt:
			squareOff("interrupted")
			return
		default:
		}
		now := time.Now().In(ist)
		hm := now.Hour()*100 + now.Minute()
		if wd := now.Weekday(); wd == time.Saturday || wd == time.Sunday || hm >= 1510 {
			squareOff("end of day")
			log.Print("market closed for the bot")
			return
		}
		if hm < 915 {
			continue
		}
		prices := map[string]float64{}
		for i := 0; i < len(symbols); i += 1000 {
			end := i + 1000
			if end > len(symbols) {
				end = len(symbols)
			}
			got, err := ltp(symbols[i:end])
			if err != nil {
				log.Print(err)
				continue
			}
			for k, v := range got {
				prices[k] = v
			}
		}
		for _, sym := range symbols {
			price, ok := prices[sym]
			if !ok {
				continue
			}
			last[sym] = price
			flip := 0
			if states[sym] != nil {
				flip = states[sym].add(price, now)
			}
			if positions[sym] != nil {
				manage(sym, price)
			} else if flip != 0 && hm < 1445 {
				open(sym, flip, price, ticks[sym])
				if p := positions[sym]; p != nil {
					p.rsi, p.macd, p.bbPct = snapshot(states[sym].candles)
				}
			}
		}
	}
}

// snapshot returns the indicator values behind an entry.
func snapshot(c []Candle) (float64, float64, float64) {
	cl := make([]float64, len(c))
	for i := range c {
		cl[i] = c[i].C
	}
	lower, _, upper := bollinger(cl, 20, 2)
	pct := 0.5
	if upper > lower {
		pct = (cl[len(cl)-1] - lower) / (upper - lower)
	}
	return rsi(cl, 14), macdHist(cl), pct
}
