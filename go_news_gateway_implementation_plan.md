# Project Plan: Local News Web Gateway (Go)

## 1. Objective

Build a lightweight, self-hosted local web gateway in Go (`net/http`) that fetches news websites on demand, transforms their HTML using a **pluggable recipe/reformatter engine**, and renders clean, fast-loading landing pages (story card grids) and articles free of ads, tracking scripts, and subscription/member nags.

## 2. Core Architectural Principles

1. **Zero Browser Extensions / Proxy Config:** Operated purely via local HTTP endpoints (e.g., `http://localhost:8080/view?url=https://www.cnn.com` and `http://localhost:8080/dashboard`).
2. **Pluggable Reformatter Interface (`Reformatter`):** Decouple site extraction from HTTP routing and rendering via a Go `Reformatter` interface.
   * **Tier 1 — YAML Selector Engine (`type: yaml`):** Fast, declarative CSS selector recipes for standard sites (supporting both card-grid landing pages and interleaved article content).
   * **Tier 2 — Embedded Lua Engine (`type: lua` via `gopher-lua` + `gopher-luar`):** Programmable recipes for complex front pages, conditional layouts, and string/URL cleanup with direct access to `goquery` and Lua pattern matching.
   * **Tier 3 — Extensible Registry (Future-Proof):** Registry pattern (`map[string]ReformatterFactory`) allowing additional engines (e.g., `type: starlark` or `type: goja`) to be added later without changing core routing or templates.
   * **Fallback Engine (`go-readability`):** Automatic article extraction via `codeberg.org/readeck/go-readability/v2` when no recipe matches a requested domain.
3. **Hot-Reloadable Recipes & Templates:** All recipe definitions, Lua scripts, and HTML templates are read from disk on request (or on file modification), allowing immediate iteration in the browser without recompiling or restarting the Go server.
4. **Normalized Output Contract:** Every reformatter—regardless of engine—returns a unified `PageResult` struct (`IndexPage` with `[]StoryCard` or `ArticlePage` with ordered `[]ContentBlock`), enabling shared or per-site `html/template` layouts.

## 3. Recommended Directory Structure

```text
news-gateway/
├── go.mod
├── go.sum
├── main.go                  # HTTP server, TTL cache, routing, template rendering
├── engine.go                # Reformatter interface, registry, normalized data models
├── engine_yaml.go           # Declarative YAML CSS-selector reformatter
├── engine_lua.go            # Embedded gopher-lua + gopher-luar reformatter
├── engine_fallback.go       # go-readability automatic article fallback
├── recipes/
│   ├── sites.yaml           # Domain-to-engine routing & declarative YAML recipes
│   └── cnn.lua              # Example Lua recipe for complex front-page/article parsing
└── templates/
    ├── base.html            # Default layout (Dashboard, Card Grid Front Page, Article Reader)
    └── cnn_front.html       # Optional site-specific template override
```

## 4. Unified Data Models & Reformatter Contract (`engine.go`)

All engines must output a normalized `PageResult` so templates remain decoupled from extraction logic:

```go
type PageType string

const (
	PageTypeIndex   PageType = "index"
	PageTypeArticle PageType = "article"
)

type StoryCard struct {
	Title    string
	Href     string // Rewritten to /view?url=<encoded_target>
	Image    string // Resolved absolute image URL (optional)
	Snippet  string // Summary/deck text (optional)
	Category string // Section badge (optional)
}

type ContentBlock struct {
	Type     string // "text" | "image" | "subheading"
	Text     string
	ImageURL string
	Caption  string
}

type PageResult struct {
	Type        PageType
	SiteName    string
	SourceURL   string
	Title       string
	Byline      string
	Cards       []StoryCard    // Populated when Type == PageTypeIndex
	Blocks      []ContentBlock // Populated when Type == PageTypeArticle
	RawHTML     template.HTML  // Used only for sanitized go-readability fallback
	Template    string         // Optional custom template filename (defaults to "base.html")
}

type Reformatter interface {
	Extract(doc *goquery.Document, targetURL *url.URL, config map[string]any) (*PageResult, error)
}
```

## 5. Configuration Schema (`recipes/sites.yaml`)

The top-level registry maps hostnames (and optional aliases) to an engine `type` and engine-specific configuration:

```yaml
sites:
  # Example 1: Complex site routed to an embedded Lua script
  www.cnn.com:
    name: "CNN"
    type: "lua"
    script: "recipes/cnn.lua"
    template: "cnn_front.html" # Optional override for landing pages

  # Example 2: Standard site using declarative YAML card & article selectors
  www.npr.org:
    name: "NPR"
    type: "yaml"
    frontpage:
      card_selector: "article.item"
      title_selector: "h2.title a"
      link_selector: "h2.title a"
      image_selector: "div.item-image img"
      snippet_selector: "p.teaser a"
      ignore_url_substrings:
        - "/podcasts/"
        - "/player/"
    article:
      title_selector: "div.storytitle h1"
      byline_selector: "div.byline__name"
      content_container: "#storytext"
      block_selectors: "p, div.bucketwrap.image img"
      remove_selectors: ".ad-wrap, .related-stories"

  # Example 3: Future extensibility placeholder (not yet implemented)
  # example.com:
  #   name: "Example"
  #   type: "starlark"
  #   script: "recipes/example.star"
```

## 6. Lua Recipe Contract (`recipes/cnn.lua`)

