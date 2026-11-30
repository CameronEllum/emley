package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	lua "github.com/yuin/gopher-lua"
	"layeh.com/gopher-luar"
)

// luaEngine runs site-specific Lua recipe scripts in a sandboxed
// gopher-lua state against the fetched document.
type luaEngine struct{}

// Compile-time check that luaEngine satisfies Reformatter.
var _ Reformatter = (*luaEngine)(nil)

// luaContext is the value bound to the ctx argument of the Lua extract function.
type luaContext struct {
	Doc  *goquery.Document
	Path string
}

// Extract loads the recipe named by config["script"] from disk on every call
// (so edits are picked up without a restart), runs its extract(ctx) function in
// a fresh sandboxed Lua state, and converts the returned table to a PageResult.
func (l *luaEngine) Extract(doc *goquery.Document, targetURL *url.URL, config map[string]any) (*PageResult, error) {
	source := ""
	path := ""
	if targetURL != nil {
		source = targetURL.String()
		path = targetURL.Path
	}

	scriptPath, _ := config["script"].(string)
	if scriptPath == "" {
		return nil, fmt.Errorf("lua engine: no script configured for %q", source)
	}
	if doc == nil {
		return nil, fmt.Errorf("lua engine: nil document for %q", source)
	}

	// gopher-lua's NewState() with no options opens every library, so
	// SkipOpenLibs is required to keep os/io/package/debug out of the sandbox.
	ls := lua.NewState(lua.Options{SkipOpenLibs: true})
	defer ls.Close()

	// Sandbox: open only the libraries scripts need. Deliberately avoid
	// OpenLibs so os, io, package and debug stay unavailable.
	for _, open := range []lua.LGFunction{lua.OpenBase, lua.OpenTable, lua.OpenString, lua.OpenMath} {
		ls.Push(ls.NewFunction(open))
		ls.Push(lua.LString(""))
		ls.Call(1, 0)
	}

	ls.SetGlobal("trim", luar.New(ls, func(s string) string {
		return strings.TrimSpace(s)
	}))
	ls.SetGlobal("attr", luar.New(ls, func(sel *goquery.Selection, name string) string {
		if sel == nil {
			return ""
		}
		v, ok := sel.Attr(name)
		if !ok {
			return ""
		}
		return v
	}))
	ls.SetGlobal("resolve_url", luar.New(ls, func(s string) string {
		return resolveURL(targetURL, s)
	}))

	if err := ls.DoFile(scriptPath); err != nil {
		return nil, fmt.Errorf("lua engine: load %s: %w", scriptPath, err)
	}

	fn, ok := ls.GetGlobal("extract").(*lua.LFunction)
	if !ok {
		return nil, fmt.Errorf("lua engine: %s: global 'extract' is not a function", scriptPath)
	}

	ctx := luar.New(ls, &luaContext{Doc: doc, Path: path})

	ls.Push(fn)
	ls.Push(ctx)
	if err := ls.PCall(1, 1, nil); err != nil {
		return nil, fmt.Errorf("lua engine: %s: %w", scriptPath, err)
	}

	ret := ls.Get(-1)
	ls.Pop(1)

	tbl, ok := ret.(*lua.LTable)
	if !ok {
		return nil, fmt.Errorf("lua engine: %s: extract returned %s, want table", scriptPath, ret.Type())
	}

	res, err := pageResultFromLuaTable(tbl, config, source)
	if err != nil {
		return nil, fmt.Errorf("lua engine: %s: %w", scriptPath, err)
	}
	return res, nil
}

