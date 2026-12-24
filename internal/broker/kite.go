// Package broker talks to the exchange through the kite CLI.
package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Run calls the kite CLI and decodes its JSON.
func (Kite) Run(args ...string) (interface{}, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "kite", append([]string{"--json"}, args...)...)
	detach(cmd)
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
func Walk(v interface{}, key string, f func(string, map[string]interface{})) {
	switch t := v.(type) {
	case map[string]interface{}:
		f(key, t)
		for k, c := range t {
			Walk(c, k, f)
		}
	case []interface{}:
		for _, c := range t {
			Walk(c, "", f)
		}
	}
}

// Num reads a number that may arrive as text.
func Num(v interface{}) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	}
	return 0
}

func (k Kite) Place(sym, side, orderType string, qty int, trigger float64) (string, error) {
	args := []string{"orders", "place", "--exchange", "NSE", "--tradingsymbol", sym,
		"--transaction-type", side, "--order-type", orderType, "--quantity", strconv.Itoa(qty),
		"--product", "MIS", "--validity", "DAY", "--market-protection", "-1", "--confirm"}
	if trigger > 0 {
		args = append(args, "--trigger-price", strconv.FormatFloat(trigger, 'f', 2, 64))
	}
	v, err := k.Run(args...)
	if err != nil {
		return "", err
	}
	id := ""
	Walk(v, "", func(_ string, m map[string]interface{}) {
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

// Done reports whether the order has reached a final state.
func (o Order) Done() bool {
	return o.Status == "COMPLETE" || o.Status == "CANCELLED" || o.Status == "REJECTED"
}

// orderState returns the latest entry of the order's history.
func (k Kite) State(id string) (Order, error) {
	v, err := k.Run("orders", "get", id)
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
				o = Order{s, int(Num(t["filled_quantity"])), Num(t["average_price"])}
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
func (k Kite) Settle(id string) (Order, error) {
	for i := 0; i < 10; i++ {
		if o, err := k.State(id); err == nil && o.Done() {
			return o, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	cancelErr := k.Cancel(id)
	time.Sleep(time.Second)
	o, err := k.State(id)
	if err == nil && !o.Done() {
		err = fmt.Errorf("order %s still %s (cancel: %v)", id, o.Status, cancelErr)
	}
	return o, err
}

// Cancel cancels a pending order.
func (k Kite) Cancel(id string) error {
	_, err := k.Run("orders", "cancel", "--order-id", id, "--confirm")
	return err
}

// Broker is what the trading logic needs to manage orders.
type Broker interface {
	Place(sym, side, orderType string, qty int, trigger float64) (string, error)
	State(id string) (Order, error)
	Settle(id string) (Order, error)
	Cancel(id string) error
}

// Kite is the Broker backed by the Zerodha CLI.
type Kite struct{}
