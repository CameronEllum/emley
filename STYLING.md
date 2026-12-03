# STYLING.md — visual system and templating guide

Give this file to a UI/styling agent. It explains the design language, the CSS
architecture, every layout primitive, the template structure, and the rules that
keep styling changes from breaking behaviour. **No Go changes are needed for
layout, CSS, markup or client-side interaction that uses existing data.**

## Files

| Path | Role |
|---|---|
| `templates/layout.html` | Shell: head, top bar, live-bar slot, `<main>`, `{{template "content" .}}`, scripts. |
| `templates/partials.html` | Shared blocks: brands, nav, live bar, hero, grid, rows, section, site head. |
| `templates/home.html` | Gateway page. |
| `templates/dashboard.html` | All providers. |
| `templates/provider.html` | One provider's dashboard. |
| `templates/story.html` | Article page. |
| `templates/error.html` | Error pages. |
| `static/style.css` | All CSS (single stylesheet, no framework, no build step). |
| `static/app.js` | All client JS. |

Rendering parses `layout + partials + page` per request; CSS/JS are served with
`Cache-Control: no-store`. Edit and refresh — no restart.

## Design language

A modern editorial UI, mobile-first:

- **Soft surfaces, no heavy chrome.** Tiles and chips use `--surface` with `--radius` corners and pill buttons; no hard borders. Separation is whitespace, hairlines (`--hair`) and type hierarchy.
- **Serif headlines, sans UI.** Headlines and prose use `--serif`; labels, nav and metadata use `--sans`.
- **Slim sticky top bar** (frosted, always light so logos stay legible) with a thin `--brand` line.
- **Stretched links.** Each story is one large tap target (`h2 a::after`/`h4 a::after`).
- **Mobile:** lead story large, the rest compact rows with a thumbnail at the right; brands scroll horizontally in the top bar.
- **Images** use fixed aspect ratios with `object-fit: cover` and rounded corners.
- **Restraint.** Only short hover/colour transitions and a subtle live pulse; all disabled under `prefers-reduced-motion`.

## Design tokens (`static/style.css`, `:root`)

| Token | Purpose |
|---|---|
| `--paper` | Page background |
| `--ink` | Primary text |
| `--muted` | Secondary text/metadata |
| `--hair` | Hairline rules and subtle borders |
| `--accent` | Error/notice colour |
| `--live` | Live badge red |
| `--serif` | Headline/body serif stack |
| `--sans` | UI sans stack |
| `--brand` | **Inline per page** (`style="--brand: #..."`), from the recipe's `logo.color`. Drives the top-bar gradient and wordmark colour. |

Dark mode: the system preference (`@media (prefers-color-scheme: dark)`)
overrides `--paper`, `--surface`, `--surface-2`, `--ink`, `--muted`, `--hair`,
`--accent` and `--focus`. A user choice is stored in `localStorage` (`gw_theme`
= `"light"` | `"dark"`) and applied as `<html data-theme="…">` by an early
inline script (no flash); `:root[data-theme="dark"]` mirrors the media-query
tokens. The top bar deliberately **stays white** in both themes so provider
logos remain legible. The theme button (moon/sun) lives in the top nav and also
updates `<meta name="theme-color">`.

## Layout primitives (classes)

Top bar
- `.topbar` — 2×-height bar, white → brand-gradient (`--brand`).
- `.brands`, `.brand-single`, `.brand-logo`, `.wordmark` — provider marks.
  Logos are images/SVG when available, otherwise a uniform wordmark.
- `.topnav`, `.topnav a.dash`, `.topnav .quit`, `.topnav .fix` — icon nav
  (home / dashboard / power / wrench) with tooltip (`[data-tip]`).

Stories
- `.hero` — 3-column grid of top stories (`2 rows × 3`).
- `.story` — image + headline + optional `.dek` (snippet).
- `.grid-stories` — 3-column grid for plain index lists.
- `.grid-rows` — 2-column grid of wide rows.
- `.story-row` — thumbnail-left row: image + `<h4>` + `.dek`.
- `.story.read`, `.story-row.read` — read stories (clicked through and scrolled)
  are dimmed/desaturated, or hidden entirely when
  `<html data-read-mode="hide">`; `applyListing` also adds `.all-read` to
  emptied containers.
