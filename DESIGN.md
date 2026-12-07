---
name: Grove
description: Git worktrees without the setup friction.
colors:
  night-soil: "#0c0d0b"
  night-ink: "#e8e6df"
  night-ink-muted: "#b3b1a8"
  night-ink-faint: "#817f77"
  night-rule: "#26271f"
  night-rule-strong: "#3a3b32"
  night-panel: "#121310"
  night-terminal: "#0f100d"
  sprout-green: "#9be08f"
  night-warn: "#e8b65a"
  night-bad: "#e9786a"
  night-string: "#d9c98a"
  day-paper: "#f2efe6"
  day-ink: "#1b1c18"
  day-ink-muted: "#45463f"
  day-ink-faint: "#63625a"
  day-rule: "#d9d5c8"
  day-rule-strong: "#b9b5a6"
  day-panel: "#ebe7dc"
  day-terminal-bar: "#e4e0d4"
  sprout-green-deep: "#247033"
  day-warn: "#8c5513"
  day-bad: "#b23b2c"
  day-string: "#6b5a12"
typography:
  display:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "clamp(2.1rem, 4.4vw, 3.3rem)"
    fontWeight: 700
    lineHeight: 1.08
    letterSpacing: "-0.04em"
  headline:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "clamp(1.6rem, 3vw, 2.3rem)"
    fontWeight: 700
    lineHeight: 1.15
    letterSpacing: "-0.035em"
  title:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "1.02rem"
    fontWeight: 700
    letterSpacing: "-0.02em"
  title-lg:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "1.25rem"
    fontWeight: 700
    letterSpacing: "-0.02em"
  title-md:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "1.08rem"
    fontWeight: 700
    letterSpacing: "-0.02em"
  caption:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "0.9rem"
    fontWeight: 400
  label-tab:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "0.78rem"
    fontWeight: 400
  label-xs:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "0.7rem"
    fontWeight: 400
    letterSpacing: "0.1em"
  body:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.65
  body-lede:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "1.12rem"
    fontWeight: 400
    lineHeight: 1.65
  terminal:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "0.82rem"
    fontWeight: 400
    lineHeight: 1.75
  label:
    fontFamily: "JetBrains Mono, ui-monospace, Menlo, monospace"
    fontSize: "0.74rem"
    fontWeight: 400
    letterSpacing: "0.08em"
rounded:
  none: "0px"
  pill: "999px"
spacing:
  xs: "6px"
  sm: "10px"
  md: "14px"
  lg: "22px"
  gutter: "28px"
  block: "56px"
  section: "96px"
components:
  button-primary:
    backgroundColor: "{colors.sprout-green}"
    textColor: "{colors.night-soil}"
    typography: "{typography.body}"
    rounded: "{rounded.none}"
    padding: "11px 18px"
  button-ghost:
    backgroundColor: "transparent"
    textColor: "{colors.night-ink}"
    rounded: "{rounded.none}"
    padding: "11px 18px"
  terminal:
    backgroundColor: "{colors.night-terminal}"
    textColor: "{colors.night-ink}"
    typography: "{typography.terminal}"
    rounded: "{rounded.none}"
    padding: "18px 20px"
  terminal-tab:
    backgroundColor: "transparent"
    textColor: "{colors.night-ink-faint}"
    typography: "{typography.label}"
    padding: "11px 12px 9px"
  terminal-tab-active:
    textColor: "{colors.night-ink}"
  feature-tab:
    backgroundColor: "transparent"
    textColor: "{colors.night-ink-muted}"
    rounded: "{rounded.none}"
    padding: "8px 14px"
  feature-tab-active:
    backgroundColor: "{colors.sprout-green}"
    textColor: "{colors.night-soil}"
  card:
    backgroundColor: "transparent"
    textColor: "{colors.night-ink-muted}"
    rounded: "{rounded.none}"
    padding: "22px"
  tag:
    backgroundColor: "transparent"
    textColor: "{colors.sprout-green}"
    rounded: "{rounded.pill}"
    padding: "2px 8px"
  nav:
    backgroundColor: "{colors.night-soil}"
    textColor: "{colors.night-ink-muted}"
    height: "60px"
---

# Design System: Grove

## Overview

**Creative North Star: "The Night Terminal"**

The page reads as one long, well-lit terminal session. Real Grove output is the hero: the first thing a visitor sees is a command and what it printed, not an illustration of it. Everything else, from headings to buttons to section markers, is set in the same monospace face and looks typed rather than drawn.

Density is moderate and even. Content sits in a 1160px column with generous section breaks (96px), and each section opens with a `§` kicker, a short headline, and one sentence of support. Depth is flat. Structure comes from 1px rules, and the switch between dashed and solid borders carries state: dashed is at rest, solid is chosen or hovered.

