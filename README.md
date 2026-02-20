# Echo-Echo (e-e)

A Claude-like CLI tool for financial agents — built for low-latency monitoring, prediction market arbitrage, and real-time WebSocket data feeds.

Echo-Echo connects to crypto exchanges and prediction markets simultaneously, normalizes their data streams, and surfaces arbitrage opportunities with minimal latency. Think of it as your always-on terminal copilot for markets.

**Status**: Phase 1 (Observe Mode) — data feeds flowing, no trading yet.

## What It Does Today

- **`ee doctor`** — Health checks across all endpoints (DNS, WebSocket, REST, clock drift)
- **`ee markets`** — Discover active BTC prediction markets on Polymarket
- **`ee watch`** — Live dual-feed dashboard: Coinbase BTC prices + Polymarket book data, refreshing at 500ms
- **JSONL session logging** — Every feed event captured for analysis

## What's Coming

- Interactive agent shell (`ee chat`) with Bubble Tea UI + DSPy-Go
- Latency arbitrage signal detection
- Order execution (prediction markets)
- Multi-exchange support
- Historical replay from JSONL logs

## Setup

```bash
# Clone
git clone https://github.com/esogelola/e-e.git && cd e-e

# Build
go build -o ee .

# Run
./ee              # Show banner
./ee doctor       # Check connectivity
./ee markets      # List active BTC markets
./ee watch        # Live monitoring dashboard
./ee watch --log  # With JSONL session logging
```

Requires Go 1.21+. No API keys needed for Phase 1.

### Configuration (optional)

```bash
cp config.example.yaml config.yaml
```

Works with sensible defaults out of the box — config is only needed to override endpoints or display settings.

## Project Structure

```
cmd/           Cobra commands (root, doctor, markets, watch)
internal/
  config/      Viper YAML config loading
  display/     Lipgloss terminal styling, ASCII banner, tables
  feeds/       Coinbase WS + Polymarket REST/WS feed clients
  log/         JSONL append-only session logger
```

## License

MIT
