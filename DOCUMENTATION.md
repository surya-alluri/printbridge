# PrintBridge — Complete Guide

Print PDFs and photos to your Wi-Fi printer from Linux. No ads, no cloud,
no account. Files never leave your network.

- **Website:** https://surya-alluri.github.io/printbridge/
- **Downloads:** https://github.com/surya-alluri/printbridge/releases
- **Licence:** MIT OR Apache-2.0

---

## 1. Why PrintBridge exists

Printer manufacturers' apps are often buggy, and third-party printing apps
show ads. A pure website cannot print for you either: browsers deliberately
cannot discover or talk to printers on your Wi-Fi (the same protection that
stops random websites scanning your home network).

PrintBridge is the honest architecture that actually works: a tiny helper
(~12 MB RAM) running on your Linux computer, with a web interface you open
in any browser — on the computer itself, or on another device on the same
Wi-Fi. The file goes from your device to the Linux computer to the printer.
Nothing is uploaded anywhere.

## 2. Install (graphical, no terminal)

### Linux Mint / Ubuntu / Debian

1. Download the **`.deb`** from the
   [latest release](https://github.com/surya-alluri/printbridge/releases/latest)
   (`printbridge_<version>_amd64.deb` for most PCs,
   `arm64` for Raspberry Pi / ARM).
2. **Double-click** it → **Install** → enter your password.
3. Open your **app menu**, search **PrintBridge**, click it.
4. The **setup wizard** opens in your browser: pick your printer →
   print a test page → optionally enable device access → done.

Uninstall any time from Software Manager, like any app.

### Other Linux distros

- **AppImage** (x86_64): right-click → Properties → Permissions →
  "Allow executing file as program", then double-click.
  Needs FUSE 2 (`libfuse2t64` on Ubuntu 24.04 / Mint 22).
- **Tarball / from source:**

  ```sh
  git clone https://github.com/surya-alluri/printbridge
  cd printbridge
  go build -trimpath -ldflags="-s -w" -o printbridge .
  ./printbridge
  ```

### Optional helpers

Install these graphically from your Software store if you need them:

| Package | Unlocks |
|---|---|
| `poppler-utils` | Page previews; printing PDFs to raster-only printers |
| `libreoffice` | Printing Office documents (DOCX/XLSX/PPTX/ODT…) |
| `cups` | Printer queues/drivers already set up on Linux (needed for printers without IPP/AirPrint) |

## 3. Printing

1. **Drop a file** anywhere on the PrintBridge window, tap the drop area to
   browse, or **paste** an image (Ctrl+V). PDFs, JPG, PNG, GIF, WEBP, BMP,
   TIFF, TXT, and Office files (with LibreOffice) are supported. Multiple
   photos group onto sheets.
2. **Preview:** every page appears as a thumbnail. Tap a page to see it
   large. **Tick pages to print only those pages** — if you tick page 2,
   only page 2 prints. Shortcuts: **All pages**, **Odd only**, **Even only**
   (odd + flip + even = manual duplex on single-sided printers).
3. **Settings:** copies, collate, page range, colour / black-&-white,
   duplex, paper size & type, quality, orientation, scaling
   (fit/fill/actual), pages-per-sheet (1/2/4/6/9), reverse order, rotation.
   Options your printer does not support are disabled with an explanation —
   never faked. For example, on a single-sided printer the duplex buttons
   are greyed out and flip guidance is shown instead.
4. Press **Print** (or Ctrl+P). The summary line shows exactly how many
   sheets will come out before you commit.
5. Your last-used settings are remembered for next time. Save any settings
   combination as a **preset** for one-tap reuse.

### Print from other devices

Enable **Settings → Print from other devices on home Wi-Fi**, restart
PrintBridge, then open the shown address (e.g. `http://192.168.1.50:8787`)
in Safari/Chrome on the same Wi-Fi. Add it to the home screen for an
app-like icon. Set a **PIN** in Settings so only your devices can print.

Away from home? If the Linux computer and your device share a private
network such as Tailscale, the same address works over it
(e.g. `http://your-computer.tailnet.ts.net:8787`) — the print still comes
out of the printer at home, and the computer and printer must be on.

## 4. Printers

### Finding printers

**Printers → Find printers** discovers, in one tap:

- **IPP/IPPS (AirPrint) printers** over mDNS — most modern Canon, HP,
  Epson and Brother models. These print directly, no driver needed.
- **CUPS queues** already set up on the computer.
- **LPD-only printers** (see below) — shown with setup guidance instead of
  silently finding nothing.

Virtual queues (Boomaga, PDF printers) are hidden by default; tick
**Show virtual printers** if you want them.

**Scan network** additionally probes the local subnet for IPP printers
when discovery is blocked. **Add by IP** covers printers on another routed
network — discovery (mDNS) cannot cross routers, which is a networking
rule, not a PrintBridge limit.

### Printers without IPP/AirPrint (e.g. Canon LBP6030w)

Some printers — notably Canon imageCLASS LBP lasers such as the
**LBP6030w/6018w** — advertise only LPD (`_printer._tcp`) and accept only
the manufacturer's own format. No app can print to them directly; they
need the manufacturer's Linux driver installed once as a CUPS queue:

1. Download the Linux driver from the manufacturer (Canon LBP lasers:
   **UFRII LT Printer Driver for Linux** from Canon's support site).
2. Install it (double-click the `.deb`).
3. Add the printer in your system **Printers** settings using its IP
   address (PrintBridge's guidance card shows the IP it found), choosing
   the manufacturer's driver/PPD.
4. In PrintBridge, tap **Find printers** — it now appears as a CUPS queue
   and prints with full preview, exact pages and settings.

This exact setup is PrintBridge's reference test printer and works
flawlessly, including print-only-page-X.

### Printer on a different Wi-Fi network

PrintBridge must be able to **reach** the printer. If the printer is on a
separate network from the Linux computer, pick one:

1. **Move the printer** onto the same network (2.4 GHz band for most
   printers), or
2. **Dual-home the computer** — ethernet cable to the printer's router, or
   a cheap USB Wi-Fi adapter joined to the printer's network, or
3. **Add by IP**, if the two networks are routed together.

## 5. Settings & accessibility

- **Bold text on paper** (in print settings) — thickens the printed
  text itself for easier reading. Works for PDFs, documents and photos,
  on IPP printers and CUPS queues alike; exact page selection still applies.
- **Text size** — Normal / Large / Larger.
- **Theme** — Dark / Light.
- **Start automatically when I log in** — PrintBridge is ready whenever
  the computer is on (systemd user service).
- **Files are never stored** — there is no keep/retention option. Temporary copies are deleted immediately after printing.
- **Check my setup** — one tap runs plain-English health checks: printers
  known, default printer reachable, CUPS, PDF renderer, LibreOffice,
  device access, autostart. Start here when anything misbehaves.

## 6. Queue

The Queue tab lists jobs sent from PrintBridge with live status, and lets
you cancel a job or clear the live queue. Printer cards show state and ink/toner
levels when the printer reports them.

## 7. Privacy & security

- No account, no ads, no telemetry, no cloud. Files travel only between
  your devices and your printer.
- Binds to `127.0.0.1` by default. Home-Wi-Fi access is an explicit
  opt-in, with an optional PIN. Anyone on your Wi-Fi can print if you
  enable access without a PIN — set one.
- Config lives in `~/.config/printbridge/config.json` (mode 600).
- IPPS printers use self-signed certificates; PrintBridge accepts them on
  your LAN only (this is how AirPrint printers ship).
- Temporary file copies are always deleted after printing; no print history is kept on disk.

## 8. Troubleshooting

**"No printers found"**
Printer on? Same network as the computer (or reachable by IP)? Tap
**Find printers** again — sleepy printers sometimes need a second look.
If a guidance card appears, your printer needs its driver first (§4).
Then run **Settings → Check my setup**.

**Printer found but job fails / "not reachable"**
The printer's IP may have changed (DHCP), or it joined a different Wi-Fi.
Check the printer's screen for its current network/IP, reconnect it to
the computer's network, and tap **Find printers**. Giving the printer a
fixed/reserved IP in your router prevents this permanently.

**Preview unavailable**
Install `poppler-utils` from your Software store, then re-select the file.

**Office document will not print**
Install LibreOffice; PrintBridge uses it locally to convert the document.

**Another device cannot open PrintBridge**
Both devices on the same Wi-Fi? Wi-Fi access enabled in Settings and
PrintBridge restarted after enabling? Using the current IP shown in
Settings (it changes if the computer joins another network)?

**Autostart does not stick**
Update to the latest release (a packaging permission bug was fixed in
v0.1.3), then toggle **Start automatically when I log in** off and on.

**Wrong pages printed**
Tick exact pages in the preview, or type a range like `2` or `1-3,5`.
PrintBridge guarantees only selected pages are sent — for printers that
cannot apply ranges themselves, it renders only the selected pages
locally.

## 9. How it works

```
Any device browser
        │  (your home Wi-Fi, optional PIN)
        ▼
PrintBridge on Linux ── mDNS discovery ──► finds printers
        │  IPP (PDF / URF / PWG raster / JPEG) or CUPS queue
        ▼
Wi-Fi printer
```

- Single static Go binary (~8 MB), ~12 MB RAM idle, interface embedded.
- IPP 1.1 client and mDNS/DNS-SD browser written from scratch
  (standard library only for the core).
- URF (Apple Raster) and PWG Raster encoders for raster-only printers.
- Format ladder per printer: PDF direct → URF/PWG rendered locally →
  JPEG → CUPS driver queue → clear plain-English error.
- Settings are gated on capabilities the printer actually reports.

## 10. Roadmap

- Scanning via eSCL/AirScan (where the printer exposes it)
- Booklet / poster imposition
- Windows/macOS builds if people ask

Real-printer reports drive priority: open an issue with your model, what
worked, what did not, and the exact error message.

## 11. Changelog

See [CHANGELOG.md](CHANGELOG.md).

Built by [Surya Alluri](https://github.com/surya-alluri), vibe-coded with
Muse. Sibling project:
[Homecoming](https://github.com/surya-alluri/Homecoming) — privacy-first
arrival detection for Home Assistant.
