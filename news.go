package main

import (
	"encoding/csv"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	newsFilter = flag.Bool("news-filter", false, "no new entries in stocks with an NSE announcement today")
	newsCheck  = flag.Bool("news-check", false, "print today's matched stocks and exit")
	newsURL    = flag.String("news-url", "https://nsearchives.nseindia.com/content/RSS/Online_announcements.xml", "announcements RSS feed")

	newsMu  sync.Mutex
	blocked = map[string]string{} // symbol -> headline; kept for the whole day
)

// normalize makes "Infosys Ltd." and "INFOSYS LIMITED" compare equal.
func normalize(name string) string {
	s := strings.ToLower(strings.ReplaceAll(name, "&", " and "))
	words := strings.FieldsFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
	var out []string
	for _, w := range words {
		if w != "limited" && w != "ltd" && w != "the" {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// companyNames maps normalized company name to symbol, from the index CSV.
func companyNames(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, fmt.Errorf("cannot read %s: %v", path, err)
	}
	name, sym := -1, -1
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "company name":
			name = i
		case "symbol":
			sym = i
		}
	}
	if name < 0 || sym < 0 {
		return nil, fmt.Errorf("%s needs Company Name and Symbol columns", path)
	}
	out := map[string]string{}
	for _, r := range rows[1:] {
		out[normalize(r[name])] = strings.TrimSpace(r[sym])
	}
	return out, nil
}

// publishedToday treats a missing or unreadable date as today, to be cautious.
func publishedToday(date string, now time.Time) bool {
	for _, f := range []string{time.RFC1123Z, time.RFC1123, "02-Jan-2006 15:04:05"} {
		if t, err := time.ParseInLocation(f, strings.TrimSpace(date), ist); err == nil {
			return t.In(ist).Format("2006-01-02") == now.In(ist).Format("2006-01-02")
		}
	}
	return true
}

func refreshNews(names map[string]string) error {
	req, err := http.NewRequest("GET", *newsURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	var feed struct {
		Items []struct {
			Title string `xml:"title"`
			Desc  string `xml:"description"`
			Date  string `xml:"pubDate"`
		} `xml:"channel>item"`
	}
	dec := xml.NewDecoder(io.LimitReader(resp.Body, 20<<20))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if err := dec.Decode(&feed); err != nil {
		return err
	}
	today := 0
	newsMu.Lock()
	defer newsMu.Unlock()
	for _, it := range feed.Items {
		if !publishedToday(it.Date, time.Now()) {
			continue
		}
		today++
		if sym, ok := names[normalize(it.Title)]; ok {
			blocked[sym] = strings.TrimSpace(it.Desc)
		}
	}
	log.Printf("news: %d items in feed, %d from today, %d stocks blocked", len(feed.Items), today, len(blocked))
	if today == 0 {
		return fmt.Errorf("feed has no items for today")
	}
	return nil
}

func startNews(names map[string]string) {
	refresh := func() {
		if err := refreshNews(names); err != nil {
			log.Printf("WARNING news filter: %v (stocks not yet blocked can still trade)", err)
		}
	}
	refresh()
	go func() {
		for range time.Tick(5 * time.Minute) {
			refresh()
		}
	}()
}

func isBlocked(sym string) bool {
	newsMu.Lock()
	defer newsMu.Unlock()
	_, ok := blocked[sym]
	return ok
}

func printNews() {
	newsMu.Lock()
	defer newsMu.Unlock()
	var syms []string
	for s := range blocked {
		syms = append(syms, s)
	}
	sort.Strings(syms)
	for _, s := range syms {
		fmt.Printf("%-12s %.100s\n", s, blocked[s])
	}
}
