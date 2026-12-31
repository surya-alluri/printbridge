# PrintBridge

![PrintBridge banner](assets/banner.png)

Made by **Surya Alluri**.

**Print PDFs and photos to your Wi-Fi printer from Linux. No ads. No cloud. Files never leave your network.**

[![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![CI](https://github.com/surya-alluri/printbridge/actions/workflows/ci.yml/badge.svg)](https://github.com/surya-alluri/printbridge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/surya-alluri/printbridge?color=ff6a00)](https://github.com/surya-alluri/printbridge/releases)
[![Licence](https://img.shields.io/badge/licence-MIT%20OR%20Apache--2.0-orange)](LICENSE-MIT)
[![RAM](https://img.shields.io/badge/RAM-~12%20MB-orange)](#how-light-is-it)
[![Website](https://img.shields.io/badge/website-printbridge-orange)](https://surya-alluri.github.io/printbridge/)
[![YouTube](https://img.shields.io/badge/YouTube-%40LocalLabHQ-red?logo=youtube)](https://www.youtube.com/@LocalLabHQ)

Your Canon printer's own app is buggy. The third-party printing app shows ads.
PrintBridge is the third option: a tiny Linux app written in **Go** with a **graphical setup wizard**
(no terminal, ever) that discovers your printer, previews your file, and sends the
job straight to the printer — from the laptop, or from another device's browser.

> **Why not just a website?** Browsers deliberately cannot discover or talk to
> printers on your Wi-Fi — the same protection that stops random websites scanning
> your home network. So PrintBridge is a tiny local helper with a web interface:
> the honest architecture that actually works, including from iOS.

![PrintBridge interface: exact page selection](assets/app-preview.png)

## ▶ Watch the video

<p align="center">
  <a href="https://www.youtube.com/watch?v=CfDDheEjVys"><img src="assets/video-thumbnail.png" alt="Watch: PrintBridge — No App. No Ads. No Cloud. Just Print." width="640"></a>
</p>

<p align="center"><strong><a href="https://www.youtube.com/watch?v=CfDDheEjVys">PrintBridge — No App. No Ads. No Cloud. Just Print.</a></strong> · on the <a href="https://www.youtube.com/@LocalLabHQ">Local Lab YouTube channel</a></p>

## Features

- **Documents & photos** — PDF, JPG, PNG, GIF, WEBP, BMP, TIFF, TXT; Office files
  (DOCX/XLSX/PPTX/ODT…) when LibreOffice is installed; multiple photos grouped onto sheets
- **Preview before printing** — every page as a thumbnail, tap to preview large,
  **tick pages to print only those pages**, All/Odd/Even shortcuts, live sheet estimate
- **Full settings** — copies, collate, page ranges, colour / black-&-white, duplex
  (long/short edge), paper size & type, quality (draft/normal/high), orientation,
  scaling (fit/fill/actual), pages-per-sheet (1/2/4/6/9), reverse order, rotation
- **Printer discovery** — mDNS (IPP/IPPS), CUPS queues, network scan, add-by-IP,
  and LPD-only printers (e.g. Canon LBP lasers) shown with driver guidance
  instead of silently finding nothing; virtual PDF queues hidden by default
- **Smart format handling** — PDF-capable printers receive the PDF untouched;
  Canon inkjets that only accept raster (URF/PWG) get pages rendered locally
- **Live queue, cancel** — live job status from the printer, ink levels when
  the printer reports them, plain-English errors with fix hints
- **Presets** — "Exam notes · B/W duplex", "Photo · glossy 4×6", plus your own
- **Print from other devices** — optional home-Wi-Fi access protected by a PIN;
  add to home screen, no app install
- **Private by design** — no account, no ads, no telemetry, files never stored, temporary copies auto-delete
- **Bold text on paper** — one tick thickens printed text for easier reading
- **Easy to read, easy to check** — text-size options,
  paste/drag-anywhere/Ctrl+P printing, last settings remembered, and a
  one-tap **Check my setup** diagnostics panel in plain English

📖 **Full guide: [DOCUMENTATION.md](DOCUMENTATION.md)** — install, printing,
device access, driver-only printers, privacy, troubleshooting.

## Install

### Linux Mint / Ubuntu / Debian (recommended, graphical)

1. Download the **`.deb`** from the [latest release](https://github.com/surya-alluri/printbridge/releases/latest)
2. **Double-click** it → **Install** → enter your password
3. Open your **app menu**, search **PrintBridge**, click it
4. The **setup wizard** opens: pick your printer → test page → done

No terminal at any step. Uninstall from Software Manager like any app.

### Other distros

- **AppImage** (x86_64) from the releases page — right-click → Properties →
  Permissions → "Allow executing file as program", then double-click.
  Needs FUSE 2 (`libfuse2t64` on Ubuntu 24.04 / Mint 22).
- **Tarball** — extract and run the `printbridge` binary, or build from source:

```sh
git clone https://github.com/surya-alluri/printbridge
cd printbridge
go build -trimpath -ldflags="-s -w" -o printbridge .
./printbridge
```

### Optional helpers (install graphically from your Software store)

| Package | Unlocks |
|---|---|
| `poppler-utils` | Printing PDFs to raster-only Canon inkjets (local rendering) |
| `libreoffice` | Printing Office documents |
| `cups` | Using printer queues/drivers already set up on Linux |

## Printer on a different Wi-Fi network?

PrintBridge must be able to **reach** the printer. If the printer is on a separate
network from your Linux computer, pick one:

1. **Move the printer** onto the same network (2.4 GHz band for most printers), or
2. **Dual-home the computer** — ethernet cable to the printer's router, or a cheap
   USB Wi-Fi adapter joined to the printer's network. The computer stays on your
   main network too; only printing crosses over. Home Assistant and everything
   else keep working untouched, or
3. **Add by IP** in the Printers tab, if the two networks are routed together.

Discovery (mDNS) cannot cross routers — that is a networking rule, not a
PrintBridge limit. Add-by-IP exists exactly for this case.

## How light is it?

Measured on the development machine: **~12 MB RAM** idle, **8 MB** single static
binary, no Electron, no runtime dependencies for the core. The interface is
embedded HTML/CSS/JS served locally — the same page works on the laptop and other devices.

## How it works

```
Any device browser
        │  (your home Wi-Fi, optional PIN)
        ▼
PrintBridge on Linux ── mDNS discovery ──► finds printers
        │  IPP (PDF / URF / PWG raster / JPEG) or CUPS queue
        ▼
Wi-Fi printer (Canon, HP, Epson, Brother — any IPP/AirPrint model)
```

- IPP 1.1 client written from scratch (Go standard library only for the core)
- mDNS/DNS-SD browser written from scratch — no Avahi dependency
- URF (Apple Raster) and PWG Raster encoders for raster-only printers
- Format ladder per printer: PDF direct → URF/PWG rendered locally → JPEG → CUPS
- Settings are gated on what the printer actually reports it supports —
  unsupported options are never faked

## Configuration & privacy

- Config lives in `~/.config/printbridge/config.json` (mode 600)
- Binds to `127.0.0.1` by default; home-Wi-Fi access is an explicit opt-in
  in the wizard/Settings, with an optional PIN
- IPPS printers use self-signed certificates; PrintBridge accepts them on your
  LAN only (this is how AirPrint printers ship)
- Files are never stored: temporary copies are deleted immediately after printing, and no print history is kept on disk. There is no retention option

## Roadmap

- Scanning via eSCL/AirScan (where the printer exposes it)
- Booklet / poster imposition
- Windows/macOS builds if people ask

## Contributing

Issues and pull requests welcome — especially real-printer reports: model,
what worked, what didn't, and the exact error message. Run tests with `go test ./...`
(the suite includes a fake IPP printer, so no hardware needed).

![How PrintBridge works](assets/how-it-works.png)

## Licence

Dual-licensed under **MIT OR Apache-2.0** — pick whichever suits you.
See [LICENSE-MIT](LICENSE-MIT) and [LICENSE-APACHE](LICENSE-APACHE).

Built by [Surya Alluri](https://github.com/surya-alluri), vibe-coded with Muse.
Sibling project: [Homecoming](https://github.com/surya-alluri/Homecoming) —
privacy-first arrival detection for Home Assistant.