Dark is the default theme and the reference. The light theme is a warm paper counterpart with the same roles, toggled from the nav and stored in `localStorage` (`grove-theme`). This system rejects SaaS gradients and glows, stylized mock screenshots, and any second typeface.

**Key Characteristics:**
- One typeface, JetBrains Mono, for every role.
- Square corners everywhere (`--r: 0px`); the install tag pill is the only exception.
- One green accent, used for action, selection, and success.
- Terminal blocks show real Grove commands and output.
- Flat surfaces; the sticky nav's backdrop blur is the one translucency.
- Typographic ornaments instead of icons: `§`, `[ ]`, `>`, `[01]`, `✓`, `✕`.

## Colors

A near-black, slightly green-warm palette with one sprout-green accent and three terminal signal colors; the light theme mirrors every role on warm paper.

Both themes are defined as CSS custom properties on `:root[data-theme]` in `docs/skin-manual.css`. Components use the role variables (`--bg`, `--ink`, `--accent`), never raw hex values.

### Primary
- **Sprout Green** (dark) / **Deep Sprout** (light): the accent (`--accent`) and the success color (`--ok`). It fills the primary button, the active feature tab, and the user message in the agent chat. It also underlines the active terminal tab, colors the `$` prompt and `✓` marks, and highlights one word in the hero headline.

### Secondary
- **Amber Signal** / **Day Amber** (`--warn`, `--num`): warnings, dirty states, and numbers such as ports in terminal output.
- **Straw String** / **Day Straw** (`--str`): quoted strings in terminal output.

### Tertiary
- **Rust Signal** / **Day Rust** (`--bad`): failures only, such as the `✕` marks in the before column.

### Neutral
- **Night Soil** / **Day Paper** (`--bg`): page background. Text on the accent uses the same value (`--on-accent`).
- **Bone Ink** / **Loam Ink** (`--ink`): headings and primary text.
- **Ash Ink** / **Slate Ink** (`--ink-2`): ledes, card body text, nav links.
- **Lichen Ink** / **Pebble Ink** (`--ink-3`): labels, indexes, counts, terminal comments.
- **Root Rule** / **Linen Rule** (`--rule`): default borders and section dividers.
- **Bark Rule** / **Twine Rule** (`--rule-2`): stronger frames and hover borders.
- **Shade Panel** / **Day Panel** (`--surface-2`): the one raised tone, for the big card's diagram pane and row hover.
- **Terminal Black** / **Day Panel** (`--term-bg`): terminal and code block backgrounds.

### Named Rules
**The One Green Rule.** Green means action, selection, or success. Do not use it for decoration, and do not add a second accent hue.

**The Signal Colors Stay in the Terminal Rule.** Amber, straw, and rust color terminal output and status marks. They never fill buttons, cards, or backgrounds.

## Typography

**Display Font:** JetBrains Mono (with ui-monospace, Menlo, monospace)
**Body Font:** JetBrains Mono
**Label/Mono Font:** JetBrains Mono

**Character:** A single monospace family at 400, 500, and 700, loaded from Google Fonts. Hierarchy comes from size, weight, and tight negative tracking on headings, never from a second family.

### Hierarchy
- **Display** (700, `clamp(2.1rem, 4.4vw, 3.3rem)`, 1.08): the hero headline only. One word may be highlighted as an inverted block on the accent.
- **Headline** (700, `clamp(1.6rem, 3vw, 2.3rem)`, 1.15): section titles, followed by a 48px × 3px accent bar.
- **Title** (700, 1.02rem): card and command-group headings. **Title large** (1.25rem) is the wide feature card heading; **Title medium** (1.08rem) is the install card heading.
- **Caption** (400, 0.9rem): footer text and command-group subtitles.
- **Body** (400, 15px, 1.65): running text. Ledes run at 1.12rem with a 34em measure; section subtitles at 1.05rem with a 36em measure.
- **Terminal** (400, 0.82rem, 1.75): terminal panes, with `white-space: pre` and horizontal scroll rather than wrapping.
- **Label** (400, 0.72–0.74rem, 0.08–0.12em tracking, uppercase): section kickers and meta keys. **Label tab** (0.78rem) sets terminal tabs and the release eyebrow; **Label extra-small** (0.7rem, 0.1em tracking) sets install labels and the copy button.

### Named Rules
**The One Face Rule.** Every glyph on the page is JetBrains Mono. Emphasis is weight or the accent color; `em` is upright and green, never italic.

## Layout

A single centered column, 1160px wide with 28px side padding. Sections stack vertically, each 96px top and bottom (72px under 640px), separated by a dashed top rule. Section heads cap at 760px.

Inside sections, two-column splits use fractional grids (hero 1fr / 1.05fr, agents 0.9fr / 1.1fr) with a 56px gap. Card grids use three equal columns with a 14px gap. The hero meta strip is a six-cell row.

