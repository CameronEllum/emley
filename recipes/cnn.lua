-- recipes/cnn.lua
function extract(ctx)
  local doc = ctx.doc
  local path = ctx.path

  -- Front page / section index detection: any page without the article
  -- container is treated as an index (front pages and section pages alike).
  if doc:Find("div.article__content"):Length() == 0 then
    local cards = {}
    -- The main story panel is the first zone inside the homepage layout.
    -- Lower zones are section feeds; the sidebars inside this zone are
    -- filtered below.
    local scope = doc:Find("section.layout__main div.zone"):First()
    if scope:Length() == 0 then scope = doc end
    scope:Find(".container__item"):Each(function(i, s)
      -- The top streaming carousel (CNN Headlines / CNN Stream / NewsNight
      -- promos), the DEVELOPING rail and the ACROSS OUR COVERAGE module are
      -- sidebars, not the main story panel.
      if s:Is(".container_streaming-carousel__item") or
         s:Is(".container_developing__item") or
         s:Is(".container_lead-plus-headlines-with-images__item") then
        return
      end

      local title = trim(s:Find("span.container__headline-text"):First():Text())
      local link = s:Find("a.container__link"):First()
      local href = attr(link, "href")
      local linkType = string.lower(attr(link, "data-link-type"))
      local img = attr(s:Find("img"):First(), "data-src")
      if img == "" then
        img = attr(s:Find("img"):First(), "src")
      end

      local lower = string.lower(href)
      local skip = false
      -- Video stories are not text articles; skip them even when they sit in
      -- the main panel. Check the link type, the duration badge and the URL.
      if string.find(linkType, "video", 1, true) then skip = true end
      if s:Find(".container__video-duration"):Length() > 0 then skip = true end
      if s:Find(".container__text-label--type-video, .container__text-label--type-live-video"):Length() > 0 then skip = true end
      local bad = {"/videos/", "/video/", "/watch", "/cnn-underscored", "/deals/", "shopping", "coupon", "sponsored"}
      for _, pattern in ipairs(bad) do
        if string.find(lower, pattern, 1, true) then skip = true end
      end

      if title ~= "" and href ~= "" and not skip then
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
  doc:Find("div.article__content"):Find("p.paragraph, p.paragraph-elevate, div.image__container img"):Each(function(i, s)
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
    byline = trim(doc:Find("div.byline__names, span.byline__name"):First():Text()),
    blocks = blocks
  }
end
