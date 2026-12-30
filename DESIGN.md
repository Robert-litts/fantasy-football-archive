---
name: Dem Boys Fantasy Football Archive
description: Pure Enamel Dark — high-contrast architectural sports record book with porcelain black signboards, steel ground, and condensed tabular numerals.
colors:
  steel-ground: "#17181c"
  porcelain-enamel: "#000000"
  surface-menu: "#1d1f24"
  surface-hover: "#22242a"
  surface-well: "#111216"
  ink-primary: "#ffffff"
  ink-body: "#d8dae0"
  ink-muted: "#b4b6be"
  ink-subtle: "#8e929c"
  rule-hairline: "rgba(255, 255, 255, 0.16)"
  rule-strong: "rgba(255, 255, 255, 0.44)"
  sign-border: "rgba(255, 255, 255, 0.22)"
  signal-gold: "#fccc0a"
  era-espn: "#d32620"
  era-sleeper: "#0077c8"
  status-positive: "#86efac"
  status-negative: "#fca5a5"
  status-demo-bg: "#232014"
  status-demo-ink: "#f6e7a6"
typography:
  display-score:
    fontFamily: "Barlow Condensed, Archivo, ui-sans-serif, system-ui, sans-serif"
    fontSize: "2.125rem"
    fontWeight: 800
    lineHeight: 0.95
    letterSpacing: "0em"
    fontFeature: "\"tnum\" 1"
  display-year:
    fontFamily: "Barlow Condensed, Archivo, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.75rem"
    fontWeight: 800
    lineHeight: 0.9
    letterSpacing: "0em"
    fontFeature: "\"tnum\" 1"
  sign-title:
    fontFamily: "Archivo, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "2.25rem"
    fontWeight: 800
    lineHeight: 1.08
    letterSpacing: "-0.028em"
  section-heading:
    fontFamily: "Archivo, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "1rem"
    fontWeight: 800
    lineHeight: 1.25
    letterSpacing: "-0.015em"
  body:
    fontFamily: "Archivo, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.5
    letterSpacing: "0em"
  body-compact:
    fontFamily: "Archivo, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "0.84375rem"
    fontWeight: 400
    lineHeight: 1.48
    letterSpacing: "0em"
  label:
    fontFamily: "Archivo, ui-sans-serif, system-ui, -apple-system, sans-serif"
    fontSize: "0.71875rem"
    fontWeight: 700
    lineHeight: 1.2
    letterSpacing: "0.06em"
rounded:
  tag: "3px"
  control: "4px"
  sign: "5px"
  panel: "6px"
  pill: "9999px"
spacing:
  xs: "4px"
  sm: "8px"
  md: "16px"
  lg: "22px"
  xl: "28px"
components:
  enamel-sign:
    backgroundColor: "{colors.porcelain-enamel}"
    textColor: "{colors.ink-primary}"
    rounded: "{rounded.sign}"
    padding: "18px 22px 14px"
  button-primary:
    backgroundColor: "{colors.ink-primary}"
    textColor: "{colors.porcelain-enamel}"
    rounded: "{rounded.sign}"
    padding: "0 16px"
    height: "40px"
  button-primary-hover:
    backgroundColor: "{colors.signal-gold}"
    textColor: "{colors.porcelain-enamel}"
  button-secondary:
    backgroundColor: "transparent"
    textColor: "{colors.ink-primary}"
    rounded: "{rounded.sign}"
    padding: "0 12px"
    height: "36px"
  button-secondary-hover:
    backgroundColor: "{colors.surface-hover}"
    textColor: "{colors.ink-primary}"
  input-field:
    backgroundColor: "{colors.surface-well}"
    textColor: "{colors.ink-primary}"
    rounded: "{rounded.sign}"
    padding: "0 12px"
    height: "40px"
  tab-underline:
    backgroundColor: "transparent"
    textColor: "{colors.ink-muted}"
    padding: "10px 2px"
    height: "44px"
  tab-underline-active:
    backgroundColor: "transparent"
    textColor: "{colors.ink-primary}"
    padding: "10px 2px"
    height: "44px"
  tag-neutral:
    backgroundColor: "transparent"
    textColor: "{colors.ink-body}"
    rounded: "{rounded.tag}"
    padding: "3px 7px"
  badge-monogram:
    backgroundColor: "{colors.signal-gold}"
    textColor: "{colors.porcelain-enamel}"
    rounded: "{rounded.pill}"
    size: "28px"
