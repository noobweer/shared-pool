---
version: alpha
name: Shared Pool
description: Design system and UI craft rules for Shared Pool — quiet neutral surfaces, hairline elevation, Onest + JetBrains Mono typography, Solar icons, and interruptible motion.
colors:
  bg-canvas: "#fafafa"
  bg-surface: "#ffffff"
  bg-subtle: "#f4f4f5"
  bg-hover: "#ececee"
  border-hair: "#e5e5e8"
  border-strong: "#d1d1d6"
  fg-primary: "#18181a"
  fg-secondary: "#52525b"
  fg-muted: "#8e8e98"
  accent: "#18181a"
  accent-foreground: "#ffffff"
  accent-blue: "#0078d6"
  danger: "#dc2626"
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
    fontSize: 13px
    lineHeight: 19px
    fontWeight: 450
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
  drawer-w: 400px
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
| `--bg-canvas` | `#FAFAFA` | `#101012` | App shell and infinite canvas background |
| `--bg-surface` | `#FFFFFF` | `#18181B` | Cards, floating pills, side drawer, modals |
| `--bg-elevated` | `#FFFFFF` | `#1F1F23` | Popovers, menus, command palette |
| `--bg-subtle` | `rgba(0,0,0,0.035)` | `rgba(255,255,255,0.045)` | Muted chips, hover wash, input wells |
| `--bg-hover` | `rgba(0,0,0,0.06)` | `rgba(255,255,255,0.08)` | Hover state on interactive controls |
| `--border-hair` | `rgba(0,0,0,0.09)` | `rgba(255,255,255,0.09)` | Primary 1px hairline border |
| `--border-strong` | `rgba(0,0,0,0.17)` | `rgba(255,255,255,0.18)` | Active inputs, selected frames, keycaps |
| `--fg-primary` | `#18181A` | `#F4F4F6` | Primary labels, card titles, active icons |
| `--fg-secondary` | `#52525B` | `#A1A1AA` | Domains, timestamps, secondary metadata |
| `--fg-muted` | `#8E8E98` | `#6E6E78` | Placeholders, empty hints, subtle dividers |
| `--accent` | `#18181A` | `#F4F4F6` | Primary solid buttons, active segmented pill |
| `--accent-fg` | `#FFFFFF` | `#101012` | Text/icons inside primary solid buttons |
| `--focus-ring` | `#0078D6` | `#4DA3FF` | Keyboard `:focus-visible` outline (3:1+ contrast) |
| `--danger` | `#DC2626` | `#F87171` | Destructive actions only |

## Typography

- Use `Onest Variable` for all UI copy (supports native Latin and Cyrillic for personal Russian notes) and `JetBrains Mono Variable` for short reference tags (`pool:k7m2p9`), keyboard keycaps, zoom ratios, and domains.
- Apply `tabular-nums` to all item counters, shortcut badges, dimensions, and zoom readouts.
- Apply `text-balance` to headings and `text-pretty` to summaries/notes; use `truncate` / `line-clamp-2` in dense cards.

## Layout

- Use `h-dvh` rather than `h-screen` and respect `env(safe-area-inset-*)` on mobile bottom sheets and floating bars.
- Floating top chrome height is `40px` (`--spacing-chrome`), grouping Space selector, `Canvas | List` view toggle, quick search trigger (`Cmd+K`), and quick add (`+`) cleanly without permanent clutter.
- Fixed z-index scale only: `z-base (0)`, `z-chrome (20)`, `z-drawer (30)`, `z-modal (40)`, `z-popover (50)`, `z-toast (60)`.

## Elevation & Depth

- Prefer 1px hairline rings plus soft ambient drop shadows over heavy card borders:
  - Card / pill: `0 0 0 1px var(--border-hair), 0 2px 6px -2px rgba(0,0,0,0.05), 0 1px 1px rgba(0,0,0,0.04)`
  - Overlay / drawer: `0 0 0 1px var(--border-hair), 0 16px 40px -12px rgba(0,0,0,0.16)`
  - Tactile pill highlight: `inset 0 1px 0 rgba(255,255,255,0.14)` on solid active pills.
- On the infinite canvas, compensate stroke widths by inverse zoom (`calc(1px * var(--inv-zoom, 1))`).

## Shapes

- Apply `corner-shape: squircle` as a progressive enhancement on cards and pills.
- Maintain nested corner concentricity (`inner radius = outer radius - padding`).

## Components

- **Icons:** Solar Icons (`unplugin-icons` + `@iconify-json/solar`) — `linear` at rest, `bold-duotone` when active/selected. Every icon-only button MUST have an `aria-label` and tooltip.
- **Card Controls:** Reveal quiet icon-only controls (`Copy tag`, `Open source`) on `:hover`, `:focus-within`, and always on `@media (hover: none)` touch devices. Never render verbose text labels like "Copy for AI" on cards.
- **Copy Action:** Copies compact `pool:<short_id>` (or `pool:sec_<short_id>`) with an instant `Copy → Check` icon swap and a subtle `vue-sonner` toast.
- **Item Inspector:** Desktop opens a right-aligned `400px` side drawer (`reka-ui`); mobile (`< 768px`) opens a swipeable bottom sheet (`vaul-vue`).
- **Media Viewer:** Clicking an image opens a zoomable fullscreen lightbox; clicking a YouTube or web link opens externally in a new tab (or native app on Android).

## Do's and Don'ts

- **Do** add tactile `:active { transform: scale(0.97) }` (`transition: transform 160ms var(--ease-out)`) to pressable controls.
- **Do** animate only compositor properties (`transform`, `opacity`) and respect `prefers-reduced-motion`.
- **Do** skip opening/closing animations on high-frequency keyboard actions (`Cmd+K` command palette).
- **Do** start overlay entrances from `scale(0.95); opacity: 0`, never `scale(0)`.
- **Don't** use `transition: all` or `ease-in` on UI transitions.
- **Don't** gate hover transforms without `@media (hover: hover) and (pointer: fine)`.
- **Don't** block native paste anywhere in the app (`Ctrl+V` anywhere outside inputs triggers Quick Add).
