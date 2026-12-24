package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"niftybot/internal/broker"
	"os"
	"strconv"
	"strings"
)

func ltp(symbols []string) (map[string]float64, error) {
	args := []string{"market", "ltp"}
	for _, s := range symbols {
		args = append(args, "NSE:"+s)
	}
	v, err := client.Run(args...)
	if err != nil {
		return nil, err
	}
	prices := map[string]float64{}
	broker.Walk(v, "", func(k string, m map[string]interface{}) {
		if p := broker.Num(m["last_price"]); p > 0 && strings.HasPrefix(k, "NSE:") {
			prices[strings.TrimPrefix(k, "NSE:")] = p
		}
	})
	if len(prices) == 0 {
		raw, _ := json.Marshal(v)
		return nil, fmt.Errorf("no prices found in: %.300s", raw)
	}
	return prices, nil
}

// loadSymbols reads the NSE index constituents CSV (needs a "Symbol" column).
func loadSymbols(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, fmt.Errorf("cannot read %s: %v", path, err)
	}
	col := -1
	for i, h := range rows[0] {
		if strings.EqualFold(strings.TrimSpace(h), "symbol") {
			col = i
		}
	}
	if col < 0 {
		return nil, fmt.Errorf("no Symbol column in %s", path)
	}
	var out []string
	for _, r := range rows[1:] {
		out = append(out, strings.TrimSpace(r[col]))
	}
	return out, nil
}

func loadInstruments() (map[string]float64, map[string]string, error) {
	path := os.TempDir() + "/niftybot-instruments.json"
	if _, err := client.Run("market", "instruments", "--out", path); err != nil {
		return nil, nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, nil, err
	}
	ticks, tokens := map[string]float64{}, map[string]string{}
	broker.Walk(v, "", func(_ string, m map[string]interface{}) {
		if m["exchange"] == "NSE" {
			if s, ok := m["tradingsymbol"].(string); ok {
				ticks[s] = broker.Num(m["tick_size"])
				tokens[s] = strconv.FormatInt(int64(broker.Num(m["instrument_token"])), 10)
			}
		}
	})
	return ticks, tokens, nil
}

var (
	client                 = broker.Kite{}
	exchange broker.Broker = client
)