---

# Design System: Dem Boys Fantasy Football Archive

## Overview

**Creative North Star: "Pure Enamel Dark — The Subway Station Record Book"**

Dem Boys Fantasy Football Archive borrows the quiet authority of New York City porcelain enamel transit signage paired with an open, flat sports record book. Every page sits on a matte architectural steel ground where a single mounted jet-black signboard anchors the route's title, era context, and primary controls, while standings, box scores, draft boards, records, and league rules unfold cleanly below using crisp horizontal hairlines instead of nested card boxes.

The palette rejects dark-mode SaaS clichés: no glowing neon borders, no blue-tinted gradient slabs, no frosted glass, and no decorative status pills announcing healthy plumbing. Visual personality comes from stark porcelain-on-steel contrast, disciplined Long Island and NYC transit accents limited to real meaning (ESPN red, Sleeper blue, championship gold), and tight condensed display numerals built for fast scanning on phones during drafts and NFL Sundays.

**Key Characteristics:**
- Matte steel ground (`#17181c`) supporting flat mounted porcelain black signboards (`#000000`) capped by a crisp 2px rule.
- Flat hairline-divided tables, box scores, and ledgers instead of nested rounded card containers.
- Self-hosted `Archivo` (`400–800`) for readable UI prose paired with `Barlow Condensed` (`700`, `800`) strictly for tabular numerals, years, scores, and KPIs.
- Semantic-only color accents: Signal Gold (`#fccc0a`), ESPN Red (`#d32620`), and Sleeper Blue (`#0077c8`).
- Strict zero-inline-style CSP hygiene, resting underlines on interactive links, and 44px touch targets on mobile and coarse pointers.

## Colors

A restrained architectural dark palette built around two neutral planes and three strictly semantic transit signals.

### Neutral
- **Steel Ground** (`#17181c`): Full-viewport page ground, header, footer, and open ledger backdrop.
- **Porcelain Enamel** (`#000000`): Mounted hero signboards, expanded roster/lineup panels, draft pick cards, bracket cards, and callout sheets.
- **Surface Menu** (`#1d1f24`): Floating menus, mobile navigation drawer, and informational notices.
- **Surface Hover** (`#22242a`): Interactive hover tint across table rows, leaderboard rows, and secondary buttons.
- **Surface Well** (`#111216`): Recessed control background for selects, search fields, passcode input, and inline code spans.
- **Ink Primary** (`#ffffff`): Headlines, active navigation states, primary button fill, section divider underlines, and top signboard rule.
- **Ink Body** (`#d8dae0`): Primary table cells, descriptions, and long-form rules prose.
- **Ink Muted** (`#b4b6be`): Secondary labels, table headers, colophon metadata, inactive navigation links, and scroll cues (8.3:1 on Steel Ground).
- **Ink Subtle** (`#8e929c`): Placeholders, empty slots, and quiet punctuation (5.6:1 on Steel Ground, 6.7:1 on Porcelain Enamel).
- **Rule Hairline** (`rgba(255, 255, 255, 0.16)`): Horizontal row separators and subtle panel borders.
- **Rule Strong** (`rgba(255, 255, 255, 0.44)`): Control borders, resting link underlines, and floating menu outlines.
- **Sign Border** (`rgba(255, 255, 255, 0.22)`): Perimeter framing on mounted porcelain signboards.

