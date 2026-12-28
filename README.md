# Supplier Voucher & Service-Confirmation Issuer

Part of **Open MSME**, a catalog of free, open-source tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>

## What it does

- **Issues numbered service vouchers** to hotels, transporters and activity suppliers. Each voucher has the guest names, the number of guests, the dates written so nobody can misread them, the rooms, vehicle or activity, what is included, and who pays. The register gives the number (`SV-2027-0001`, …) and never reuses one.
- **Prepares the voucher** as a WhatsApp message with a `wa.me` link, as a PDF and as a print view. **You** send it; the tool sends nothing. A voucher stays "prepared" until you mark it sent.
- **Records what the supplier says back.** A voucher can be confirmed (with the supplier's confirmation number), used (redeemed), or a no-show. Each voucher carries a six-character check code. The supplier's reply (`REDEEMED SV-2027-0001 K7Q9XM`) is pasted in, read, and tied to the exact revision the supplier holds.
- **Keeps old revisions when a voucher is amended.** An amendment is a new revision with a new check code, and the old one is stamped superseded. A voucher whose newest revision is not marked sent, or a cancellation the supplier was not told about, shows in red.
- **Ties every supplier bill to vouchers.** It refuses a bill tied to no voucher, a voucher from another supplier, a bill in a different currency from its voucher, a bill number already recorded, and voucher lines that add up to more than the bill total. It records but flags in red:
  - any part of a bill that no voucher covers
  - a bill above the agreed amount
  - a bill for a voucher not reported as used
  - a bill for a cancelled voucher
  - a bill for a voucher that told the supplier the guest pays directly

  It flags in amber a voucher billed on more than one bill, a bill for a no-show, and a bill for a voucher with no agreed amount to check it against. It tracks payments and what is still to pay, and refuses an overpayment. Bills and vouchers export as CSV.
- **Detects changes to the register.** The data file is append-only and SHA-256 hash-chained (canonical form `svsc-entry-v1`). A verify step re-walks the chain and names the first entry that was edited, removed or reordered. While the chain is broken, the tool refuses every write.

## Who it's for

Tour operators, DMCs and travel agents in India and the Philippines who confirm hotels, transport and activities for booked guests, and settle supplier bills afterwards. Amounts are in INR or PHP, kept as whole paise or centavos.

## The named rules it implements

No statute or regulator prescribes what a supplier service voucher must contain. **The voucher layout is this tool's own working layout**, kept in one file, `internal/voucher/layout.go`. The tool relies on these outside conventions only:

| Rule or convention | How the tool uses it | Source (date read) |
|---|---|---|
| WhatsApp click-to-chat: `https://wa.me/<number>?text=<urlencoded>`, full international number, without zeros, brackets or dashes | Builds the link from the supplier's number; refuses a number without its `+` country code | WhatsApp Help Center, "How to use click to chat", https://faq.whatsapp.com/5913398998672934/ (29 Dec 2026) |
| PDF 1.4 base-14 fonts, WinAnsiEncoding | The stdlib PDF uses Courier only; it refuses characters outside Windows-1252 and names them | PDF 1.4 reference; the tool's own choice |
| Chase a confirmation 3 days before the service | Flags an unconfirmed voucher in red; you can change the number in Settings | **This tool's own convention**, not a rule |

## Install and run

Requires Go 1.25 or later. The tool uses the standard library only.

```sh
go build
./supplier-voucher-service-confirmation -addr 127.0.0.1:8080 -data ./supplier-voucher-service-confirmation-data.json
```

Open `http://127.0.0.1:8080`. To start, put your business name in **Settings & data**, add a supplier in **Suppliers**, then issue a voucher.

Tests: `gofmt -l . && go vet ./... && go test ./...`

### Your data

Everything lives in the one JSON file named by `-data`. It holds guest names, supplier contacts and bills, and is written with permission `0600`, so only your own user account (and anyone with administrator rights on the machine) can read it. Writes are atomic: a temporary file is written, then renamed into place. The tool refuses to open an empty, cut-off or foreign file rather than starting an empty register over it. Exported file names carry voucher numbers only, never guest names. The tool makes no outbound network connection.

## Scope and accuracy: what it does not do

- It does **not send** anything. The `wa.me` link opens WhatsApp on your device with the message filled in, and you press send. "Sent" and "confirmed" are your own records.
- Suppliers cannot reach the tool. Their redemption comes back to you and you record it. A redemption recorded without the check code is matched by voucher number alone, and the tool marks it that way.
- One machine, one register. Devices do not sync.
- It does not compute GST, VAT, TCS or any tax. It compares a bill with the agreed amount you typed, and a voucher without an agreed amount is flagged as uncheckable. For hotel GST, see the sibling tool [Hotel Room GST Rate & Tax-Invoice Helper](https://sreenivas-sadhu-prabhakara.github.io/hotel-room-gst-rate-tax-invoice/). For pricing, see [Group-Tour Per-Pax Margin Calculator](https://sreenivas-sadhu-prabhakara.github.io/group-tour-per-pax-margin-calculator/) and [Itinerary-to-PDF Quote Builder](https://sreenivas-sadhu-prabhakara.github.io/itinerary-pdf-quote-builder/).
- The built-in PDF covers Latin script only (Windows-1252). For other scripts, use the browser's print view and save it as PDF.
- Attention lists come only from what is recorded here. A bill you have not entered cannot appear in them.
- Amounts are displayed with international grouping (`INR 140,000.00`). Indian grouping (`1,40,000`) is accepted as input.

MIT licensed.
