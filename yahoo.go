package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const yahooChartEndpoint = "https://query1.finance.yahoo.com/v8/finance/chart"

type YahooQuote struct {
	Symbol      string
	YahooSymbol string
	Price       float64
	Currency    string
	QuoteTime   time.Time
	Error       string
}

type yahooChartResponse struct {
	Chart struct {
		Result []struct {
			Meta struct {
				Currency           string  `json:"currency"`
				RegularMarketPrice float64 `json:"regularMarketPrice"`
				RegularMarketTime  int64   `json:"regularMarketTime"`
			} `json:"meta"`
		} `json:"result"`
		Error *struct {
			Code        string `json:"code"`
			Description string `json:"description"`
		} `json:"error"`
	} `json:"chart"`
}

func yahooSymbol(symbol string) string {
	ticker := strings.ToUpper(strings.TrimSpace(symbol))
	if strings.HasSuffix(ticker, ".NS") {
		return ticker
	}
	return ticker + ".NS"
}

func fetchYahooQuote(ctx context.Context, client *http.Client, endpoint, symbol string) (YahooQuote, error) {
	ticker := yahooSymbol(symbol)
	requestURL := strings.TrimRight(endpoint, "/") + "/" + url.PathEscape(ticker)
	parsedURL, err := url.Parse(requestURL)
	if err != nil {
		return YahooQuote{}, fmt.Errorf("build Yahoo Finance URL for %s: %w", ticker, err)
	}
	query := parsedURL.Query()
	query.Set("range", "1d")
	query.Set("interval", "1m")
	parsedURL.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return YahooQuote{}, fmt.Errorf("create Yahoo Finance request for %s: %w", ticker, err)
	}
	request.Header.Set("User-Agent", "Mozilla/5.0")

	response, err := client.Do(request)
	if err != nil {
		return YahooQuote{}, fmt.Errorf("request Yahoo Finance quote for %s: %w", ticker, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return YahooQuote{}, fmt.Errorf("Yahoo Finance quote for %s returned HTTP %s", ticker, response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return YahooQuote{}, fmt.Errorf("read Yahoo Finance response for %s: %w", ticker, err)
	}
	var data yahooChartResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return YahooQuote{}, fmt.Errorf("parse Yahoo Finance response for %s: %w", ticker, err)
	}
	if data.Chart.Error != nil {
		return YahooQuote{}, fmt.Errorf("Yahoo Finance quote for %s: %s: %s", ticker, data.Chart.Error.Code, data.Chart.Error.Description)
	}
	if len(data.Chart.Result) == 0 {
		return YahooQuote{}, fmt.Errorf("Yahoo Finance returned no quote for %s", ticker)
	}

	meta := data.Chart.Result[0].Meta
	if meta.RegularMarketPrice <= 0 || meta.RegularMarketTime <= 0 {
		return YahooQuote{}, fmt.Errorf("Yahoo Finance returned an invalid price or timestamp for %s", ticker)
	}
	return YahooQuote{
		Symbol:      strings.TrimSpace(symbol),
		YahooSymbol: ticker,
		Price:       meta.RegularMarketPrice,
		Currency:    meta.Currency,
		QuoteTime:   time.Unix(meta.RegularMarketTime, 0).In(ist),
	}, nil
}

func fetchYahooQuotes(ctx context.Context, client *http.Client, endpoint string, symbols []string) []YahooQuote {
	quotes := make([]YahooQuote, len(symbols))
	workers := 4
	if workers > len(symbols) {
		workers = len(symbols)
	}
	if workers == 0 {
		return quotes
	}

	jobs := make(chan int)
	var wait sync.WaitGroup
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range jobs {
				quote, err := fetchYahooQuote(ctx, client, endpoint, symbols[index])
				if err != nil {
					quote = YahooQuote{
						Symbol:      strings.TrimSpace(symbols[index]),
						YahooSymbol: yahooSymbol(symbols[index]),
						Error:       err.Error(),
					}
				}
				quotes[index] = quote
			}
		}()
	}
	for index := range symbols {
		jobs <- index
	}
	close(jobs)
	wait.Wait()
	return quotes
}

func appendYahooQuotes(dir string, now time.Time, quotes []YahooQuote) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "yahoo-quotes-"+now.In(ist).Format("2006-01-02")+".csv")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return "", err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return "", err
	}

	writer := csv.NewWriter(file)
	if info.Size() == 0 {
		if err := writer.Write([]string{"Symbol", "Yahoo Symbol", "Price", "Currency", "Quote Time", "Error"}); err != nil {
			file.Close()
			return "", err
		}
	}
	for _, quote := range quotes {
		row := []string{quote.Symbol, quote.YahooSymbol, "", quote.Currency, "", quote.Error}
		if quote.Error == "" {
			row[2] = strconv.FormatFloat(quote.Price, 'f', -1, 64)
			row[4] = quote.QuoteTime.In(ist).Format(time.RFC3339)
		}
		if err := writer.Write(row); err != nil {
			file.Close()
			return "", err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	return path, nil
}
