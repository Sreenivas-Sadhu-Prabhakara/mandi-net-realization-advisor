# Mandi Net-Realization Advisor

Agmarknet and eNAM list the **gross** price at every mandi. A farmer cannot tell from that list where a lot will actually net the most once freight, commission, market fee, labour and the weight lost on the road have come out of the sale. This tool does that sum for every market you could reach and ranks them by what lands in your hand, with trend charts of the price and of your own net.

It is a single Go binary with no dependencies outside the standard library. It serves a small web interface on your own machine, keeps everything in one local JSON file, and makes no network call of any kind.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source tools for micro and small businesses in India and the Philippines. Explainer page: <https://sreenivas-sadhu-prabhakara.github.io/mandi-net-realization-advisor/>

## What it does

- **Imports public daily mandi prices** from a CSV you download from data.gov.in (*Current Daily Price of Various Commodities from Various Markets (Mandi)*) or from an Agmarknet price report saved as CSV, or any sheet with market, commodity, date and modal-price columns. Min, max, variety, grade, state and district are read when present. Day-first dates (`02/12/2026`, `02 Dec 2026`) and grouped thousands (`"1,600"`) are handled; bad rows are skipped with a warning naming the line; a re-imported quote for the same day, market, commodity, variety and grade replaces the old one.
- **Keeps your costs per market**: one-way distance; freight per trip, per km (one way or both ways) and per quintal, in any combination; commission %; market fee % if it is deducted from you; labour (hamali) per quintal; other charges per quintal and per lot; transit weight loss %.
- **Ranks the markets** for a commodity (and optionally a variety) and a lot — quantity and vehicle capacity — on the modal, minimum or maximum price, from the latest day or averaged over several days. For every market it shows the full working, how far it trails the best, and the exact price per quintal it would need to report to draw level. Prices older than your limit rank below every fresh one and are flagged. Markets with prices but no costs set up are listed separately, gross only.
- **Charts the trend** of the modal price, or of your net per quintal, at each market over any window, with change, mean, low and high.
- **Exports** the ranking (with every step of the working) and the price store as CSV.

### The arithmetic

All money is integer paise and all percentages integer basis points; every step rounds half away from zero to the paisa.

```
sold        = quantity − quantity × transit loss %
gross       = price per quintal × sold ÷ 100
commission  = gross × commission %
market fee  = gross × market fee %
labour      = labour per quintal × sold ÷ 100
other       = other per quintal × sold ÷ 100 + other per lot
trips       = ⌈quantity ÷ vehicle capacity⌉
freight     = trips × (per trip + per km × km) + per quintal × quantity ÷ 100
              (km = distance, doubled if the per-km rate is charged both ways)
net         = gross − commission − market fee − labour − other − freight
net per q   = net ÷ quintals sent
```

### Worked example (from the tests)

Ten quintals of tomato, pickup carries two tonnes; illustrative charges, not any real mandi's rates.

| | Town | District (eNAM) | Metro terminal |
|---|---|---|---|
| distance | 12 km | 48 km | 165 km |
| freight | ₹18/km both ways | ₹18/km both ways | ₹6,500 per trip |
| commission | 6% | 4% | 8% |
| market fee (seller) | — | 1% | — |
| labour per quintal | ₹25 | ₹30 | ₹40 |
| other per lot | ₹50 | ₹100 | ₹300 |
| transit loss | — | 1% | 3% |
| modal price | ₹1,600 | ₹1,800 | ₹2,200 |
| **net in hand** | **₹14,308.00** | **₹14,804.00** | **₹12,444.80** |
| price to match the best | ₹1,652.77 | — | ₹2,464.37 |

The metro yard quotes ₹400 a quintal more and still leaves ₹2,359.20 less in hand.

## Who it's for

Farmers and farmer producer organisations (FPOs) in India deciding which mandi to send a lot to, and FPO staff who need the comparison on paper for a members' meeting.

## The named sources and rules it works with

| Source / rule | What the tool does with it |
|---|---|
| **Agmarknet** (agmarknet.gov.in), Directorate of Marketing and Inspection, Ministry of Agriculture and Farmers Welfare | Reads its min / max / modal price per quintal by market, commodity, variety and grade from a report saved as CSV |
| **data.gov.in** — *Current Daily Price of Various Commodities from Various Markets (Mandi)* | Reads the dataset's CSV directly, including its `Min_x0020_Price` / `Modal_x0020_Price` / `Arrival_Date` columns |
| **eNAM** (National Agriculture Market), implemented by the Small Farmers' Agribusiness Consortium | A market can be flagged as an eNAM market; the tool does not connect to eNAM |
| **State APMC laws and market-committee rules** (market fee, commission, labour charges) | No rate is shipped. Each is a per-market, user-entered figure labelled *check current rules*, because it differs by state, market and commodity — including whether buyer or seller bears it |
| **Model State/UT Agricultural Produce and Livestock Marketing (Promotion & Facilitation) Act, 2017** | Cited as context only: a model act binds no one until a state adopts it, so none of its proposed limits are encoded |

## Install and run

Go 1.25 or later:

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/mandi-net-realization-advisor
cd mandi-net-realization-advisor
go build -o mandi-net-realization-advisor .
./mandi-net-realization-advisor                      # http://127.0.0.1:8080/
./mandi-net-realization-advisor -addr 127.0.0.1:8138 -data ~/mandi.json

go test ./...                                        # tests
```

To try it before downloading anything: **Import prices → Load illustrative sample** adds three markets marked “(sample)” and four weeks of prices generated by a formula. They are not real quotes; remove them with *Clear all prices* and *Delete*.

The data file (default `./mandi-net-realization-advisor-data.json`) is written atomically with owner-only permissions. Copy it to back up.

### Layout

```
main.go, server.go, store.go     binary, JSON API, atomic JSON store
internal/mandi/                  pure logic: money, dates, CSV import, realization, ranking, trends + tests
web/                             embedded interface (no external scripts or fonts)
docs/                            GitHub Pages explainer
```

## Scope and accuracy — what it does NOT do

- **It does not fetch prices.** "Pull public daily mandi prices" is done by you downloading the file and importing it; the tool makes no outbound connection, by design, so your lot sizes and costs never leave your machine. A daily refresh is a re-import.
- **It ships no market-fee, commission or labour rates.** These are set under each state's APMC law, by the market committee and by agents, and change; every figure is yours to enter. Enter only charges deducted from *your* payment.
- **A modal price is not your price.** It is what most produce fetched that day; your lot's quality, the time of day and the buyer decide yours. Ranking on the minimum price is offered as a cautious plan.
- It does not model payment delay, the value of your own time, return loads, or the price the market would move to if your lot arrived — and it ranks each variety and grade as its own line rather than guessing which one your produce is.
- Transit weight loss is a single percentage you estimate; it is not derived from crop, distance or weather.
- Trend charts show at most eight lines at a time; narrow by variety to see more.
- It is a planning aid, not advice. Confirm charges with the market committee and your commission agent before you load the vehicle.

## Licence

MIT — see [LICENSE](LICENSE).