### Primary & Semantic Signals
- **Signal Gold** (`#fccc0a`): Brand monogram badge (`DB`), selected timeline year, active underline tab bar, HTMX top progress rule, champion callouts, and 2024 rules lore top rule.
- **ESPN Red** (`#d32620`): ESPN era track and dot (`2013–2021`), HTTP error signboard top rule.
- **Sleeper Blue** (`#0077c8`): Sleeper era track and dot (`2022–present`), subtle Sleeper tags.
- **Status Positive** (`#86efac`): Positive scoring diffs, succeeded sync tags, and active healthy indicator text.
- **Status Negative** (`#fca5a5`): Negative scoring values, Toilet Bowl advancement tags, failed sync runs, and error notices.
- **Demo Mode Banner** (`#232014` ground / `#f6e7a6` ink): Top strip reserved strictly for `DEMO_MODE=true`.

### Named Rules
**The Porcelain & Steel Rule.** Page content sits directly on Steel Ground (`#17181c`) with open hairline rules; Porcelain Enamel (`#000000`) is reserved for mounted hero signboards, focused inspection panels, and individual draft or bracket cards—never nested three layers deep.

**The Signal Discipline Rule.** Signal Gold (`#fccc0a`), ESPN Red (`#d32620`), and Sleeper Blue (`#0077c8`) denote meaning only (active selection, championship, platform era, or error state) and never decorate idle headers, glowing borders, or healthy plumbing pills.

## Typography

**Display & Numeral Font:** `Barlow Condensed` (`700`, `800`), self-hosted WOFF2 with `font-variant-numeric: tabular-nums`.
**Body & Interface Font:** `Archivo` (`400–800` variable), self-hosted WOFF2 with zero third-party font network calls.

### Hierarchy
- **Display Score** (`800`, `2.125rem` / `34px`, line-height `0.95`, `tabular-nums`): Winning championship and primary headline scores.
- **Display Year** (`800`, `1.75rem` / `28px`, line-height `0.9`, `tabular-nums`): Prominent season years, KPI strip metrics, and runner-up/superlative numbers.
- **Sign Title** (`800`, `clamp(1.6rem, 3vw, 2.25rem)`, line-height `1.08`, tracking `-0.028em`): Route `<h1>` heading inside `.enamel-sign` matching the navigation label.
- **Section Heading** (`800`, `1rem` / `16px`, line-height `1.25`, tracking `-0.015em`): Hairline-underlined section headers across interior pages (`0.8125rem`–`0.875rem` compact headers on Home).
- **Body** (`400`, `0.875rem` / `14px`, line-height `1.5`, measure `65–68ch`): Long-form rules prose, descriptions, and mobile table text.
- **Body Compact** (`400`, `0.84375rem` / `13.5px`, line-height `1.48`): Dense desktop tables, sign descriptions, buttons, and inputs.
- **Label** (`700`, `0.71875rem` / `11.5px`, line-height `1.2`, tracking `0.06em`, uppercase): Table column headers, form labels, and compact tags. Minimum readable UI tag floor is `11px`.

### Named Rules
**The Condensed Numeral Rule.** Use `Barlow Condensed` strictly for numbers—scores, years, KPI totals, and pick numbers—never for multi-word prose headings or sentences.

## Layout

- **Shared Page Container:** `.page-wrap` caps width at `70rem` (`1120px`), centered horizontally, with desktop padding `20px 18px 26px` and mobile (`<=767px`) padding `14px 12px 22px`.
- **Header & Footer Rhythm:** Both align to the same `70rem` container width on Steel Ground (`#17181c`), separated by a single `1px solid rgba(255, 255, 255, 0.16)` hairline.
- **Breakpoints:**
  - `<=767px` (Mobile): Collapses desktop nav to Menu drawer, stacks `.sign-head`, stacks `.standings-row` ledger rows, keeps key actions (`Roster`, `Lineups`) visible without horizontal panning, enforces `44px` minimum touch targets.
  - `<=900px` (Compact Tablet/Mobile Timeline): Shows `<select>` season jump, swipe hint, and `44px` stepper controls.
  - `>=768px` (Desktop/Tablet): Full primary nav (`Seasons`, `Drafts`, `Matchups`, `Records`, `More` menu), 2-column Record-Book spread (`1.5fr / 1fr`), paired scoring tables (`28px` gutter).
