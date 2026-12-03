# Recipes

One YAML file per site in `recipes/` (several sites per file also works — they
are merged by hostname). Lua scripts live alongside as `*.lua`. Everything is
re-read per request: edit, then refresh with `&refresh=1` (results are cached
for ~3 minutes).

## Public vs private recipes

- **Public recipes** live in `recipes/*.yaml` and are committed.
- **Private recipes** live in `recipes/private/*.yaml`; that directory is
  **gitignored** (never committed). Private files are loaded after public ones,
  so they can override a public entry for the same host.
- Recipes that must not be visible to other devices should also set
  `visibility: "private"` (only localhost and explicitly permitted devices can
  use them).

## Site entry schema

```yaml
sites:
  www.example.com:
    name: "Example"          # display name
    type: "yaml"             # "yaml" | "lua" | "rss" | "wordpress"
    visibility: "public"     # "public" | "private" (private = localhost + permitted devices)
    home: "https://www.example.com/"   # optional; page used for links/dashboard
    template: "example.html"          # optional provider page template; may declare {{/* hero-count: N */}}
    logo:
      selector: "img[alt='Example']"  # <img> src or inline <svg> in the page
      url: "https://…/logo.png"       # static fallback
      text: "EXAMPLE"                 # wordmark fallback
      color: "#cc0000"                # brand colour (wordmark + top-bar gradient)
      font: "serif"                   # optional wordmark font
    live_substrings: ["/live/"]       # href fragments that mark live coverage
    min_article_chars: 2500           # optional: below this, try archive
    min_article_words: 120            # optional: shorter than this = stub (default 120)
    hero_preserve_order: true         # optional: hero follows source order;
                                      # default prefers image-bearing stories
    min_cards: 10                     # health validation: front-page card range
    max_cards: 120
    promo_markers:                    # health validation: promo leakage in titles
      - "newsletter"                  # or snippets
      - "britbox"
    paywall_markers:                  # extra phrases that indicate a paywall/stub
      - "Subscribe to continue reading"
    paywall_selector: ".paywall"      # optional DOM selector that means paywalled
```

### Engine: `type: yaml` (declarative)

```yaml
    frontpage:
      scope_selector: "main"          # optional: only extract inside this region
      exclude_selectors:              # optional: drop sidebar/promo modules
        - ".promo"
        - ".sidebar"
      card_selector: "a.card"         # one element per story
      title_selector: "h3.headline"   # scoped inside the card
      link_selector: ""               # empty = card's own href, else first <a href>
      image_selector: "img"           # lazy attrs handled automatically
      snippet_selector: ".description"
      ignore_url_substrings: ["/videos/"]
    article:
      title_selector: "h1"
      byline_selector: ".byline"      # if set, must match for article mode
      byline:                          # optional structured byline (age + authors)
        time_selector: "time"
        name_selector: ".author-name"
        role_selector: ".author-role"
        separator: " · "
      content_container: "#storytext" # article mode requires this to match
      block_selectors: "p, figure img" # DOM order; interleaved text/image blocks
      remove_selectors: ".ad, .related"
```

Mode selection: **article** when `content_container` matches **and** the title
selector (if set) **and** byline selector (if set) match; otherwise **frontpage**
when `card_selector` is set. Generic containers (`main`, `article`) or a page
`<h1>` can false-positive — always set a byline selector for news sites.

### Sections

```yaml
    sections:
      - name: "World"
        url: "https://www.example.com/world"
        # optional per-section frontpage overrides (section pages often differ)
        frontpage:
          card_selector: "article.item"
          title_selector: "h2.title a"
```

### Engine: `type: wordpress` (WordPress REST article fallback)

Use this for WordPress/Postmedia sites whose article pages are paywalled or
truncated. Front pages and sections use the normal YAML selectors; article
pages use the origin selectors for title/byline, then replace the body with the
full post from the WordPress REST API.

```yaml
    type: "wordpress"
    article_api:
      # {slug} = last URL segment; {path}, {host}, {url} also available.
      url: "https://www.example.com/wp-json/wp/v2/posts?slug={slug}"
```

The API response is read for `title.rendered` and `content.rendered`; the body
is converted to text/image blocks. If the API is unavailable, the normal
article extraction and `archive:` fallbacks still apply.

### Engine: `type: rss` (client-rendered sites)

```yaml
    type: "rss"
    feed: "https://www.example.com/feed/"
    article_path_substrings: ["/article-"]
    sections:
      - name: "World"
        url: "https://www.example.com/world/"
        feed: "https://www.example.com/world/feed/"
```

Index pages come from the feed; article URLs use the entry's `article:` selectors
if present, else readability. `min_article_chars` triggers the archive fallback.
If the recipe also defines a `frontpage:` block, the provider's **home page**
uses those YAML selectors (so editorial homepage order can be reproduced) while
sections keep using their `feed:`. Add `hero_preserve_order: true` when the
source page's order should be preserved exactly.

