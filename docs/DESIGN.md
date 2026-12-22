---
version: alpha
name: Shared Pool
description: Design system and UI craft rules for Shared Pool — quiet tonal neutral surfaces, Onest + JetBrains Mono typography, Solar icons, and interruptible motion.
colors:
  bg-canvas: "#f8f8f9"
  bg-surface: "#ffffff"
  bg-elevated: "#ffffff"
  bg-subtle: "rgba(0, 0, 0, 0.042)"
  bg-hover: "rgba(0, 0, 0, 0.072)"
  bg-active-pill: "#18181b"
  border-hair: "rgba(0, 0, 0, 0.075)"
  border-strong: "rgba(0, 0, 0, 0.15)"
  fg-primary: "#141416"
  fg-secondary: "#52525b"
  fg-muted: "#64646d"
  fg-inverse: "#ffffff"
  focus-ring: "#0070cc"
  brand-mark: "#292524"
  accent-tint: "rgba(0, 112, 204, 0.09)"
  danger: "#dc2626"
  danger-tint: "rgba(220, 38, 38, 0.1)"
typography:
  sans:
    fontFamily: Onest Variable
  mono:
    fontFamily: JetBrains Mono Variable
  micro:
    fontFamily: Onest Variable
    fontSize: 11px
    lineHeight: 14px
    fontWeight: 500
  small:
    fontFamily: Onest Variable
    fontSize: 12px
    lineHeight: 16px
    fontWeight: 450
  body:
    fontFamily: Onest Variable
    fontSize: 14px
    lineHeight: 21px
    fontWeight: 400
  heading:
    fontFamily: Onest Variable
    fontSize: 15px
    lineHeight: 21px
    fontWeight: 550
  title:
    fontFamily: Onest Variable
    fontSize: 20px
    lineHeight: 26px
    fontWeight: 600
rounded:
  xs: 4px
  sm: 6px
  md: 8px
  lg: 12px
  xl: 16px
  pill: 9999px
spacing:
  chrome: 40px
  card-gap: 12px
  drawer-w: 420px
---

## Overview

Shared Pool is a personal visual reference vault with a dual Canvas and List workspace. Its visual language stays intentionally neutral and low-chrome so user-saved Pinterest pins, UI screenshots, and thumbnails remain the primary visual signal.

## Colors

- Surfaces remain neutral across both themes; avoid saturated decorative fills or gradients on cards and backgrounds.
- Reserve semantic accent colors strictly for focus indicators, active selection rings, and destructive confirmations (`AlertDialog`).
- Always declare `color-scheme: light dark` on `:root` and drive semantic tokens via CSS `light-dark()` synced with `<meta name="color-scheme">` so native scrollbars and inputs match without FOUC.

## Themes

| Semantic Token | Light Value | Dark Value | Usage |
| :--- | :--- | :--- | :--- |
| `--bg-canvas` | `#f8f8f9` | `#0e0e10` | App shell and infinite canvas background |
| `--bg-surface` | `#ffffff` | `#17171a` | Cards, floating pills, side drawer, modals |
| `--bg-elevated` | `#ffffff` | `#1d1d21` | Popovers, menus, command palette |
| `--bg-subtle` | `rgba(0,0,0,0.042)` | `rgba(255,255,255,0.06)` | Muted chips, hover wash, input wells |
| `--bg-hover` | `rgba(0,0,0,0.072)` | `rgba(255,255,255,0.1)` | Hover state on interactive controls |
| `--bg-active-pill` | `#18181b` | `#f4f4f6` | Primary solid buttons, active segmented pill |
| `--border-hair` | `rgba(0,0,0,0.075)` | `rgba(255,255,255,0.08)` | Subtle hairline ring on floating overlays |
| `--border-strong` | `rgba(0,0,0,0.15)` | `rgba(255,255,255,0.16)` | Active inputs, selected frames, keycaps |
| `--fg-primary` | `#141416` | `#f4f4f6` | Primary labels, card titles, active icons |
| `--fg-secondary` | `#52525b` | `#a8a8b3` | Domains, timestamps, secondary metadata |
| `--fg-muted` | `#64646d` | `#8d8d98` | Placeholders, empty hints, subtle dividers |
| `--fg-inverse` | `#ffffff` | `#101012` | Text/icons inside primary solid buttons |
| `--focus-ring` | `#0070cc` | `#58a6ff` | Keyboard `:focus-visible` outline (3:1+ contrast) |
| `--brand-mark` | `#292524` | `#d6d3d1` | Monochrome brand emblem |
| `--accent-tint` | `rgba(0,112,204,0.09)` | `rgba(88,166,255,0.15)` | Subtle accent wash |
| `--danger` | `#dc2626` | `#f87171` | Destructive text/icons only |
| `--danger-solid` | `#dc2626` | `#dc2626` | Destructive confirmation buttons |
| `--danger-tint` | `rgba(220,38,38,0.1)` | `rgba(248,113,113,0.16)` | Destructive hover wash |

