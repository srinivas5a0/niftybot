package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestYahooSymbolUsesNSEExchangeSuffix(t *testing.T) {
	for input, want := range map[string]string{
		"INFY":    "INFY.NS",
		" infy ":  "INFY.NS",
		"INFY.NS": "INFY.NS",
	} {
		if got := yahooSymbol(input); got != want {
			t.Errorf("yahooSymbol(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestFetchYahooQuote(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chart/INFY.NS" {
			t.Errorf("request path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("range") != "1d" || r.URL.Query().Get("interval") != "1m" {
			t.Errorf("unexpected query: %v", r.URL.Query())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"chart":{"result":[{"meta":{"currency":"INR","regularMarketPrice":123.45,"regularMarketTime":1710000000}}],"error":null}}`))
	}))
	defer server.Close()

	quote, err := fetchYahooQuote(context.Background(), server.Client(), server.URL+"/chart", "infy")
	if err != nil {
		t.Fatal(err)
	}
	if quote.Symbol != "infy" || quote.YahooSymbol != "INFY.NS" || quote.Price != 123.45 || quote.Currency != "INR" {
		t.Fatalf("unexpected quote: %+v", quote)
	}
	if !quote.QuoteTime.Equal(time.Unix(1710000000, 0).In(ist)) {
		t.Fatalf("quote time = %v", quote.QuoteTime)
	}
}

func TestFetchYahooQuoteReturnsYahooError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"chart":{"result":null,"error":{"code":"Not Found","description":"No data found"}}}`))
	}))
	defer server.Close()

	_, err := fetchYahooQuote(context.Background(), server.Client(), server.URL, "NOTREAL")
	if err == nil || !strings.Contains(err.Error(), "No data found") {
		t.Fatalf("error = %v, want Yahoo chart error", err)
	}
}

func TestFetchYahooQuotesKeepsFailuresForOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "BAD.NS") {
			_, _ = w.Write([]byte(`{"chart":{"result":null,"error":{"code":"Not Found","description":"No data found"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"chart":{"result":[{"meta":{"currency":"INR","regularMarketPrice":10,"regularMarketTime":1710000000}}],"error":null}}`))
	}))
	defer server.Close()

	quotes := fetchYahooQuotes(context.Background(), server.Client(), server.URL, []string{"GOOD", "BAD"})
	if len(quotes) != 2 || quotes[0].Price != 10 || quotes[0].Error != "" {
		t.Fatalf("unexpected successful quote: %+v", quotes)
	}
	if quotes[1].Error == "" || quotes[1].YahooSymbol != "BAD.NS" {
		t.Fatalf("expected failed quote row, got %+v", quotes[1])
	}
}

func TestAppendYahooQuotesAppendsWithoutRepeatingHeader(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, time.December, 24, 12, 0, 0, 0, ist)
	quote := YahooQuote{
		Symbol:      "INFY",
		YahooSymbol: "INFY.NS",
		Price:       123.45,
		Currency:    "INR",
		QuoteTime:   now,
	}
	path, err := appendYahooQuotes(dir, now, []YahooQuote{quote})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := appendYahooQuotes(dir, now, []YahooQuote{quote}); err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "yahoo-quotes-2026-12-24.csv") {
		t.Fatalf("output path = %q", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	if len(lines) != 3 || strings.Count(string(content), "Yahoo Symbol") != 1 {
		t.Fatalf("unexpected appended CSV:\n%s", content)
	}
}
