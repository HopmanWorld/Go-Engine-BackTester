package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"os"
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

type InstrumentSet struct {
	Name      string
	Finalists []Finalist
}

func main() {
	nq := flag.String("nq", "reports/finalists_index.json", "NQ finalists index")
	es := flag.String("es", "reports/es_finalists_index.json", "ES finalists index")
	mdOut := flag.String("md-out", "reports/nq_vs_es_summary.md", "markdown summary output")
	htmlOut := flag.String("html-out", "reports/nq_vs_es_dashboard.html", "html dashboard output")
	flag.Parse()

	nqSet, err := loadSet("NQ", *nq)
	if err != nil {
		fail(err)
	}
	esSet, err := loadSet("ES", *es)
	if err != nil {
		fail(err)
	}

	if err := os.WriteFile(*mdOut, []byte(buildMarkdown(nqSet, esSet)), 0o644); err != nil {
		fail(err)
	}
	if err := os.WriteFile(*htmlOut, []byte(buildHTML(nqSet, esSet)), 0o644); err != nil {
		fail(err)
	}

	fmt.Printf("Instrument summary written to %s\n", *mdOut)
	fmt.Printf("Instrument dashboard written to %s\n", *htmlOut)
}

func loadSet(name, path string) (InstrumentSet, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return InstrumentSet{}, err
	}
	var finalists []Finalist
	if err := json.Unmarshal(raw, &finalists); err != nil {
		return InstrumentSet{}, err
	}
	return InstrumentSet{Name: name, Finalists: finalists}, nil
}

func buildMarkdown(nq, es InstrumentSet) string {
	nqMax := pick(nq, "Max Profit")
	esMax := pick(es, "Max Profit")
	nqBal := pick(nq, "Balanced")
	esBal := pick(es, "Balanced")
	nqLow := pick(nq, "Low Drawdown")
	esLow := pick(es, "Low Drawdown")

	return fmt.Sprintf(`# NQ vs ES Summary

## Max Profit

- NQ: net $%.2f | PF %.2f | DD $%.2f | Sharpe %.2f | Trades %d
- ES: net $%.2f | PF %.2f | DD $%.2f | Sharpe %.2f | Trades %d

## Balanced

- NQ: net $%.2f | PF %.2f | DD $%.2f | Sharpe %.2f | Trades %d
- ES: net $%.2f | PF %.2f | DD $%.2f | Sharpe %.2f | Trades %d

## Low Drawdown

- NQ: net $%.2f | PF %.2f | DD $%.2f | Sharpe %.2f | Trades %d
- ES: net $%.2f | PF %.2f | DD $%.2f | Sharpe %.2f | Trades %d

## Read

- Highest upside: %s
- Stronger balanced profile: %s
- Stronger low-drawdown profile: %s
`,
		nqMax.NetProfit, nqMax.PF, nqMax.MaxDD, nqMax.Sharpe, nqMax.Trades,
		esMax.NetProfit, esMax.PF, esMax.MaxDD, esMax.Sharpe, esMax.Trades,
		nqBal.NetProfit, nqBal.PF, nqBal.MaxDD, nqBal.Sharpe, nqBal.Trades,
		esBal.NetProfit, esBal.PF, esBal.MaxDD, esBal.Sharpe, esBal.Trades,
		nqLow.NetProfit, nqLow.PF, nqLow.MaxDD, nqLow.Sharpe, nqLow.Trades,
		esLow.NetProfit, esLow.PF, esLow.MaxDD, esLow.Sharpe, esLow.Trades,
		winner(nqMax.NetProfit, esMax.NetProfit, "NQ", "ES"),
		winnerByInt(nqBal.RankSum, esBal.RankSum, "NQ", "ES"),
		winnerInverse(nqLow.MaxDD, esLow.MaxDD, "NQ", "ES"),
	)
}