// pageResultFromLuaTable converts the table returned by a recipe's extract
// function into a PageResult. Every field access is defensive: a malformed
// value yields an error instead of a panic.
func pageResultFromLuaTable(tbl *lua.LTable, config map[string]any, source string) (*PageResult, error) {
	typeName, err := luaStringField(tbl, "type")
	if err != nil {
		return nil, err
	}

	title, err := luaStringField(tbl, "title")
	if err != nil {
		return nil, err
	}
	siteName, err := luaStringField(tbl, "site_name")
	if err != nil {
		return nil, err
	}
	if siteName == "" {
		siteName, _ = config["name"].(string)
	}
	tmpl, _ := config["template"].(string)

	res := &PageResult{
		SiteName:  siteName,
		SourceURL: source,
		Title:     title,
		Template:  tmpl,
	}

	switch PageType(typeName) {
	case PageTypeIndex:
		res.Type = PageTypeIndex
		items, err := luaTableArrayField(tbl, "cards")
		if err != nil {
			return nil, err
		}
		for i, item := range items {
			field := fmt.Sprintf("cards[%d]", i+1)
			card, err := storyCardFromLuaTable(item, field)
			if err != nil {
				return nil, err
			}
			res.Cards = append(res.Cards, card)
		}
	case PageTypeArticle:
		res.Type = PageTypeArticle
		byline, err := luaStringField(tbl, "byline")
		if err != nil {
			return nil, err
		}
		res.Byline = byline
		items, err := luaTableArrayField(tbl, "blocks")
		if err != nil {
			return nil, err
		}
		for i, item := range items {
			field := fmt.Sprintf("blocks[%d]", i+1)
			block, err := contentBlockFromLuaTable(item, field)
			if err != nil {
				return nil, err
			}
			res.Blocks = append(res.Blocks, block)
		}
	default:
		return nil, fmt.Errorf("unsupported page type %q", typeName)
	}

	return res, nil
}

func storyCardFromLuaTable(tbl *lua.LTable, field string) (StoryCard, error) {
	var card StoryCard

	title, err := luaStringField(tbl, "title")
	if err != nil {
		return card, fmt.Errorf("%s.%v", field, err)
	}
	href, err := luaStringField(tbl, "href")
	if err != nil {
		return card, fmt.Errorf("%s.%v", field, err)
	}
	image, err := luaStringField(tbl, "image")
	if err != nil {
		return card, fmt.Errorf("%s.%v", field, err)
	}
	snippet, err := luaStringField(tbl, "snippet")
	if err != nil {
		return card, fmt.Errorf("%s.%v", field, err)
	}
	category, err := luaStringField(tbl, "category")
	if err != nil {
		return card, fmt.Errorf("%s.%v", field, err)
	}

	card.Title = title
	// Recipes return an already-resolved absolute URL; the gateway always
	// routes links through /view.
	card.Href = viewURL(href)
	card.Image = image
	card.Snippet = snippet
	card.Category = category
	return card, nil
}

func contentBlockFromLuaTable(tbl *lua.LTable, field string) (ContentBlock, error) {
	var block ContentBlock

	blockType, err := luaStringField(tbl, "type")
	if err != nil {
		return block, fmt.Errorf("%s.%v", field, err)
	}
	switch blockType {
	case "text", "image", "subheading":
	default:
		return block, fmt.Errorf("%s.type: unsupported block type %q", field, blockType)
	}

	text, err := luaStringField(tbl, "text")
	if err != nil {
		return block, fmt.Errorf("%s.%v", field, err)
	}
	imageURL, err := luaStringField(tbl, "image_url")
	if err != nil {
		return block, fmt.Errorf("%s.%v", field, err)
	}
	caption, err := luaStringField(tbl, "caption")
	if err != nil {
		return block, fmt.Errorf("%s.%v", field, err)
	}

	block.Type = blockType
	block.Text = text
	block.ImageURL = imageURL
	block.Caption = caption
	return block, nil
}

// luaStringField returns tbl[name] as a string. An absent (or nil) field is
// the empty string; any other non-string value is an error.
func luaStringField(tbl *lua.LTable, name string) (string, error) {
	v := tbl.RawGetString(name)
	if v == lua.LNil {
		return "", nil
	}
	s, ok := v.(lua.LString)
	if !ok {
		return "", fmt.Errorf("%s: expected string, got %s", name, v.Type())
	}
	return string(s), nil
}

// luaTableArrayField returns the tables of a 1-based array field. An absent
// field yields no elements; a non-table field or a hole in the array is an error.
func luaTableArrayField(tbl *lua.LTable, name string) ([]*lua.LTable, error) {
	v := tbl.RawGetString(name)
	if v == lua.LNil {
		return nil, nil
	}
	arr, ok := v.(*lua.LTable)
	if !ok {
		return nil, fmt.Errorf("%s: expected table, got %s", name, v.Type())
	}

	n := arr.MaxN()
	if n == 0 {
		return nil, nil
	}
	items := make([]*lua.LTable, 0, n)
	for i := 1; i <= n; i++ {
		item := arr.RawGetInt(i)
		it, ok := item.(*lua.LTable)
		if !ok {
			return nil, fmt.Errorf("%s[%d]: expected table, got %s", name, i, item.Type())
		}
		items = append(items, it)
	}
	return items, nil
}