When `type: "lua"` is configured, `engine_lua.go` initializes a sandboxed `gopher-lua` state (omitting `os` and `io` libraries for safety), binds the `*goquery.Document` and helper functions via `gopher-luar`, and invokes a standard `extract(ctx)` function:

```lua
-- recipes/cnn.lua
function extract(ctx)
  local doc = ctx.doc
  local path = ctx.path

  -- Front page / section index detection
  if path == "/" or path == "" then
    local cards = {}
    doc:Find("div.container__item"):Each(function(i, s)
      local title = trim(s:Find("span.container__headline-text"):First():Text())
      local href = attr(s:Find("a.container__link"):First(), "href")
      local img = attr(s:Find("img"):First(), "data-src")
      if img == "" then
        img = attr(s:Find("img"):First(), "src")
      end

      if title ~= "" and href ~= "" and not string.find(href, "/videos/") then
        table.insert(cards, {
          title = title,
          href = resolve_url(href),
          image = resolve_url(img),
          snippet = trim(s:Find("div.container__description"):First():Text())
        })
      end
    end)

    return {
      type = "index",
      title = "CNN Front Page",
      cards = cards
    }
  end

  -- Article extraction
  local blocks = {}
  doc:Find("div.article__content"):Find("p.paragraph, div.image__container img"):Each(function(i, s)
    if s:Is("img") then
      local src = attr(s, "data-src")
      if src == "" then src = attr(s, "src") end
      if src ~= "" then
        table.insert(blocks, { type = "image", image_url = resolve_url(src) })
      end
    else
      local text = trim(s:Text())
      if text ~= "" then
        table.insert(blocks, { type = "text", text = text })
      end
    end
  end)

  return {
    type = "article",
    title = trim(doc:Find("h1.headline__text"):First():Text()),
    byline = trim(doc:Find("div.byline__names"):First():Text()),
    blocks = blocks
  }
end
```

## 7. Step-by-Step Implementation Tasks for the Agent

### Step 1: Initialize Go Module & Dependencies
* Run `go mod init news-gateway`.
* Fetch dependencies:
  * `github.com/PuerkitoBio/goquery`
  * `gopkg.in/yaml.v3`
  * `github.com/yuin/gopher-lua`
  * `layeh.com/gopher-luar`
  * `codeberg.org/readeck/go-readability/v2`

### Step 2: Implement Pluggable Engine Registry (`engine.go`)
* Define the `Reformatter` interface and normalized `PageResult`, `StoryCard`, and `ContentBlock` structs.
* Implement a thread-safe `EngineRegistry` mapping engine type names (`"yaml"`, `"lua"`) to `Reformatter` implementations.
* Include shared URL resolution helpers (`resolveURL(base *url.URL, raw string) string`) and gateway link wrapping (`/view?url=<escaped>`).

### Step 3: Implement YAML Reformatter (`engine_yaml.go`)
* Support `frontpage` card-container extraction (`card_selector`, `title_selector`, `link_selector`, `image_selector`, `snippet_selector`, and `ignore_url_substrings`) with URL deduplication.
* Support `article` extraction (`remove_selectors` cleanup, followed by DOM-ordered iteration over `block_selectors` to produce interleaved text and image blocks).
* Handle lazy-loaded image attributes (`data-src`, `data-src-large`, `srcset`, `src`) consistently.

### Step 4: Implement Lua Reformatter (`engine_lua.go`)
* Create a fresh `lua.LState` per request (fast ~50µs startup, guarantees isolation and hot-reloading of `.lua` files).
* Load safe standard libraries (`lua.OpenBase`, `lua.OpenTable`, `lua.OpenString`, `lua.OpenMath`).
* Expose Go helpers to Lua via `gopher-luar`: `doc` (`*goquery.Document`), `path` (`string`), `trim(s)`, `attr(sel, name)`, and `resolve_url(href)`.
* Invoke `extract(ctx)` and unmarshal the returned `lua.LTable` into a `*PageResult`.

### Step 5: Implement HTTP Server, TTL Cache & Templates (`main.go` & `templates/`)
* Configure an `http.Client` with a 10-second timeout and standard desktop browser headers.
* Add an in-memory TTL cache (e.g., 3 minutes keyed by target URL, bypassed via `?refresh=1`) so recipe edits reload instantaneously without hammering upstream news sites.
* Implement routes:
  * `GET /` — Landing page listing configured sites from `recipes/sites.yaml` plus a direct URL bar.
  * `GET /dashboard` — Concurrently fetches (`sync.WaitGroup`) the top 5–8 cards from all configured sites into a unified morning briefing page.
  * `GET /view?url=<target>` — Executes the matching `Reformatter` (or `go-readability` fallback) and renders the HTML template.
* Build `templates/base.html` with a responsive CSS Grid for `StoryCard` items (`grid-template-columns: repeat(auto-fill, minmax(280px, 1fr))`), clean single-column article typography (`max-width: 700px`), and `@media (prefers-color-scheme: dark)` styling.

### Step 6: Verification
* Run `go run .` and test:
  1. `http://localhost:8080/view?url=https://www.cnn.com` (Lua engine -> card grid front page).
  2. Clicking any CNN card -> Lua article extraction with interleaved images and zero member nags.
  3. `http://localhost:8080/view?url=https://www.npr.org` (YAML engine -> card grid & article view).
  4. `http://localhost:8080/dashboard` (Concurrent multi-site card aggregation).
  5. Editing `recipes/cnn.lua` or `recipes/sites.yaml` while the server is running and confirming changes appear on browser refresh (`F5`) without restarting Go.