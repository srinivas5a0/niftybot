# nifty-bot

Intraday trading bot for NSE stocks, built on the Zerodha `kite` CLI.
**Paper trading (dry run) is the default. Only `-live` sends real orders.**
Not a proven strategy or financial advice.

## Setup

1. Install Go and the `kite` CLI, and make sure both are on your PATH (`go version`, `kite version`).
2. Unzip the project and `cd nifty-bot`.
3. Download the Nifty 500 list:

       curl -L -A "Mozilla/5.0" -o ind_niftytotalmarket_list.csv https://www.niftyindices.com/IndexConstituent/ind_nifty500list.csv

4. Log in (daily): `kite auth login`
5. Download candle history (places no orders): `go run . -sync`
6. Run all tests: `go test ./...`

## Dry run (paper trading)

    go run .                                   # default indicator strategy, 5m candles
    go run . -max-hold 60m                     # exit after 60 minutes
    go run . -strategy patterns                # chart patterns
    go run . -news-filter                      # skip stocks with NSE announcements today
    go run . -candle 15m                       # other candle lengths: 1m 3m 5m 15m

Start around 9:10 am. New entries stop at 2:45 pm; everything is squared off at 3:10 pm.

## Yahoo Finance quotes

    go run . -yahoo-quotes

Fetches the latest regular-market quote for each symbol from the configured CSV
using Yahoo Finance's NSE ticker suffix (`.NS`). Results append to
`yahoo-quotes-YYYY-MM-DD.csv`; failed symbols are included with an error message.
The CSV includes the source symbol, Yahoo ticker, price, currency, quote time,
and any error. Each run appends a new row for every symbol. Quotes may reflect
the last regular market session rather than a live price; Yahoo Finance may also
throttle requests, in which case failures are recorded in the CSV.
This mode does not connect to Kite or place orders.

## Live trading (real money)

    go run . -live -capital 70000 -max-hold 60m -max-daily-loss 700 -max-open 1 -max-trades 2

- `-capital` is the position value per trade. 70000 uses about 14000 margin at 5x leverage.
- One stopped trade at this size loses about 770, more with slippage. The daily limit only blocks new entries.
- After each ENTER, check in Kite that a stop-loss order is pending for the same quantity.
- Stop with Ctrl-C once and wait for the summary. Then check Kite for open positions and pending orders.
- On `!!!` in the log, check Kite immediately. Cancel the stop before closing a position by hand.
- Restarting resets the trade count and daily loss, and does not recover open positions.
- `-max-hold`, `-news-filter` and `-strategy patterns` have not been verified live. Dry run them first.

## Logging and keeping awake

The bot writes logs to both the terminal and `logs/YYYY-MM-DD.log` (date in IST).
Each run appends to that day's file.

macOS:

    caffeinate -dims go run .

Windows PowerShell: set Sleep to Never in Power settings, then

    go run .

Logging is enabled automatically; no output redirection is needed.

## All options

The CSV path is read from `config.json` by default:

    { "symbols_file": "ind_niftytotalmarket_list.csv" }

Paths in the config file are relative to that file. Pass `-config path/to/config.json`
to select another config, or use `-symbols path/to/file.csv` to override its CSV path.

| Flag | Default | Meaning |
|---|---|---|
| `-config` | config.json | JSON config file |
| `-live` | false | send real orders |
| `-symbols` | config file | stock list CSV; overrides config |
| `-capital` | 10000 | rupees of shares per trade |
| `-max-open` | 3 | open positions at once |
| `-max-trades` | 10 | entries per run |
| `-max-daily-loss` | 500 | no new entries after this net loss |
| `-target` | 1.0 | take profit % (indicator strategy) |
| `-stop` | 1.0 | stop loss %; for patterns, the widest stop allowed |
| `-max-hold` | 0 (off) | exit after this long, e.g. 60m |
| `-candle` | 5m | 1m, 3m, 5m, 15m |
| `-strategy` | indicators | indicators or patterns |
| `-rr` | 2 | patterns: target as multiple of risk |
| `-vol-mult` | 1.5 | patterns: breakout volume multiple |
| `-sync` | false | download history and exit |
| `-yahoo-quotes` | false | fetch Yahoo Finance quotes and exit |
| `-news-filter` | false | block stocks with announcements today |
| `-news-check` | false | print matched stocks and exit |
| `-news-url` | NSE RSS | announcements feed |

`go run . -h` prints the list.

## Useful kite commands

    kite auth login
    kite orders list
    kite portfolio positions
    kite market search INFY
    kite orders cancel --order-id <id> --confirm

## Output files

- `trades-YYYY-MM-DD.csv`: every exit with estimated charges
- `yahoo-quotes-YYYY-MM-DD.csv`: appended Yahoo Finance quotes
- `logs/YYYY-MM-DD.log`: append-only application log
- `data/`: cached candles

## Layout

- `main.go`, `patterns.go`, `history.go`, `news.go`, `report.go`: trading logic (package main)
- `internal/market`: candles and indicators
- `internal/pattern`: `Detector` interface, one type per pattern, and the `Engine`
- `internal/broker`: `Broker` interface and its Kite CLI implementation
