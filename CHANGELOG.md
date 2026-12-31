# Changelog

## v0.3.2 — print odd, then even without reselecting

- File stays loaded after printing: flip the paper, pick Even only, print again — no reselecting the file
- Privacy: temporary copy and print history auto-delete after 1 hour; nothing stored permanently, no history on disk
- Bold mode sends one PDF to CUPS instead of many large JPEGs, fixing queue wedges

## v0.3.1 — fresh light interface

- Calm light colours (soft mint / bright blue), no orange, flat and plain.
- Clear 1-2-3 steps: choose a file, check pages, tap Print.
- No function changes: same printing, exact pages, bold text on paper, files never stored.

## v0.3.0 — privacy: files are never stored

- **Removed the keep/retain uploaded files option completely** — code, UI,
  settings API and docs. There is no way to store a printed file in
  PrintBridge
- Temporary upload and preview copies are always deleted immediately
  after the job is sent; abandoned uploads delete after 10 minutes
- Print queue is live and memory-only: no print history (or filenames)
  is written to disk, and upgrading erases legacy history/retention
  fields from the config file
- New GitHub banners/images in the new website look (light paper, ink,
  orange), Made by Surya Alluri

## v0.2.2 — bold text on paper, devices wording

- **Bold text on paper**: tick it in print settings and the printed text
  itself comes out thicker and easier to read (PDFs, documents, photos;
  IPP and CUPS printers; exact pages still honoured). This replaces the
  earlier interface bold toggle, which was removed
- Wording: "devices" everywhere instead of naming specific device types
- Work is now shipped as multiple small, logical commits


## v0.2.1 — professional website + UI polish

- Website redesigned: animated backdrop, live exact-pages demo,
  scroll-reveal sections, feature marquee, honest comparison table
- App UI polish: hover/press motion, print-button emphasis, toast
  animation — all respecting prefers-reduced-motion
- Documentation examples and tests use generic addresses only

## v0.2.0 — flawless pass + full documentation

- LPD-only printers (e.g. Canon LBP6030w) are now discovered and shown
  with step-by-step driver guidance instead of "no printers found"
- Virtual printers (Boomaga/PDF) hidden by default, toggle to show
- Settings → Check my setup: one-tap plain-English diagnostics
- Text size option (Normal/Large/Larger)
- Paste an image, drag a file anywhere, Ctrl+P to print
- Last-used print settings are remembered
- Full documentation: DOCUMENTATION.md complete guide, README and
  website refreshed
- Audit fixes: duplicate paste handler, page selection reset after
  printing, page-range clamping, API never returns null lists,
  virtual queues never become the default printer


## v0.1.3 — autostart fix

- Fixed .deb file permissions: the systemd user service, desktop entry,
  and icon are now world-readable (0644), so "Start automatically when
  I log in" actually enables — previously systemd could not see the
  service file on some systems

## v0.1.2 — readability option

- Interface readability toggle (later replaced by bold text on paper
  in v0.2.2)

## v0.1.1 — preview + exact pages

- Page-by-page preview: every page as a thumbnail, tap to preview large
- Tap pages to print only those pages; All / Odd only / Even only shortcuts
  (odd+even = manual duplex on single-sided printers)
- Fixed exact page selection: CUPS options are now sent separately, so
  "print page 2" prints page 2 only — previously CUPS could drop the range
- Duplex options now follow the printer: disabled with flip guidance on
  single-sided printers (e.g. Canon LBP6030w), enabled on duplex models
- IPP printers that cannot apply page ranges get only the selected pages
  rendered locally — extra pages never print

## v0.1.0 — first release

- Graphical setup wizard (no terminal): find printer, test page, device access
- Print PDFs, photos (JPG/PNG/GIF/WEBP/BMP/TIFF), text, and Office files via LibreOffice
- Full settings: copies, collate, page ranges, colour/B&W, duplex, paper size/type,
  quality, orientation, scaling, pages-per-sheet, reverse order, rotation
- Printer discovery via mDNS (IPP/IPPS), CUPS queues, network scan, add-by-IP
- Format ladder: PDF direct, URF/PWG raster rendered locally, JPEG, CUPS
- Queue/history with cancel, ink levels when reported, presets
- Optional home-Wi-Fi access with PIN for printing from other devices
- ~12 MB RAM, 8 MB single binary, no ads, no cloud, no account
- Orange project website on GitHub Pages
