package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"os"
	"strings"
)

type Finalist struct {
	Name       string          `json:"name"`
	Source     string          `json:"source"`
	PresetPath string          `json:"preset_path"`
	NetProfit  float64         `json:"net_profit"`
	Trades     int             `json:"trades"`
	WinRate    float64         `json:"win_rate"`
	PF         float64         `json:"profit_factor"`
	MaxDD      float64         `json:"max_drawdown"`
	Sharpe     float64         `json:"sharpe"`
	RankSum    int             `json:"rank_sum"`
	Params     json.RawMessage `json:"params"`
}

func main() {
	index := flag.String("index", "reports/finalists_index.json", "finalists index json")
	out := flag.String("out", "reports/finalists_dashboard.html", "html dashboard output")
	flag.Parse()

	raw, err := os.ReadFile(*index)
	if err != nil {
		fail(err)
	}

	var finalists []Finalist
	if err := json.Unmarshal(raw, &finalists); err != nil {
		fail(err)
	}

	htmlDoc := buildHTML(finalists)
	if err := os.WriteFile(*out, []byte(htmlDoc), 0o644); err != nil {
		fail(err)
	}

	fmt.Printf("Finalists dashboard written to %s\n", *out)
}

func buildHTML(finalists []Finalist) string {
	var cards strings.Builder
	var rows strings.Builder
	var details strings.Builder

	for i, finalist := range finalists {
		themeClass := []string{"theme-profit", "theme-balanced", "theme-drawdown"}[min(i, 2)]
		prettyJSON := prettyParams(finalist.Params)
		cards.WriteString(fmt.Sprintf(`
      <article class="card %s">
        <div class="eyebrow">%s</div>
        <h2>%s</h2>
        <p class="source">Source: %s</p>
        <div class="metric-grid">
          <div><span>Net Profit</span><strong>$%s</strong></div>
          <div><span>Profit Factor</span><strong>%s</strong></div>
          <div><span>Max Drawdown</span><strong>$%s</strong></div>
          <div><span>Sharpe</span><strong>%s</strong></div>
          <div><span>Win Rate</span><strong>%s%%</strong></div>
          <div><span>Trades</span><strong>%d</strong></div>
        </div>
        <div class="preset-line">Preset: <code>%s</code></div>
      </article>`,
			themeClass,
			html.EscapeString(finalist.Name),
			html.EscapeString(finalist.Name),
			html.EscapeString(finalist.Source),
			money(finalist.NetProfit),
			num(finalist.PF),
			money(finalist.MaxDD),
			num(finalist.Sharpe),
			num(finalist.WinRate*100),
			finalist.Trades,
			html.EscapeString(finalist.PresetPath),
		))

		rows.WriteString(fmt.Sprintf(`
          <tr>
            <td>%s</td>
            <td>$%s</td>
            <td>%s</td>
            <td>$%s</td>
            <td>%s</td>
            <td>%s%%</td>
            <td>%d</td>
          </tr>`,
			html.EscapeString(finalist.Name),
			money(finalist.NetProfit),
			num(finalist.PF),
			money(finalist.MaxDD),
			num(finalist.Sharpe),
			num(finalist.WinRate*100),
			finalist.Trades,
		))

		details.WriteString(fmt.Sprintf(`
      <details class="params-block">
        <summary>%s Parameters</summary>
        <pre>%s</pre>
      </details>`,
			html.EscapeString(finalist.Name),
			html.EscapeString(prettyJSON),
		))
	}

	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Finalist Strategy Dashboard</title>
  <style>
    :root {
      --bg: #f3efe7;
      --ink: #182126;
      --muted: #5f6764;
      --card: rgba(255,255,255,0.82);
      --line: rgba(24,33,38,0.12);
      --profit: #0c7a5f;
      --balanced: #ab5b17;
      --drawdown: #215b9a;
      --shadow: 0 18px 50px rgba(28, 33, 38, 0.08);
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      font-family: "Avenir Next", "Segoe UI", sans-serif;
      background:
        radial-gradient(circle at top left, rgba(12,122,95,0.16), transparent 32%%),
        radial-gradient(circle at top right, rgba(171,91,23,0.16), transparent 28%%),
        linear-gradient(180deg, #fcfaf5 0%%, var(--bg) 100%%);
      color: var(--ink);
    }
    .wrap {
      max-width: 1220px;
      margin: 0 auto;
      padding: 40px 20px 72px;
    }
    .hero {
      display: grid;
      gap: 14px;
      margin-bottom: 28px;
    }
    .kicker {
      text-transform: uppercase;
      letter-spacing: 0.18em;
      font-size: 12px;
      color: var(--muted);
    }
    h1 {
      margin: 0;
      font-size: clamp(34px, 5vw, 58px);
      line-height: 0.94;
      max-width: 850px;
    }
    .lede {
      margin: 0;
      max-width: 820px;
      color: var(--muted);
      font-size: 17px;
      line-height: 1.6;
    }
    .cards {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
      gap: 18px;
      margin: 28px 0 34px;
    }
    .card {
      background: var(--card);
      border: 1px solid var(--line);
      border-radius: 22px;
      padding: 22px;
      box-shadow: var(--shadow);
      backdrop-filter: blur(10px);
      position: relative;
      overflow: hidden;
    }
    .card::before {
      content: "";
      position: absolute;
      inset: 0 auto auto 0;
      width: 100%%;
      height: 5px;
      background: currentColor;
      opacity: 0.9;
    }
    .theme-profit { color: var(--profit); }
    .theme-balanced { color: var(--balanced); }
    .theme-drawdown { color: var(--drawdown); }
    .card h2 {
      color: var(--ink);
      margin: 8px 0 8px;
      font-size: 28px;
    }
    .eyebrow, .source, .preset-line {
      color: var(--muted);
      font-size: 13px;
    }
    .metric-grid {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 12px;
      margin: 18px 0;
    }
    .metric-grid div {
      padding: 12px 14px;
      border-radius: 16px;
      background: rgba(255,255,255,0.66);
      border: 1px solid rgba(24,33,38,0.08);
    }
    .metric-grid span {
      display: block;
      color: var(--muted);
      font-size: 12px;
      margin-bottom: 4px;
    }
    .metric-grid strong {
      color: var(--ink);
      font-size: 21px;
    }
    .table-shell, .details-shell {
      background: rgba(255,255,255,0.78);
      border: 1px solid var(--line);
      border-radius: 24px;
      box-shadow: var(--shadow);
      overflow: hidden;
      margin-top: 22px;
    }
    .table-shell h3, .details-shell h3 {
      margin: 0;
      padding: 20px 22px 8px;
      font-size: 24px;
    }
    .table-shell p, .details-shell p {
      margin: 0;
      padding: 0 22px 16px;
      color: var(--muted);
    }
    table {
      width: 100%%;
      border-collapse: collapse;
      font-size: 14px;
    }
    th, td {
      text-align: left;
      padding: 14px 22px;
      border-top: 1px solid var(--line);
    }
    th {
      font-size: 12px;
      letter-spacing: 0.08em;
      text-transform: uppercase;
      color: var(--muted);
    }
    .params-block {
      border-top: 1px solid var(--line);
    }
    .params-block summary {
      cursor: pointer;
      padding: 16px 22px;
      font-weight: 700;
      list-style: none;
    }
    .params-block summary::-webkit-details-marker { display: none; }
    .params-block pre {
      margin: 0;
      padding: 0 22px 22px;
      overflow: auto;
      font-size: 12px;
      line-height: 1.6;
      color: #1f2933;
    }
    code {
      font-family: "SFMono-Regular", Menlo, monospace;
      font-size: 12px;
      background: rgba(24,33,38,0.06);
      padding: 2px 6px;
      border-radius: 7px;
    }
    @media (max-width: 720px) {
      th, td { padding: 12px 14px; }
      .metric-grid { grid-template-columns: 1fr; }
      .wrap { padding: 28px 14px 48px; }
    }
  </style>
</head>
<body>
  <main class="wrap">
    <section class="hero">
      <div class="kicker">Team Review Dashboard</div>
      <h1>Finalist Strategy Presets, reformatted for decision meetings.</h1>
      <p class="lede">This view turns the finalist JSON presets into a presentation-friendly comparison. It highlights the three current profiles: highest upside, strongest balance, and strongest capital protection among high-profit candidates.</p>
    </section>

    <section class="cards">%s
    </section>

    <section class="table-shell">
      <h3>Side-by-Side Comparison</h3>
      <p>Use this table for quick team discussion before opening the full parameter blocks.</p>
      <table>
        <thead>
          <tr>
            <th>Profile</th>
            <th>Net Profit</th>
            <th>PF</th>
            <th>Max DD</th>
            <th>Sharpe</th>
            <th>Win Rate</th>
            <th>Trades</th>
          </tr>
        </thead>
        <tbody>%s
        </tbody>
      </table>
    </section>

    <section class="details-shell">
      <h3>Preset Details</h3>
      <p>Each block expands to the full parameter payload so the team can review the exact preset without opening raw JSON files.</p>%s
    </section>
  </main>
</body>
</html>`, cards.String(), rows.String(), details.String())
}

func prettyParams(raw json.RawMessage) string {
	var any map[string]any
	if err := json.Unmarshal(raw, &any); err != nil {
		return string(raw)
	}
	out, err := json.MarshalIndent(any, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(out)
}

func money(v float64) string {
	return fmt.Sprintf("%.2f", v)
}

func num(v float64) string {
	return fmt.Sprintf("%.2f", v)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
