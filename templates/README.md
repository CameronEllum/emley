# UI guide (templates + static assets)

For the visual system, tokens, layout primitives and styling rules, see
`STYLING.md` at the repo root.

All presentation work happens here. No Go changes are needed unless you need new
**data** or new **endpoints** (see the last section).

## Files

| File | What it is |
|---|---|
| `templates/layout.html` | Page shell: `<head>`, top bar, live bar slot, `<main>`, `{{template "content" .}}`. |
| `templates/partials.html` | Shared blocks: `brands`, `brand-mark`, `brand-link`, `topnav`, `livebar`, `hero-grid`, `hero-story`, `story-grid`, `grid-story`, `rows`, `story-row`, `more-block`, `section-block`, `site-head`, `dashboard-block`. |
| `templates/home.html` | Gateway page (`/`). |
| `templates/dashboard.html` | All providers (`/dashboard`). |
| `templates/provider.html` | One provider's dashboard (`/view?url=<provider home>`). |
| `templates/story.html` | Article page (`/view?url=<article>`). |
| `templates/gallery.html` | Gallery page: image grid + full-screen scrolling lightbox. |
| `templates/saved.html` | "Saved for later" list for this device. |
| `templates/stats.html` | Reading stats: totals by root domain, daily/weekly bar charts. |
| `templates/error.html` | Error pages. |
| `static/style.css` | All CSS. |
| `static/app.js` | All client-side JS. |
| `static/manifest.webmanifest` | PWA manifest (install + Android share target). |
| `static/sw.js` | Minimal root-scoped service worker. |
| `static/icon-*.png` | App icons. |

Each page file defines `{{define "content"}} … {{end}}`; the Go renderer parses
`layout.html` + `partials.html` + the page file per request, so **edits are live
on refresh** (no build, no restart). CSS/JS are served with `Cache-Control:
no-store`.

A recipe may set `template: "<file>.html"` to use a provider-specific page
template (the file must define `content`); missing files fall back to the mode's
default page.

## Data available to templates

`templateData` fields: `Mode` (`home`/`dashboard`/`index`/`article`/`gallery`/`saved`/`error`),
`Title`, `SiteName`, `SourceURL`, `Byline`, `Cards`, `Blocks`, `RawHTML`,
`Gallery`, `FetchedFrom`, `Sites`, `Brand`, `Brands`, `Groups`, `Live`,
`LiveMode`, `Error`, `Gateway`, `Saved`, `SavedID`, `Host`, `Health`.

- `StoryCard`: `Title`, `Href`, `Image`, `Snippet`, `Category`, `Live`
- `ContentBlock`: `Type` (`text`/`image`/`subheading`), `Text`, `ImageURL`, `Caption`
- `siteBlock`: `Key`, `Name`, `Home`, `Logo`, `LogoHTML`, `Text`, `Color`, `Font`,
  `Hero`, `More`, `Sections`, `Err`, `Health`
- `sectionGroup`: `Section`, `Cards`, `Err`
- `siteLink`: `Name`, `Key`, `Href`, `Logo`, `LogoHTML`, `Text`, `Color`, `Font`
- `savedEntryView`: `ID`, `Title`, `SiteName`, `Href`, `HeroImage`, `When`
- `healthView`: `Known`, `Status`, `Label`, `Detail`, `Checked`, `Tooltip`, `Cards`, `LastOK`
- `statsPageData`: `Available`, `Error`, `Scope`, `ScopeLabel`, `All`,
  `CanSeeAll`, `Selected`, `Total`, `Domains`, `Today`, `Week`, `Daily`,
  `Weekly`, `Rows`, `OwnerRows`; bars are `Label`, `Date`, `Count`, `Percent`;
  domain rows are `Domain`, `Today`, `Week`, `Month`, `Total`, `Last`,
  `Selected`; owner rows are `Scope`, `Label`, `Detail`, `Today`, `Week`,
  `Total`, `Last`, `Selected`.

## Client-side state (localStorage)

- `gw_site_order` — provider order set by dragging on the gateway; the dashboard
  applies the same order.
- `gw_collapsed_sites` — dashboard provider blocks collapsed with the chevron.
- `gw_my_providers` — the provider keys in your gateway list, in order; drag
  between `#mySites` and `#allSites` to change it. The order is mirrored to
  `gw_site_order` for the dashboard.
- `gw_theme` — explicit theme choice (`light` / `dark`); absent = system preference.
- `gw_read_stories` — stories clicked through and then scrolled (any scroll);
  cards dim to grey.
- `gw_pending_read` — short-lived click-through records awaiting a scroll.
- `gw_read_mode` — `grey` (default) or `hide`; hides read cards and emptied
  containers. Set from the gateway Settings radios or the dashboard button.

Server endpoints used by the UI: `POST /api/quit`, `POST /api/fix-recipe`,
`GET/POST /api/saved` (save/delete this device's articles), plus the PWA
manifest at `/manifest.webmanifest` and `/sw.js`. Localhost-only diagnostics:
`GET /api/recipes/check` (live recipe report, used by
`scripts/check-recipes.ps1`).

Visit tracking is server-side: successful `/view` requests are recorded in
`data/visits.db` (SQLite) and shown at `/stats` on localhost only. The household
table lists every known device; use `?scope=all`, `?scope=local`, or
`?scope=<device id>` to switch between them.

## What still needs Go changes

- New data on screen (timestamps, categories, author names, section links, counts).
- Changing which stories are selected (e.g. hero size, number of section stories,
  ordering/filters) — that is `splitFrontPage`, `sectionCardCount`, `heroCount`.
- New HTTP endpoints or new client-side actions with server behaviour.
- New page modes or a change to the mode → template mapping (`pageTemplateFor`).
- Renaming the `content` define or the template file names.

Keep `content`, the partial names, and the `Mode` values stable, and UI work stays
entirely inside `templates/` and `static/`.