## Typography

- Use `Onest Variable` for all UI copy (supports native Latin and Cyrillic for personal Russian notes) and `JetBrains Mono Variable` for short reference tags (`pool:k7m2p9`), keyboard keycaps, zoom ratios, and domains.
- Apply `tabular-nums` to all item counters, shortcut badges, dimensions, and zoom readouts.
- Apply `text-balance` to headings and `text-pretty` to summaries/notes; use `truncate` / `line-clamp-2` in dense cards.

## Layout

- Use `h-dvh` rather than `h-screen` and respect `env(safe-area-inset-*)` on mobile bottom sheets and floating bars.
- Floating top chrome height is `40px` (`--spacing-chrome`), grouping Space selector, `Canvas | List` view toggle, quick search trigger (`Cmd+K`), and quick add (`+`) cleanly without permanent clutter.
- Fixed z-index scale only: `z-base (0)`, `z-chrome (20)`, `z-drawer (30)`, `z-modal (40)`, `z-popover (50)`, `z-toast (60)`, `z-lightbox (70)`.

## Elevation & Depth

- Borderless tonal cards with soft ambient elevation; hairline ring reserved for floating pills and overlays (matches `apps/web/src/styles/main.css`):
  - `--shadow-card`: `0 1px 2px light-dark(rgba(0,0,0,0.045), rgba(0,0,0,0.32)), 0 4px 12px -4px light-dark(rgba(0,0,0,0.05), rgba(0,0,0,0.28))`
  - `--shadow-pill`: `0 0 0 1px var(--border-hair), 0 6px 20px -6px light-dark(rgba(0,0,0,0.08), rgba(0,0,0,0.5)), 0 1px 2px light-dark(rgba(0,0,0,0.04), rgba(0,0,0,0.3))`
  - `--shadow-overlay`: `0 0 0 1px var(--border-hair), 0 24px 56px -12px light-dark(rgba(0,0,0,0.18), rgba(0,0,0,0.72))`
  - `--shadow-specular`: `inset 0 1px 0 light-dark(rgba(255,255,255,0.18), rgba(255,255,255,0.12))`
- On the infinite canvas, compensate stroke widths by inverse zoom (`calc(1px * var(--inv-zoom, 1))`).

## Shapes

- Apply `corner-shape: squircle` as a progressive enhancement on cards and pills.
- Maintain nested corner concentricity (`inner radius = outer radius - padding`).

## Components

- **Icons:** Solar Icons (`unplugin-icons` + `@iconify-json/solar`) — `linear` at rest, `bold-duotone` when active/selected. Every icon-only button MUST have an `aria-label` and tooltip.
- **Card Controls:** Reveal quiet icon-only controls (`Copy tag`, `Open source`) on `:hover`, `:focus-within`, and always on `@media (hover: none)` touch devices. Never render verbose text labels like "Copy for AI" on cards.
- **Copy Action:** Copies compact `pool:<short_id>` (or `pool:sec_<short_id>`) with an instant `Copy → Check` icon swap and a subtle `vue-sonner` toast.
- **Item Inspector:** Desktop opens a right-aligned `420px` (`w-[420px]`) side drawer (`reka-ui`); mobile (`< 768px`) opens a swipeable bottom sheet (`vaul-vue`).
- **Media Viewer:** Clicking an image opens a zoomable fullscreen lightbox; clicking a YouTube or web link opens externally in a new tab (or native app on Android).

## Do's and Don'ts

- **Do** add tactile `:active { transform: scale(0.97) }` (`transition: transform 160ms var(--ease-out)`) to pressable controls.
- **Do** animate only compositor properties (`transform`, `opacity`) and respect `prefers-reduced-motion`.
- **Do** skip opening/closing animations on high-frequency keyboard actions (`Cmd+K` command palette).
- **Do** start overlay entrances from `scale(0.96); opacity: 0`, never `scale(0)`.
- **Don't** use `transition: all` or `ease-in` on UI transitions.
- **Don't** gate hover transforms without `@media (hover: hover) and (pointer: fine)`.
- **Don't** block native paste anywhere in the app (`Ctrl+V` anywhere outside inputs triggers Quick Add).