- `.card-save` — bookmark button on cards (`.saved` when already saved);
  hidden until hover, always visible on touch devices.
- `.article-actions`, `.save-btn` — Save for later / Saved toggle on article
  and gallery pages.
- `.saved-list`, `.saved-row`, `.saved-remove` — `/saved` list rows.

Sections and providers
- `.site-block`, `.site-head`, `.site-brand`, `.site-mark`, `.site-logo`,
  `.site-toggle`, `.site-body` — provider block header on the dashboard; the
  chevron collapses/expands `.site-body` and the state persists.
- `.section`, `.section > h3` — section label + rows.

Live, provenance, article
- `.livebar`, `.live-tag`, `.live-items` — single wide live strip.
- `.badge` — "via web.archive.org" badge.
- `.origin`, `.origin-btn` — original-source links.
- `.article`, `.byline`, `.source`, `.prose` — 700px article column, serif prose.
- `.prose figure`, `.prose figcaption`, `.prose img`.

Gallery page
- `.gallery-page`, `.gallery-head`, `.gallery-grid`, `.gallery-item`,
  `.gallery-open` — responsive image grid; clicking opens the lightbox.
- `.lightbox`, `.lightbox-scroll`, `.lightbox-item`, `.lightbox-close` —
  full-screen snap-scrolling viewer (ESC/close button); images keep references
  so alternatives/lazy loading still work.

Gateway page
- `.home-head`, `.urlbar` (URL input + Read), `.settings` (radio options:
  live bar vs hidden, and read stories greyed vs hidden), `.sites`, `.site`,
  `.site-id`, `.grip`, `.go` — draggable provider list.

Health and PWA
- `.health`, `.health-ok`, `.health-empty`, `.health-archive`,
  `.health-suspect`, `.health-error` - localhost recipe-health dot (top bar
  and dashboard site headers); `title` carries the tooltip. `suspect` means the
  page rendered but failed recipe validation (card count or promo markers).
- PWA icons and manifest live in `static/`; `manifest.webmanifest` is served
  from `/manifest.webmanifest` with a share target pointing at `/view`.

Reading stats
- `.stats-summary`, `.stat-card`, `.stat-value`, `.stat-label` - totals.
- `.stats-block`, `.stats-block-head`, `.bar-scroll`, `.bar-chart`, `.bar`,
  `.bar-track`, `.bar-fill`, `.bar-label` - daily/weekly bar charts.
- `.stats-table-wrap`, `.stats-table`, `.stats-detail` - household table,
  per-root-domain counts, and device name/metadata.

Feedback
- `.notice` (inline error text), `.error-page`.

## Templates and data

Pages define `{{define "content"}}…{{end}}`; `layout.html` calls it.
Partials: `brands`, `brand-mark`, `brand-link`, `topnav`, `livebar`, `hero-grid`,
`hero-story`, `story-grid`, `grid-story`, `rows`, `story-row`, `more-block`,
`section-block`, `site-head`, `dashboard-block`.

Available fields (see `templates/README.md` for the full list):
`Mode`, `Title`, `SiteName`, `SourceURL`, `Byline`, `Cards`, `Blocks`, `RawHTML`,
`FetchedFrom`, `Sites`, `Brand`, `Brands`, `Groups`, `Live`, `LiveMode`, `Error`,
`Gateway`.

Story card: `Title`, `Href`, `Image`, `Snippet`, `Category`, `Live`.
Block: `Type` (`text`/`image`/`subheading`), `Text`, `ImageURL`, `Caption`.
Provider block: `Key`, `Name`, `Home`, `Logo`, `LogoHTML`, `Text`, `Color`,
`Hero`, `More`, `Sections`, `Err`.

