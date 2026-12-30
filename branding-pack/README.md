# docyard Brand Guidelines & Production Assets

**Symbol:** Concept A — **Drydock D** (architectural D-shaped berth cradling a docked document core, `viewBox="0 0 256 256"`).  
**Palette:** **P1 — Harbor Teal & Signal Amber** (aligned with `crates/builder/src/config.rs` defaults).  
**Wordmark:** Outlined pure vector `<path>` glyphs from **Plus Jakarta Sans Bold** (SIL OFL 1.1) with optical kerning. Zero live `<text>`, gradients, filters, or embedded rasters appear in any SVG master.

## Directory Map

```text
branding-pack/
├── symbol/
│   ├── svg/            # color, color-dark, color-tile, mono-teal, black, white
│   └── png/            # 256, 512, 1024 px transparent PNGs (opaque tile)
├── lockup/
│   ├── svg/            # Horizontal symbol + outlined wordmark (all 6 variants)
│   └── png/            # 600, 1200, 2400 px wide PNGs
├── wordmark/
│   ├── svg/            # Standalone outlined "docyard" wordmark (5 variants)
│   └── png/            # 1200 px wide PNGs
├── favicon-pack/       # Adaptive favicon.svg, light/dark SVGs, multi-res favicon.ico,
│                       # 16/32/48 px PNGs, apple-touch-icon, 192/512/maskable-512,
│                       # site.webmanifest, head-snippet.html
├── app-icon/
│   ├── svg/            # Rounded-square app icons (dark, teal) + circle avatars (dark, light)
│   └── png/            # 512 & 1024 px app icons; 512 px circle avatars
├── social/             # 1280×640 GitHub Social Preview / Open Graph PNGs (dark & light)
├── preview/            # brand-sheet.png contact sheet + interactive presentation.html
└── README.md           # This guide
```

## Colour Palette

| Token | Role | HEX | RGB | CMYK (approx.) | Pantone (approx.) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Harbor Teal** | Light-mode hull, primary brand | `#0F766E` | `15, 118, 110` | `87, 0, 7, 54` | `PMS 7714 C` |
| **Signal Amber** | Light-mode core mark accent | `#D97706` | `217, 119, 6` | `0, 45, 97, 15` | `PMS 144 C` |
| **Signal Amber Text** | Light-mode small UI text accent (`≥4.5:1`) | `#B45309` | `180, 83, 9` | `0, 54, 95, 29` | `PMS 7578 C` |
| **Harbor Teal Dark** | Dark-mode hull (`#0D1117` / `#000000`) | `#2DD4BF` | `45, 212, 191` | `79, 0, 10, 17` | `PMS 326 C` |
| **Signal Amber Dark** | Dark-mode core | `#F59E0B` | `245, 158, 11` | `0, 36, 96, 4` | `PMS 137 C` |
| **Drydock Deep** | App icon / tile banner background | `#0B3B3A` | `11, 59, 58` | `81, 0, 2, 77` | `PMS 5463 C` |
| **Ink Slate** | Light-mode wordmark | `#0F172A` | `15, 23, 42` | `64, 45, 0, 84` | `Black 6 C` |
| **Paper White** | Dark-mode wordmark | `#F8FAFC` | `248, 250, 252` | `2, 1, 0, 1` | `—` |

*(Pantone and CMYK equivalents are approximations — verify against a physical swatch book before offset print.)*

## Usage Rules

- **Surface pairing:** Use `*-color.*` on white/warm off-white (`#FFFFFF`, `#FAF9F6`), `*-color-dark.*` on dark surfaces (`#0D1117`, `#000000`), and `*-color-tile.*` when placing the mark over busy photography or mixed backgrounds.
- **Single-colour fallback:** Use `mono-teal` on white, `black` for monochrome print, and `white` on saturated or dark photography.
- **Clear space:** Maintain at least `0.5×` the symbol height (`128` units on the `256` master grid) on all sides.
- **Minimum sizes:** Symbol `16 px` digital / `8 mm` print. Horizontal lockup `88 px` wide digital / `24 mm` print.
- **Optical note:** App icons, tiles, and circular avatars shift the symbol `+4` units horizontally inside `256×256` to balance the straight left spine against the curved bow.
- **Do not:** Stretch, skew, rotate, add drop shadows/glows/gradients, swap hull/core roles, or re-set the wordmark in an un-outlined system font.

## Favicon Installation

Copy the contents of `branding-pack/favicon-pack/` (excluding `head-snippet.html`) to your public web root and paste `head-snippet.html` inside `<head>`:

```html
<link rel="icon" href="/favicon.ico" sizes="48x48">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<link rel="manifest" href="/site.webmanifest">
<meta name="theme-color" content="#0F766E">
```

## GitHub Social Preview Upload

1. Open repository **Settings → General → Social preview**.
2. Click **Edit → Upload an image...**
3. Select `branding-pack/social/docyard-social-dark.png` (`1280×640`).