func buildHTML(nq, es InstrumentSet) string {
	nqMax := pick(nq, "Max Profit")
	esMax := pick(es, "Max Profit")
	nqBal := pick(nq, "Balanced")
	esBal := pick(es, "Balanced")
	nqLow := pick(nq, "Low Drawdown")
	esLow := pick(es, "Low Drawdown")

	row := func(label string, a, b Finalist) string {
		return fmt.Sprintf(`
      <tr>
        <td>%s</td>
        <td><strong>NQ</strong> $%s / PF %s / DD $%s / Sharpe %s</td>
        <td><strong>ES</strong> $%s / PF %s / DD $%s / Sharpe %s</td>
      </tr>`,
			html.EscapeString(label),
			num(a.NetProfit), num(a.PF), num(a.MaxDD), num(a.Sharpe),
			num(b.NetProfit), num(b.PF), num(b.MaxDD), num(b.Sharpe),
		)
	}

	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>NQ vs ES Comparison</title>
  <style>
    body { margin:0; font-family:"Avenir Next","Segoe UI",sans-serif; background:#f5f1ea; color:#172127; }
    .wrap { max-width:1100px; margin:0 auto; padding:40px 18px 64px; }
    h1 { font-size:clamp(34px,5vw,56px); line-height:0.95; margin:0 0 12px; }
    p { color:#5c6763; line-height:1.6; }
    .hero { margin-bottom:26px; }
    .bands { display:grid; grid-template-columns:repeat(auto-fit,minmax(250px,1fr)); gap:16px; margin:28px 0; }
    .band { background:white; border-radius:22px; padding:22px; box-shadow:0 16px 40px rgba(20,30,35,0.08); border:1px solid rgba(20,30,35,0.1); }
    .band h2 { margin:0 0 8px; font-size:28px; }
    .tag { display:inline-block; padding:6px 10px; border-radius:999px; background:#edf4f1; color:#1d6c58; font-size:12px; text-transform:uppercase; letter-spacing:0.08em; }
    table { width:100%%; border-collapse:collapse; background:white; border-radius:24px; overflow:hidden; box-shadow:0 16px 40px rgba(20,30,35,0.08); }
    th, td { padding:16px 18px; border-top:1px solid rgba(20,30,35,0.08); text-align:left; vertical-align:top; }
    th { font-size:12px; text-transform:uppercase; letter-spacing:0.08em; color:#5c6763; }
  </style>
</head>
<body>
  <main class="wrap">
    <section class="hero">
      <div class="tag">Instrument Comparison</div>
      <h1>NQ vs ES, compared on the same finalist framework.</h1>
      <p>This dashboard compares the current finalist sets for NQ and ES so the team can decide which instrument has the stronger opportunity profile for the strategy as it stands today.</p>
    </section>
    <section class="bands">
      <article class="band">
        <h2>Highest Upside</h2>
        <p>NQ max-profit finalist: <strong>$%s</strong><br>ES max-profit finalist: <strong>$%s</strong></p>
        <p>Current winner: <strong>%s</strong></p>
      </article>
      <article class="band">
        <h2>Balanced Profile</h2>
        <p>NQ balanced rank-sum: <strong>%d</strong><br>ES balanced rank-sum: <strong>%d</strong></p>
        <p>Current winner: <strong>%s</strong></p>
      </article>
      <article class="band">
        <h2>Low Drawdown</h2>
        <p>NQ low-DD finalist: <strong>$%s</strong><br>ES low-DD finalist: <strong>$%s</strong></p>
        <p>Current winner: <strong>%s</strong></p>
      </article>
    </section>
    <table>
      <thead>
        <tr><th>Profile</th><th>NQ</th><th>ES</th></tr>
      </thead>
      <tbody>
        %s
        %s
        %s
      </tbody>
    </table>
  </main>
</body>
</html>`,
		num(nqMax.NetProfit), num(esMax.NetProfit), winner(nqMax.NetProfit, esMax.NetProfit, "NQ", "ES"),
		nqBal.RankSum, esBal.RankSum, winnerByIntInverse(nqBal.RankSum, esBal.RankSum, "NQ", "ES"),
		num(nqLow.MaxDD), num(esLow.MaxDD), winnerInverse(nqLow.MaxDD, esLow.MaxDD, "NQ", "ES"),
		row("Max Profit", nqMax, esMax),
		row("Balanced", nqBal, esBal),
		row("Low Drawdown", nqLow, esLow),
	)
}

func pick(set InstrumentSet, name string) Finalist {
	for _, f := range set.Finalists {
		if f.Name == name {
			return f
		}
	}
	return Finalist{Name: name}
}

func winner(a, b float64, aName, bName string) string {
	if a >= b {
		return aName
	}
	return bName
}

func winnerInverse(a, b float64, aName, bName string) string {
	if a <= b {
		return aName
	}
	return bName
}

func winnerByInt(a, b int, aName, bName string) string {
	if a >= b {
		return aName
	}
	return bName
}

func winnerByIntInverse(a, b int, aName, bName string) string {
	if a <= b {
		return aName
	}
	return bName
}

func num(v float64) string {
	return fmt.Sprintf("%.2f", v)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