- **Horizontal Scroll Discipline:** Wide boards, matrices, tab strips, and diagnostic tables wrap inside `.hscroll-wrap` with edge-fade gradients matching `--fade-bg` (`#17181c` or `#000000`), inner padding inset (`2px 4px 6px`), and a subtle swipe cue only when scrollable.
- **Section Spacing:** Keep `24px` between major sections (`14px`–`20px` on mobile) and generous top padding above underlined headings so content groups read without nested boxes.

## Elevation & Depth

Depth is expressed strictly through plane contrast and a single soft mount shadow on Porcelain Enamel signboards and floating menus—never colored halos, inset glows, or stacked card shadows.

**Shadow Vocabulary:**
- **Mounted Signboard (`0 12px 28px rgba(0, 0, 0, 0.55)`):** Grounded offset drop shadow behind `.enamel-sign`, anchoring the black porcelain plaque onto Steel Ground.
- **Floating Menu (`0 12px 28px rgba(0, 0, 0, 0.45)`):** Used on the desktop `More` popover.
- **Mobile Drawer (`0 18px 40px rgba(0, 0, 0, 0.55)`):** Used on the mobile navigation drawer.
- **Flat Hairlines (`none`):** Tables, box scores, superlative indexes, tabs, callouts, and inline notices carry zero shadows.

### Named Rules
**The Single Mounted Plane Rule.** Use soft offset shadows exclusively for mounted `.enamel-sign` boards and floating navigation overlays; every ledger, row, button, tag, and tab stays completely flat.

## Shapes

Architectural, tight radii echoing die-cut enamel street signs and printed record sheets.
- **Tags & Inline Code (`3px`):** Crisp compact corners for position tags, `Champion`/`Runner-Up` labels, and `<code>` tokens.
- **Focus & Micro-Controls (`4px`):** Focus rings, small buttons, and nav dropdown items.
- **Signboards & Controls (`5px`):** `.enamel-sign`, `.enamel-btn`, `.enamel-input`, `.enamel-select`, `.enamel-notice`, `.expand-panel`, `.draft-pick-card`, `.bracket-card`.
- **Popovers & Drawers (`6px`–`8px`):** Desktop `More` panel (`6px`) and mobile drawer (`8px`).
- **Circles (`9999px`):** Exclusively for the `DB` monogram badge (`28px`), `9px` era dots, and timeline stop nodes.
- **No Side-Stripe Cards:** Never decorate rounded boxes with a thick `border-left` accent bar; use a full `1px` perimeter rule and an optional `2px` top rule (`.sign-top-rule`).

## Components

### Enamel Signboard (`.enamel-sign`)
The primary route anchor housing the `<h1>`, crisp one-line summary, right-aligned colophon, and optional flat `.sign-toolbar`.
- Porcelain Enamel (`#000000`) fill, `1px solid rgba(255, 255, 255, 0.22)` border, `5px` radius, `2px` white top rule (Gold for focused player detail, ESPN Red for error pages), `0 12px 28px rgba(0, 0, 0, 0.55)` shadow.
- Padding: `18px 22px 14px` desktop, `16px 16px 13px` mobile.

### Primary & Secondary Buttons (`.enamel-btn-primary`, `.enamel-btn`)
Direct, flat action controls with crisp high-contrast inversion.
- Primary: `#ffffff` fill, `#000000` text, `5px` radius, `40px` height (`44px` mobile/coarse). Hover swaps cleanly to Signal Gold (`#fccc0a`) fill with `#000000` text.
- Secondary / Filter Pill: transparent fill, `1px solid rgba(255, 255, 255, 0.44)` border, `#ffffff` text, `36px` desktop (`44px` mobile/coarse). Hover fills Surface Hover (`#22242a`) with `#ffffff` border. Active toggle (`aria-pressed="true"`) inverts to `#ffffff` fill / `#000000` text.