## Hero capacity in custom templates

A provider template may declare how many top stories it is designed for:

```html
{{/* hero-count: 3 */}}
{{define "content"}} … {{end}}
```

Resolution order for a provider page:

1. a custom template's `hero-count` comment (the template the recipe's `template:` points at),
2. the recipe's `hero_count` (per provider),
3. `layout.hero_count` in `settings.yaml`,
4. built-in default (7).

The template declaration wins. If the same recipe also sets a different
`hero_count`, the gateway logs a warning at render time instead of failing.
Hero takes exactly N stories; the remaining cards flow into **"More top stories"**
in page order — never hide overflow with `:nth-child` or `display:none`.

The hero grid carries the rendered count as an attribute for intentional layouts:

```html
<div class="hero" data-count="7">
```

```css
.hero[data-count="7"] { grid-template-columns: repeat(4, 1fr); }
.hero[data-count="7"] .story:first-child { grid-column: span 2; }
```

Built-in `provider.html` uses the configured count and is count-agnostic.

## Responsive breakpoints

| Width | Behaviour |
|---|---|
| ≤1024px | Tighter padding/margins and grid gaps |
| ≤860px | Hero/grids 3 → 2 columns; top bar wraps; section rows full width |
| ≤700px | Single column everywhere; top bar stacks (nav right); article full width; URL bar/settings stack |
| ≤480px | Wide rows stack image-over-text; smaller type and paddings |

Breakpoints are now mobile-first (`min-width: 700px`, `1024px`). Test at **375, 768, 1024** px, plus a
wide desktop. Don't add a second overlapping set of breakpoints — extend the
existing four.

## Client-side contracts (do not break)

`static/app.js` depends on these; if you rename them, update the JS in the same
change:

- `a.site[data-key]` in `.sites` — drag ordering; saved as `gw_site_order`.
  The gateway has two drop zones, `#mySites` and `#allSites`, saving
  `gw_my_providers`; `tag-private` marks private providers.
- `.site-block[data-site]` + `.site-toggle` — collapse/expand provider;
  `gw_collapsed_sites`. `.dash-actions` + `#toggleAll` collapse/expand all.
- `#themeToggle` + `toggleTheme()` — light/dark switch; `gw_theme`.
- `a[href^="/view?url="]` inside `.story`/`.story-row` — click-through is
  recorded in `gw_pending_read`; any scroll on an article/gallery page promotes
  it to `gw_read_stories` (read). `#readModeChoices` radios and `#readModeToggle`
  switch `gw_read_mode` (`grey` | `hide`) and `<html data-read-mode>`.
- `[data-save-href]`, `[data-save-url]`, `[data-saved-id]` + `GET/POST
  /api/saved` — bookmark buttons and the `/saved` list; records are stored under
  `data/saved/<device>/`.
- `.topnav .fix` + `data-tip` — fix-recipe tooltip/action; `fixRecipe()`.
- `quitGateway()` — POSTs `/api/quit` and replaces `<main>` content.
- Classes `read`, `dragging` — styling hooks.

## Rules for styling work

1. Stay inside `templates/` and `static/`. Do not edit Go, `settings.yaml`,
   recipes, or the plan document.
2. Add new styles to `static/style.css` using existing tokens; no inline
   `style=` except brand colour/`--brand` (already emitted by templates).
3. No external assets, web fonts, CDNs, or frameworks.
4. Keep class names flat and descriptive; reuse primitives before adding new
   ones. If you add a new partial, define it in `partials.html`.
5. Keep `content`, partial names, `Mode` values, and template filenames stable.
6. Preserve accessibility: `aria-label`/`title` on icon-only controls, visible
   focus, real heading order, meaningful `alt` (empty for decorative images).
7. Content is escaped by `html/template`; the only raw injection is
   `RawHTML` (readability fallback). Never add raw injection elsewhere.

## What still needs Go

New data fields (timestamps, authors, counts), changing which/how many stories
are selected, new endpoints, or new page modes. See `templates/README.md`.
