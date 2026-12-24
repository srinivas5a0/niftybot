package main

import (
	"encoding/csv"
	"fmt"
	"log"
	"math"
	"niftybot/internal/broker"
	"os"
	"strings"
	"time"
)

type Trade struct {
	Sym, Side, Why           string
	Qty                      int
	Entry, Exit              float64
	Gross, Charges           float64
	Opened, Closed           time.Time
	RSI, MACDHist, BBPercent float64
}

var (
	closed     []Trade
	unresolved []string // symbols whose broker state is uncertain
)

// charges estimates Zerodha NSE intraday equity costs for one round trip.
// Rates change; check them against your contract note.
func charges(buyValue, sellValue float64) float64 {
	turnover := buyValue + sellValue
	brokerage := math.Min(20, 0.0003*buyValue) + math.Min(20, 0.0003*sellValue)
	stt := 0.00025 * sellValue
	exchange := 0.0000307 * turnover
	sebi := 0.000001 * turnover
	stamp := 0.00003 * buyValue
	return brokerage + stt + exchange + sebi + stamp + 0.18*(brokerage+exchange+sebi)
}

func saveCSV(t Trade) {
	name := "trades-" + t.Closed.Format("2006-01-02") + ".csv"
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Print(err)
		return
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if st, err := f.Stat(); err == nil && st.Size() == 0 {
		w.Write(strings.Split("mode,symbol,side,qty,opened,closed,entry,exit,reason,gross,charges,net,rsi,macd_hist,bb_percent", ","))
	}
	mode := "paper"
	if *live {
		mode = "live"
	}
	n := func(x float64) string { return fmt.Sprintf("%.4f", x) }
	w.Write([]string{mode, t.Sym, t.Side, fmt.Sprint(t.Qty), t.Opened.Format("15:04:05"), t.Closed.Format("15:04:05"),
		n(t.Entry), n(t.Exit), t.Why, n(t.Gross), n(t.Charges), n(t.Gross - t.Charges), n(t.RSI), n(t.MACDHist), n(t.BBPercent)})
	w.Flush()
	if err := w.Error(); err != nil {
		log.Print(err)
	}
}

// checkFlat asks the broker for anything still open in symbols this run traded.
func checkFlat() {
	if !*live {
		return
	}
	v, err := client.Run("portfolio", "positions")
	if err != nil {
		log.Printf("!!! could not verify positions: %v. CHECK KITE NOW.", err)
		return
	}
	mine := map[string]bool{}
	for _, t := range closed {
		mine[t.Sym] = true
	}
	for _, s := range unresolved {
		mine[s] = true
	}
	for s := range positions {
		mine[s] = true
	}
	broker.Walk(v, "", func(_ string, m map[string]interface{}) {
		net, _ := m["net"].([]interface{})
		for _, x := range net {
			p, _ := x.(map[string]interface{})
			s, _ := p["tradingsymbol"].(string)
			if mine[s] && p["product"] == "MIS" && broker.Num(p["quantity"]) != 0 {
				log.Printf("!!! STILL OPEN: %s qty=%.0f", s, broker.Num(p["quantity"]))
			}
		}
	})
	log.Print("Also check Kite for pending stop-loss orders.")
}

func summary() {
	var gross, cost, best, worst float64
	var wins, losses int
	var held time.Duration
	reasons := map[string]int{}
	for i, t := range closed {
		net := t.Gross - t.Charges
		gross += t.Gross
		cost += t.Charges
		held += t.Closed.Sub(t.Opened)
		reasons[t.Why]++
		if net > 0 {
			wins++
		} else {
			losses++
		}
		if i == 0 || net > best {
			best = net
		}
		if i == 0 || net < worst {
			worst = net
		}
	}
	log.Print("===== SUMMARY =====")
	log.Printf("closed trades: %d  wins: %d  losses: %d", len(closed), wins, losses)
	if n := len(closed); n > 0 {
		log.Printf("win rate: %.0f%% (after charges)", 100*float64(wins)/float64(n))
		log.Printf("gross: %.2f  est. charges: %.2f  net: %.2f", gross, cost, gross-cost)
		log.Printf("best: %.2f  worst: %.2f  avg hold: %s", best, worst, (held / time.Duration(n)).Round(time.Second))
		log.Printf("exit reasons: %v", reasons)
	}
	for s := range positions {
		unresolved = append(unresolved, s)
	}
	if len(unresolved) > 0 {
		log.Printf("!!! MAY STILL BE OPEN: %s. CHECK KITE NOW.", strings.Join(unresolved, ", "))
	}
}