### Form Inputs & Selects (`.enamel-input`, `.enamel-select`)
Recessed high-contrast wells for passcode, live search, and season jumping.
- Surface Well (`#111216`) fill, `1px solid rgba(255, 255, 255, 0.44)` border, `5px` radius, `40px` min-height (`44px` mobile/coarse), `#8e929c` placeholder (5.6:1+ contrast).
- Focus-visible applies a crisp `2px solid #ffffff` outline with `2px` offset globally.

### Underline Tab Strip (`.underline-tabs`, `.underline-tab`)
Single-row horizontally scrollable navigation for Records sections and Matchups weeks.
- Never wraps into detached multi-row folder tabs. Active state is driven purely by CSS `[aria-selected="true"]` with `#ffffff` bold text and a `2px` Signal Gold (`#fccc0a`) bottom bar overlapping the `1px` container rule.

### Box-Score Ledger Row & Hairline Table (`.ledger-table`, `.matchup-card`)
Compact sports record layout replacing wide duplicate-column grids.
- Column headers sit above a `2px solid #ffffff` rule (`11.5px` uppercase `#b4b6be`); body rows separate by `1px solid rgba(255, 255, 255, 0.16)` with Surface Hover (`#22242a`) row feedback.
- Numeric columns right-align with `tabular-nums`. All owner, team, and player links keep a resting underline (`text-decoration-color: rgba(255, 255, 255, 0.44)`).

### Scoped Season Cross-Links (`.scoped-links`, `.scoped-link`)
Consistent season jump bar (`Teams · Matchups · Draft · Bracket`) shared across Home, Seasons, Drafts, Matchups, Teams, and Owner Profile.
- Underlined text links separated by middots (`·`), zero boxed pills, `44px` minimum tap height on mobile.

### HTMX Progress Bar (`.htmx-progress`) & Inline Error Notice (`.enamel-notice`)
Immediate feedback during partial swaps and graceful failure recovery without blocking overlays.
- Fixed `2px` Signal Gold top-edge progress bar during active requests paired with `aria-busy="true"` dimming (`opacity: 0.62`).
- Request/send errors render a flat `.enamel-notice.is-error` (`role="alert"`) naming the status and offering a Retry button.

## Do's and Don'ts

### Do:
- **Do** wrap every route (including Login via `.auth-shell` and Error via `.page-wrap`) on Steel Ground (`#17181c`) using `Archivo` and the `70rem` container width.
- **Do** use `Barlow Condensed` (`tabular-nums`) for scores, years, KPIs, and pick numbers, and right-align numeric table columns.
- **Do** wrap wide tables, draft boards, brackets, and tab strips in `.hscroll-wrap` with `--fade-bg` matched to its surface (`#17181c` or `#000000`).
- **Do** keep resting underlines (`text-decoration-color: rgba(255, 255, 255, 0.44)`) on clickable owner, team, and player links and enforce `min-height: 44px` on mobile/coarse controls.
- **Do** drive tab and toggle states via `aria-selected` / `aria-pressed` CSS selectors instead of toggling Tailwind utility strings in JavaScript.
- **Do** keep all templates free of inline `<script>`, `on*=`, `<style>`, and `style=""` attributes to honor `script-src 'self'`.

### Don't:
- **Don't** nest rounded cards inside rounded cards or wrap tables in `bg-gray-900` gradient slabs that seam against `#17181c`.
- **Don't** add wide-tracked eyebrows or kickers above headings (`ARCHIVE VIEW`, `SEASON DETAIL`, `HISTORICAL STATS`).
- **Don't** add boilerplate healthy-state status pills (`Sleeper archive connected`, `ESPN 2013-2021`) above actual archive data; surface Sleeper notices only when degraded.
- **Don't** use glowing neon borders, box-shadow halos, drop-shadow trophies, or one-sided `border-left` accent bars on rounded boxes.
- **Don't** drop muted ink, placeholders, or empty-slot dashes below `#8e929c` (`5.6:1` on Steel Ground).
- **Don't** emit full host filesystem paths or unscrollable `overflow-hidden` tables on Diagnostics, or add any `<form>`/`<button>` inside `<main id="app-main">` on `/app/diagnostics/sleeper`.