Responsive behavior has two breakpoints:
- **Under 980px:** two-column splits stack, card grids drop to two columns (install cards to one), and the meta strip becomes 3 × 2.
- **Under 640px:** the nav keeps only Install and GitHub (only Install under 360px) beside the theme toggle, feature cards drop to one column, and the meta strip becomes 2 × 3.

The hero background carries a 22px dot grid drawn from the rule color.

## Elevation & Depth

The system is flat. There are no box shadows anywhere. Depth comes from 1px borders, the dashed-to-solid switch, and one raised tone (`--surface-2`). Most surfaces are transparent over the page background.

The one translucent layer is the sticky nav: 86% of the page background mixed in OKLab, with a 10px backdrop blur and a bottom rule.

### Named Rules
**The No Shadow Rule.** Do not add `box-shadow` or glows. To lift something, give it a solid border, the stronger rule color, or the `--surface-2` tone.

## Shapes

Every corner is square. The radius variable `--r` is `0px` and every component reads it. Borders are 1px and switch style to carry meaning:

- **Dashed:** at rest. Cards, install cards, the before column, command rows, section dividers, ghost buttons.
- **Solid:** chosen or active. The after column, the chat frame, hovered cards (which also turn green).
- **Double (3px):** the closing call-to-action card only.

The two round shapes are the 7px status dot in the hero eyebrow and the pill-shaped "recommended" tag on the install card.

## Components

Controls are typed, not drawn. Each one looks like terminal text with a border around it.

### Buttons
- **Shape:** square (0px).
- **Primary:** Sprout Green fill, Night Soil text, 700 weight, 11px × 18px padding, label wrapped in literal brackets: `[ Install Grove ]`.
- **Ghost:** transparent, Bone Ink text, dashed Bark Rule border.
- **Hover / Active:** primary brightens to 108%; every button moves down 1px on press. Transitions run 0.08–0.15s.

### Chips
- **Feature tabs:** square, 1px rule border, Ash Ink text, with a small count in Lichen Ink. The active tab fills with Sprout Green and gains a `▸` marker.
- **Tag:** pill-shaped, green text and a green-tinted border; marks the recommended install method.

### Cards / Containers
- **Corner Style:** square (0px).
- **Background:** transparent; the wide feature card's diagram pane uses Shade Panel.
- **Shadow Strategy:** none (see Elevation & Depth).
- **Border:** 1px dashed Root Rule; solid Sprout Green on hover. Card titles start with a green `> ` prompt.
- **Internal Padding:** 22px; the wide card uses 26–30px per pane.

### Navigation
- Sticky, 60px tall, blurred translucent background, bottom rule. The wordmark pairs the green tree mark with `grove` in 700. Links are Ash Ink at 0.92rem and turn Bone Ink on hover. A 34px square theme toggle closes the row. Under 640px the nav keeps only Install and GitHub; under 360px only Install.

### Terminal
The signature component. A square frame (1px Bark Rule) on Terminal Black, with a tab bar of command names. The active tab gets a 2px green underline. Panes use `white-space: pre` and scroll horizontally. Output coloring: `$` prompt and `✓` in green, comments in Lichen Ink, strings in straw, numbers and warnings in amber. A **copy** button appears on hover, and always on touch screens, and copies only the command line, without the prompt. Panes fade up 4px over 0.3s when switched.

### Command reference
Collapsible `details` groups with a monospace index (`01`), a title, a muted subtitle, a count, and a `+` that rotates 45° when open. Rows inside are a two-column grid: the command in green on the left, its description in Ash Ink on the right.

### Focus and selection
Keyboard focus is a 2px Sprout Green outline, offset 2px (inset on terminal tabs and tab panels so it stays inside the frame). Selected text uses the accent fill with `--on-accent` text. Scrollbars inside code blocks are thin and use the strong rule color.

### Section kicker
Every section opens with a green uppercase label prefixed by `§`, for example `§ 01 · the problem`.

## Do's and Don'ts

### Do:
- **Do** use JetBrains Mono for every element.
- **Do** keep every corner at `0px` through `var(--r)`; the install tag pill is the only exception.
- **Do** show real Grove commands and output in terminal blocks, colored with the terminal roles.
- **Do** use dashed borders at rest and solid borders for chosen or hovered elements.
- **Do** define every new color for both `data-theme="dark"` and `data-theme="light"` and reference it through a role variable.
- **Do** respect `prefers-reduced-motion`: smooth scroll, fades, and reveals turn off there.

### Don't:
- **Don't** use gradients, glows, blurred blobs, or rounded glass cards.
- **Don't** show stylized mock screenshots or invented output.
- **Don't** add a second typeface, italic emphasis, or an icon set; use typographic marks (`§`, `[ ]`, `>`, `✓`, `✕`).
- **Don't** add box shadows; the nav blur is the only translucent layer.
- **Don't** use green for decoration or add another accent hue.