### Gallery posts

```yaml
    gallery:
      container: "div.e-image-wrapper"   # required; gallery image container
      image_selector: "img"
      caption_selector: ".caption"       # optional
      min_images: 2                      # default 3
      max_article_chars: 1500            # only use gallery mode when the
                                         # article body is thinner than this
```

Gallery mode wins only when the container matches, it has at least
`min_images` images, and the article body is thin (so normal articles that
happen to contain a gallery stay articles). The page renders a grid with a
full-screen, snap-scrolling lightbox.

### Archive fallback (origin first, only when thin/paywalled/failed)

```yaml
    archive:
      - provider: "wayback"     # or "archive.is"
        article:                # overrides for the archived DOM
          content_container: "article"
```

If an article looks like a stub (fewer than `min_article_words`, a built-in or
recipe `paywall_markers` phrase, or a matching `paywall_selector`) and the
recipe declares no `archive:` providers, the gateway automatically tries
Wayback Machine and archive.is before rendering. The existing "via
web.archive.org" badge shows when an archived copy is used. `?archive=1` still
forces the archive path.

### Engine: `type: lua`

```yaml
    type: "lua"
    script: "recipes/example.lua"
```

Used only when selectors cannot express the logic. `extract(ctx)` receives
`ctx.doc` (goquery document) and `ctx.path`, with helpers `trim(s)`,
`attr(sel, name)`, `resolve_url(href)`; returns a table `{type="index", cards=…}`
or `{type="article", title=…, byline=…, blocks=…}`.

## Selector cookbook / pitfalls

- Images: the engine already tries `data-src`, `data-src-large`,
  `data-lazy-src`, `srcset` (`<url> <w>w` candidates, prefers ≥800px), then
  `src` (data: URIs are ignored). Pick a selector that lands on the real
  `<img>` (BBC: `img[srcset]`, skipping a placeholder).
- Cards that are links: leave `link_selector: ""` if the card element is the
  `<a>`. If the card is a container, the first descendant `a[href]` is used.
- Lead/hero stories often use a different wrapper than the list (e.g. CBC's
  `div.card.cardContentPackage`). Add it to the comma-grouped `card_selector`.
- Deduplicate by href is automatic; filters use the resolved absolute URL.
- Lazy attributes can change; verify with a real fetch, not memory. Figures often
  hold a grey/placeholder `<img>` next to the real one — select `figure img[srcset]`
  (or exclude the placeholder) so blank blocks don't render.
- Avoid matching navigation/related lists: prefer selectors anchored on a card
  component/testid, not bare `article`/`a`.

## Validation and health

- `scope_selector` / `exclude_selectors` (under `frontpage:`) narrow extraction
  to the main panel and drop known promo/sidebar modules.
- `min_cards` / `max_cards` (site level) flag suspicious front-page counts.
- `promo_markers` flag leaked newsletter/app/promo cards by title or snippet.
- The background warmer records `ok`, `empty`, `archive`, `suspect` or `error`.
  A `suspect` result means the page rendered but failed validation; the health
  dot on localhost will be orange.
- Run a live report with:
  ```powershell
  .\scripts\check-recipes.ps1
  ```
  It calls the localhost-only `/api/recipes/check` endpoint and prints host,
  status, card count, and issues.

## Verification (required before reporting done)

1. `go build ./...` and `go vet ./...` must pass (recipes should not need Go
   changes; if one is genuinely needed, explain why).
2. Fetch the provider's home through the running gateway:
   `http://localhost:18080/view?url=<encoded home>&refresh=1`
   → HTTP 200, hero shows ~6 stories, images load (no broken `/…` URLs), no
   junk/navigation cards.
3. **Coverage check.** Enumerate the page's story containers and count unique
   story links. Prefer a `scope_selector` for the main story panel and
   `exclude_selectors` for known promo/sidebar modules; avoid global card
   selectors that also catch carousels, newsletters or recommendations. Report:
   candidate link count vs cards extracted (before hero/more slicing), the
   containers covered, and why excluded modules are not stories. Do not use
   title blacklists to hide extraction mistakes.
4. Click a real article link (add `&refresh=1`) → title, byline if available,
   and body paragraphs/images render.
5. `http://localhost:18080/dashboard` → the new provider appears with a hero.
6. Do not modify `go_news_gateway_implementation_plan.md`, `settings.yaml`,
   Go sources, or other sites' recipes.

## File conventions

- Filename: the primary host without `www.` (e.g. `theguardian.yaml`,
  `engadget.yaml`), or the host if distinctive.
- Keep the `sites:` wrapper and one top-level host key per file.
