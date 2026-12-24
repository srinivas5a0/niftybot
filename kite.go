package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func kite(args ...string) (interface{}, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "kite", append([]string{"--json"}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl-C must not kill an in-flight order
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("kite %s: %v: %s", strings.Join(args[:2], " "), err, out)
	}
	var v interface{}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("bad JSON from kite: %v", err)
	}
	return v, nil
}

// walk visits every object in a JSON tree, so wrappers like {"data": ...} don't matter.
func walk(v interface{}, key string, f func(string, map[string]interface{})) {
	switch t := v.(type) {
	case map[string]interface{}:
		f(key, t)
		for k, c := range t {
			walk(c, k, f)
		}
	case []interface{}:
		for _, c := range t {
			walk(c, "", f)
		}
	}
}

func num(v interface{}) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	}
	return 0
}

func ltp(symbols []string) (map[string]float64, error) {
	args := []string{"market", "ltp"}
	for _, s := range symbols {
		args = append(args, "NSE:"+s)
	}
	v, err := kite(args...)
	if err != nil {
		return nil, err
	}
	prices := map[string]float64{}
	walk(v, "", func(k string, m map[string]interface{}) {
		if p := num(m["last_price"]); p > 0 && strings.HasPrefix(k, "NSE:") {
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
	if _, err := kite("market", "instruments", "--out", path); err != nil {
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
	walk(v, "", func(_ string, m map[string]interface{}) {
		if m["exchange"] == "NSE" {
			if s, ok := m["tradingsymbol"].(string); ok {
				ticks[s] = num(m["tick_size"])
				tokens[s] = strconv.FormatInt(int64(num(m["instrument_token"])), 10)
			}
		}
	})
	return ticks, tokens, nil
}

func place(sym, side, orderType string, qty int, trigger float64) (string, error) {
	args := []string{"orders", "place", "--exchange", "NSE", "--tradingsymbol", sym,
		"--transaction-type", side, "--order-type", orderType, "--quantity", strconv.Itoa(qty),
		"--product", "MIS", "--validity", "DAY", "--market-protection", "-1", "--confirm"}
	if trigger > 0 {
		args = append(args, "--trigger-price", strconv.FormatFloat(trigger, 'f', 2, 64))
	}
	v, err := kite(args...)
	if err != nil {
		return "", err
	}
	id := ""
	walk(v, "", func(_ string, m map[string]interface{}) {
		if s, ok := m["order_id"].(string); ok {
			id = s
		}
	})
	if id == "" {
		return "", fmt.Errorf("no order_id returned")
	}
	return id, nil
}

type Order struct {
	Status   string
	Filled   int
	AvgPrice float64
}

func (o Order) done() bool {
	return o.Status == "COMPLETE" || o.Status == "CANCELLED" || o.Status == "REJECTED"
}

// orderState returns the latest entry of the order's history.
func orderState(id string) (Order, error) {
	v, err := kite("orders", "get", id)
	if err != nil {
		return Order{}, err
	}
	var o Order
	var find func(interface{})
	find = func(x interface{}) {
		switch t := x.(type) {
		case []interface{}:
			for _, c := range t { // in order, so the last status wins
				find(c)
			}
		case map[string]interface{}:
			if s, ok := t["status"].(string); ok && t["order_id"] != nil {
				o = Order{s, int(num(t["filled_quantity"])), num(t["average_price"])}
				return
			}
			for _, c := range t {
				find(c)
			}
		}
	}
	find(v)
	if o.Status == "" {
		return o, fmt.Errorf("no status for order %s", id)
	}
	return o, nil
}

// settle waits for a final state, cancelling the order if it takes too long.
func settle(id string) (Order, error) {
	for i := 0; i < 10; i++ {
		if o, err := orderState(id); err == nil && o.done() {
			return o, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	_, cancelErr := kite("orders", "cancel", "--order-id", id, "--confirm")
	time.Sleep(time.Second)
	o, err := orderState(id)
	if err == nil && !o.done() {
		err = fmt.Errorf("order %s still %s (cancel: %v)", id, o.Status, cancelErr)
	}
	return o, err
}
