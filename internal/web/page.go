package web

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/huyphung1602/tome/internal/epub"
)

const defaultReadHeight = 36

// buildPage renders the reader page: a frame like tome's (button bar, a
// contents sidebar, a reading column of limited width and height, a status
// line) around the whole book as one scrolling column. The book sits in a
// shadow root so its CSS can't break the page around it.
func buildPage(book *epub.Book, base string, theme Theme, readHeight int) []byte {
	body, inline := bookHTML(book, base)
	if inline == nil {
		inline = []string{} // a book without inline styles: the page loops over them
	}

	var sheets []string
	for i := range book.Styles {
		sheets = append(sheets, fmt.Sprintf("%scss/%d", base, i))
	}

	index := map[string]int{}
	for i, ch := range book.Chapters {
		index[ch.Path] = i
	}
	var toc strings.Builder
	for _, e := range book.TOC {
		i, ok := index[e.Path]
		if !ok {
			continue
		}
		target := chapterID(i)
		if e.Fragment != "" {
			target = anchorID(i, e.Fragment)
		}
		fmt.Fprintf(&toc, `<a href="#%s" data-target="%s" style="--depth:%d">%s</a>`+"\n",
			target, target, min(e.Depth, 4), html.EscapeString(e.Title))
	}
	if toc.Len() == 0 {
		for i := range book.Chapters {
			fmt.Fprintf(&toc, `<a href="#%s" data-target="%s" style="--depth:0">Chapter %d</a>`+"\n",
				chapterID(i), chapterID(i), i+1)
		}
	}

	if readHeight <= 0 {
		readHeight = defaultReadHeight
	}
	data, _ := json.Marshal(map[string]any{
		"html": body, "sheets": sheets, "inline": inline, "base": base,
		"lines": readHeight, "terminal": terminalTheme(theme), "garden": gardenGrids(),
	})
	title := book.Title
	if title == "" {
		title = "tome"
	}
	r := strings.NewReplacer(
		"{{FONTS}}", fontFaces(base),
		"{{TITLE}}", html.EscapeString(title),
		"{{TOC}}", toc.String(),
		"{{DATA}}", strings.ReplaceAll(string(data), "</", `<\/`),
	)
	return []byte(r.Replace(pageTemplate))
}

// terminalTheme turns the terminal's colors into the page's color
// variables, using the same ANSI colors tome uses: headings 5/4/6, keywords
// 4, strings 2, numbers 6, types 5, bookmarks 1. nil when unknown.
func terminalTheme(t Theme) map[string]any {
	if t.FG == "" || t.BG == "" {
		return nil
	}
	pal := func(n int, fallback string) string {
		if c := t.Palette[n]; c != "" {
			return c
		}
		return fallback
	}
	return map[string]any{
		"bg": t.BG, "fg": t.FG,
		"muted": blend(t.FG, t.BG, 0.5), "line": blend(t.FG, t.BG, 0.18),
		"h1": pal(5, t.FG), "h2": pal(4, t.FG), "h3": pal(6, t.FG), "accent": pal(4, t.FG),
		"kw": pal(4, t.FG), "str": pal(2, t.FG), "num": pal(6, t.FG), "type": pal(5, t.FG), "mark": pal(1, t.FG),
		// the garden's trees, in the colors the terminal draws them with
		"tg": pal(2, "#7fb069"), "tl": pal(10, pal(2, "#a8d672")), "tt": pal(3, "#b58a5a"),
		"tf": pal(13, pal(5, "#f28fad")), "tr": pal(9, pal(1, "#f0645a")), "td": pal(8, blend(t.FG, t.BG, 0.25)),
		"dark": luminance(t.BG) < 0.5,
	}
}

func rgb(hex string) (r, g, b float64) {
	if len(hex) != 7 {
		return
	}
	v, _ := strconv.ParseUint(hex[1:], 16, 32)
	return float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)
}

// blend mixes a into b by t (0 = b, 1 = a).
func blend(a, b string, t float64) string {
	ar, ag, ab := rgb(a)
	br, bg, bb := rgb(b)
	mix := func(x, y float64) int { return int(y + (x-y)*t + 0.5) }
	return fmt.Sprintf("#%02x%02x%02x", mix(ar, br), mix(ag, bg), mix(ab, bb))
}

func luminance(hex string) float64 {
	r, g, b := rgb(hex)
	return (0.2126*r + 0.7152*g + 0.0722*b) / 255
}

const pageTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="mobile-web-app-capable" content="yes">
<meta name="theme-color" content="#f6f1e7">
<title>{{TITLE}}</title>
<style>
{{FONTS}}
:root { color-scheme: light dark; --font: Georgia, "Times New Roman", serif; --size: 19px; --measure: 680px; }
* { box-sizing: border-box; }
html, body { margin: 0; height: 100%; background: var(--bg); color: var(--fg); overflow: hidden; }
/* grayscale antialiasing: lighter, crisper strokes than subpixel on macOS */
html { -webkit-font-smoothing: antialiased; -moz-osx-font-smoothing: grayscale; text-rendering: optimizeLegibility; }
body { font: 14px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif; }
button { font: inherit; color: inherit; background: none; border: 0; padding: 0; cursor: pointer; }

/* the frame: centered as one group, like tome */
#frame { position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%); display: grid;
  grid-template-columns: auto var(--measure); grid-template-rows: auto auto auto; column-gap: 3rem; row-gap: 2rem; }
body.no-toc #frame { grid-template-columns: var(--measure); }
#bar, #status { grid-column: -2; display: flex; justify-content: space-between; align-items: baseline; color: var(--muted); }
#bar { grid-column: 1 / -1; } /* across the contents too: room for every button */
#bar .title { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
#bar .buttons { display: flex; white-space: nowrap; }
/* buttons in groups: moving, reading aids, your words, this screen */
#bar .grp { display: flex; gap: 1rem; }
/* the bar takes the width of the page, never widens it: when the labels
   don't fit, the less used ones go first, then all but word wise's */
#bar { container-type: inline-size; min-width: 0; }
@container (max-width: 1060px) { #gardenBtn > span, #vocabBtn > span, #phoneBtn > span, #gear > span { display: none; } #bar .grp { gap: .7rem; } }
@container (max-width: 760px) { #tocBtn > span, #findBtn > span, #marksBtn > span { display: none; } #bar .grp + .grp { margin-left: .7rem; padding-left: .7rem; } }
#bar .grp + .grp { margin-left: 1.1rem; padding-left: 1.1rem; border-left: 1px solid var(--line); }
/* the choices of a setting, side by side, the current one lit */
#bar .seg { display: inline-flex; border: 1px solid var(--line); border-radius: 4px; font-size: 12px; overflow: hidden; }
#bar .seg[hidden] { display: none; }
#bar .seg i { font-style: normal; padding: 0 .45rem; color: var(--muted); }
#levelSeg i { cursor: pointer; } #bar .seg i:hover { color: var(--fg); }
#levelSeg i.on { color: var(--mark) !important; background: color-mix(in srgb, var(--mark) 12%, transparent); }
#bar .seg i.on { color: var(--fg); background: color-mix(in srgb, var(--fg) 10%, transparent); }
#bar .title { min-width: 6rem; margin-right: 1rem; }
#bar .buttons button { display: inline-flex; align-items: center; gap: .45rem; }
#bar .grp { align-items: center; }
#bar .buttons button:hover { color: var(--fg); }
/* the key, as a small keycap */
kbd { font: 11px/1 ui-monospace, "SF Mono", Menlo, Consolas, monospace; min-width: 1.6em; text-align: center; padding: .2em .4em;
  border: 1px solid var(--line); border-bottom-width: 2px; border-radius: 4px; color: var(--fg); }
#bar .buttons button:hover kbd { border-color: var(--muted); }
#toc { grid-row: 2; width: 16rem; overflow-y: auto; border-right: 1px solid var(--line); padding-right: 1.5rem; scrollbar-width: none; }
#toc::-webkit-scrollbar, #page::-webkit-scrollbar { display: none; }
body.no-toc #toc { display: none; }
#toc a { display: block; padding: .15rem 0 .15rem calc(var(--depth) * 1.1rem); color: var(--muted); text-decoration: none; font-size: 13px; line-height: 1.4; }
#toc a:hover { color: var(--fg); }
#toc a.current { color: var(--fg); font-weight: 600; }
#page { grid-row: 2; grid-column: -2; overflow-y: auto; padding-left: 2.5rem; margin-left: -2.5rem; /* room for bookmark ribbons */ scrollbar-width: none; }
#status { grid-row: 3; font-size: 13px; }

#find { display: none; gap: .4rem; align-items: baseline; }
body.finding #find { display: inline-flex; } body.finding #where { display: none; }
#q { font: inherit; color: var(--fg); background: transparent; border: 0; border-bottom: 1px solid var(--line); outline: none; width: 16rem; padding: 0 0 1px; }
#note { margin-left: 1rem; }
.popup { position: absolute; z-index: 5; display: none; background: var(--bg); border: 1px solid var(--line); border-radius: 8px;
  padding: 1rem 1.25rem; box-shadow: 0 8px 30px rgba(0,0,0,.18); }
.popup.open { display: block; }
#wwpop { position: absolute; z-index: 6; display: none; max-width: 22rem; background: var(--bg); border: 1px solid var(--line); border-radius: 8px;
  padding: .75rem 1rem .6rem; box-shadow: 0 8px 30px rgba(0,0,0,.18); font-size: 14px; line-height: 1.45; }
#wwpop.open { display: block; }
#wwBtn.on { color: var(--fg); }
#wwpop .t { display: flex; justify-content: space-between; gap: 1rem; font-weight: 600; }
#wwpop .t span { color: var(--muted); font-weight: 400; font-size: 12px; }
#wwpop .m { margin: .25rem 0 0; } #wwpop .n { color: var(--muted); font-style: italic; margin: .2rem 0 0; }
#wwpop .k { margin-top: .6rem; display: flex; justify-content: space-between; align-items: center; color: var(--muted); font-size: 12px; }
#wwpop button, #wwadd { font: inherit; font-size: 12px; color: var(--fg); background: transparent; border: 1px solid var(--line); border-radius: 4px; padding: .1rem .5rem; cursor: pointer; }
#wwpop button:hover, #wwadd:hover { border-color: var(--fg); }
/* Word Wise in the margin: each item beside the line it's on */
:root { --notes-w: 17rem; --notes-gap: 2.75rem; }
#page { position: relative; }
body.ww-margin #frame { grid-template-columns: auto calc(var(--measure) + var(--notes-gap) + var(--notes-w)); }
body.ww-margin.no-toc #frame { grid-template-columns: calc(var(--measure) + var(--notes-gap) + var(--notes-w)); }
body.ww-margin #book { width: var(--measure); }
#notes { position: absolute; top: 0; width: var(--notes-w); display: none; }
body.ww-margin #notes { display: block; }
.wn { position: absolute; left: 0; right: 0; padding: 0 0 0 .75rem; border-left: 2px solid transparent; cursor: pointer;
  font: 13.5px/1.45 "Be Vietnam Pro", system-ui, -apple-system, sans-serif; transition: border-color .12s; }
.wn b { color: var(--mark); font-weight: 600; overflow-wrap: anywhere; margin-right: .4em; }
.wn .m { color: var(--muted); }
.wn i { font-style: normal; color: var(--mark); opacity: .7; font-size: 11px; margin-left: .3em; }
.wn:hover, .wn.on { border-left-color: var(--mark); }
.wn:hover .m, .wn.on .m { color: var(--fg); }
#wwadd { position: absolute; z-index: 6; display: none; background: var(--bg); box-shadow: 0 4px 14px rgba(0,0,0,.15); }
.popup h2 { font-size: 12px; font-weight: 600; text-transform: uppercase; letter-spacing: .06em; color: var(--muted); margin: 0 0 .5rem; }
#marks { width: 30rem; max-height: 60vh; overflow-y: auto; }
#markList .row { display: grid; grid-template-columns: 1fr auto; gap: .75rem; padding: .35rem .5rem; border-radius: 6px; cursor: pointer; }
#markList .row:hover { background: color-mix(in srgb, var(--fg) 8%, transparent); }
#markList .ch { color: var(--muted); font-size: 12px; } #markList .snip { display: block; }
#markList .del { color: var(--muted); } #markList .del:hover { color: var(--mark); }
#marks .hint { color: var(--muted); font-size: 12px; margin: .75rem 0 0; }
#settings { position: absolute; z-index: 5; display: none; background: var(--bg); border: 1px solid var(--line); border-radius: 8px;
  padding: 1rem 1.25rem; box-shadow: 0 8px 30px rgba(0,0,0,.18); min-width: 15rem; }
#settings.open { display: block; }
#settings h2 { font-size: 12px; font-weight: 600; text-transform: uppercase; letter-spacing: .06em; color: var(--muted); margin: 0 0 .5rem; }
#settings .row { display: flex; gap: .5rem; margin-bottom: 1rem; }
#settings .row:last-child { margin-bottom: 0; }
#settings button { border: 1px solid var(--line); border-radius: 6px; padding: .3rem .7rem; }
#settings button.on { border-color: var(--fg); font-weight: 600; }
/* the reading garden: a tree per day, drawn from tome's pixel art */
#garden { position: fixed; inset: 0; z-index: 8; display: none; background: var(--bg); overflow-y: auto; }
#garden.open { display: block; }
#garden .wrap { max-width: 44rem; margin: 0 auto; padding: 2.5rem 1.5rem 0; }
#garden header { display: flex; justify-content: space-between; align-items: baseline; color: var(--muted); }
#garden header b { color: var(--fg); margin-right: .75rem; }
#garden h3 { font-size: 14px; font-weight: 600; margin: 2rem 0 .75rem; }
#garden h3 span { color: var(--muted); font-weight: 400; }
#garden .week { display: grid; grid-template-columns: repeat(7, 1fr); gap: .25rem; margin-bottom: 1rem; }
#garden .day { display: flex; flex-direction: column; align-items: center; padding: .35rem 0; border-radius: 8px; cursor: pointer; }
#garden .day:hover { background: color-mix(in srgb, var(--fg) 6%, transparent); }
#garden .day.sel { background: color-mix(in srgb, var(--fg) 11%, transparent); }
#garden .day.future { cursor: default; opacity: .45; }
#garden .day.future:hover { background: none; }
#garden svg { width: 54px; height: 60px; shape-rendering: crispEdges; }
#garden .lbl { font-size: 12px; color: var(--muted); margin-top: .3rem; }
#garden .mins { font-size: 12px; color: var(--fg); min-height: 1.2em; }
#garden .foot { position: sticky; bottom: 0; background: var(--bg); border-top: 1px solid var(--line); margin-top: 1.5rem; padding: 1rem 0 1.25rem; }
#garden .legend { display: grid; grid-template-columns: repeat(6, 1fr); gap: .25rem; }
#garden .legend div { display: flex; flex-direction: column; align-items: center; font-size: 12px; color: var(--muted); }
#garden .legend svg { width: 36px; height: 40px; }
#garden .row2 { display: flex; justify-content: space-between; align-items: center; margin-top: .9rem; color: var(--muted); font-size: 13px; }
#garden .goal button { border: 1px solid var(--line); border-radius: 6px; width: 1.8rem; height: 1.6rem; margin-left: .35rem; }
#garden .goal button:hover { border-color: var(--muted); color: var(--fg); }
#garden .empty { color: var(--muted); margin: 1rem 0; }
.ic { display: none; }
#markHere { display: none; }
#phonePop { width: 19rem; text-align: center; }
#phonePop .qr svg { width: 100%; height: auto; display: block; border-radius: 6px; }
#phonePop .url { font-size: 12px; word-break: break-all; color: var(--muted); user-select: all; }
#phonePop .hint { color: var(--muted); font-size: 12px; margin: .5rem 0 0; }
@media (max-width: 900px) {
  #frame { grid-template-columns: min(var(--measure), 92vw); }
  #toc { position: fixed; inset: 0 auto 0 0; width: 80vw; max-width: 20rem; background: var(--bg); z-index: 4; padding: 2rem 1.5rem; display: none; }
  body.toc-open #toc { display: block; }
}
/* phones: the whole screen, a bar of icons, sheets from the bottom */
@media (max-width: 700px) {
  html, body { -webkit-text-size-adjust: 100%; touch-action: manipulation; }
  #frame { position: fixed; inset: 0; transform: none; display: flex; flex-direction: column; gap: 0; }
  #bar { flex: none; padding: calc(env(safe-area-inset-top) + 6px) max(12px, env(safe-area-inset-right)) 6px max(16px, env(safe-area-inset-left));
    border-bottom: 1px solid var(--line); align-items: center; }
  #bar .title { flex: 1; min-width: 0; color: var(--fg); font-weight: 600; font-size: 15px; }
  #bar .buttons { gap: 2px; }
  #bar .buttons button { width: 42px; height: 42px; justify-content: center; align-items: center; border-radius: 10px; color: var(--muted); }
  #bar .buttons button:active { background: color-mix(in srgb, var(--fg) 10%, transparent); }
  #bar .grp { display: contents; }
  #bar .buttons kbd, #bar .buttons button > span, #gardenBtn, #marginBtn, #vocabBtn, #phoneBtn { display: none !important; }
  .ic { display: block; width: 22px; height: 22px; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }
  b.ic { width: auto; height: auto; font: 600 16px/1 Georgia, serif; letter-spacing: -.02em; }
  #wwBtn.on { color: var(--mark); }
  #page { flex: 1; height: auto !important; min-height: 0; margin: 0; padding: 18px max(20px, env(safe-area-inset-right)) 40px max(20px, env(safe-area-inset-left));
    overscroll-behavior: contain; }
  #status { flex: none; padding: 7px 16px calc(env(safe-area-inset-bottom) + 7px); border-top: 1px solid var(--line); font-size: 12px; gap: .75rem; }
  #status > span:first-child { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  #q { width: 9rem; font-size: 16px; } /* 16px: iOS doesn't zoom in */
  #note { margin-left: .5rem; }
  /* the contents slide in under the bar, so its button still closes them */
  #bar { position: relative; z-index: 5; background: var(--bg); }
  #toc { top: var(--bar-h, 54px); width: 84vw; max-width: 22rem; padding: 1rem 1.25rem 2rem; box-shadow: 0 0 40px rgba(0,0,0,.25); height: auto !important; border: 0; }
  #toc a { font-size: 15px; padding: .45rem 0 .45rem calc(var(--depth) * 1rem); }
  /* sheets */
  .popup, #settings, #wwpop { position: fixed !important; left: 0 !important; right: 0 !important; top: auto !important; bottom: 0 !important;
    width: auto !important; max-width: none !important; border-radius: 16px 16px 0 0 !important; border-width: 1px 0 0 !important;
    padding: 18px 20px calc(env(safe-area-inset-bottom) + 18px) !important; box-shadow: 0 -10px 40px rgba(0,0,0,.22) !important; }
  .popup::before, #settings::before, #wwpop::before { content: ""; display: block; width: 36px; height: 4px; border-radius: 2px; background: var(--line); margin: -8px auto 12px; }
  #marks { max-height: 70vh; }
  #markHere { display: block; width: 100%; padding: .7rem; margin: 0 0 .5rem; border: 1px solid var(--line); border-radius: 10px; font-size: 15px; }
  #markList .row { padding: .6rem .5rem; } #markList .snip { font-size: 15px; }
  #settings .row button { flex: 1; padding: .6rem .5rem; font-size: 15px; }
  #wwpop { font-size: 17px; line-height: 1.5; }
  #wwpop .t { font-size: 19px; } #wwpop .t span { font-size: 13px; }
  #wwpop .n { font-size: 15px; }
  #wwpop .k { margin-top: 1rem; font-size: 13px; } #wwpop .k span { display: none; }
  #wwpop .k button { flex: 1; font-size: 16px; padding: .7rem; border-radius: 10px; }
  #wwadd { position: fixed !important; left: 16px !important; right: 16px !important; top: auto !important; bottom: calc(env(safe-area-inset-bottom) + 52px) !important;
    font-size: 16px; padding: .8rem 1rem; border-radius: 12px; border: 0; background: var(--fg); color: var(--bg); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  #notes { display: none !important; }
  /* the sync state as a dot */
  #sync { font-size: 0; flex: none; }
  #sync::before { content: ""; display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: var(--muted); vertical-align: middle; }
  #sync.on::before { background: var(--tg); } #sync.off::before { background: var(--mark); }
  #sync.off::after { content: "tome closed"; font-size: 12px; margin-left: .4rem; color: var(--mark); }
  #marks > .hint { display: none; }
  #wwpop .t { color: var(--mark); }
  /* the rest of the page dims behind the contents */
  body.toc-open #frame::after { content: ""; position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 3; }
  #settings .row[data-key="size"] .cur { color: var(--muted); }
  #levelSeg, #settings [data-key="wwm"] { display: none !important; } /* no margin on a phone */
}
</style>
</head>
<body>
<div id="frame">
  <div id="bar"><span class="title">{{TITLE}}</span><span class="buttons">
    <span class="grp"><button id="tocBtn" title="contents (t)" aria-label="contents"><kbd>t</kbd><span>contents</span><svg class="ic" viewBox="0 0 24 24"><path d="M4 7h16M4 12h16M4 17h11"/></svg></button>
    <button id="findBtn" title="search (/)" aria-label="search"><kbd>/</kbd><span>search</span><svg class="ic" viewBox="0 0 24 24"><circle cx="10.5" cy="10.5" r="6"/><path d="m15 15 5 5"/></svg></button>
    <button id="marksBtn" title="bookmarks (')" aria-label="bookmarks"><kbd>'</kbd><span>bookmarks</span><svg class="ic" viewBox="0 0 24 24"><path d="M7 4h10v16l-5-4-5 4z"/></svg></button></span>
    <span class="grp"><button id="wwBtn" title="underline the words you may not know (w), fewer or more with W" aria-label="word wise"><kbd>w</kbd><span>word wise</span><b class="ic">Aa</b></button>
    <span id="levelSeg" class="seg" title="how many words: fewer or more with W" hidden><i data-l="3">few</i><i data-l="2">some</i><i data-l="1">all</i></span>
    <button id="marginBtn" title="meanings in the margin, or in popups (M)" hidden><kbd>M</kbd><span class="seg"><i data-m="1">margin</i><i data-m="0">popups</i></span></button></span>
    <span class="grp"><button id="gardenBtn" title="reading garden (ctrl+g)"><kbd>⌃g</kbd><span>garden</span></button>
    <button id="vocabBtn" title="your level, and cards to print or read on a phone (V)"><kbd>V</kbd><span>vocabulary</span></button></span>
    <span class="grp"><button id="phoneBtn" title="read on your phone, on the same Wi-Fi (P)" aria-label="read on your phone"><kbd>P</kbd><span>phone</span></button>
    <button id="gear" title="theme and font (,)" aria-label="settings"><kbd>,</kbd><span>settings</span><svg class="ic" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8"/><path d="M12 4a8 8 0 0 0 0 16z" fill="currentColor"/></svg></button></span></span></div>
  <nav id="toc">{{TOC}}</nav>
  <div id="page"><div id="book"></div><div id="notes"></div></div>
  <div id="status"><span><span id="where"></span><span id="find"><span>/</span><input id="q" autocomplete="off" spellcheck="false"><span id="count"></span></span><span id="note"></span></span><span id="sync"></span></div>
</div>
<div id="wwpop"></div><button id="wwadd">+ add to card</button>
<div id="phonePop" class="popup"><h2>read on your phone</h2><div class="qr"></div><p class="url"></p>
  <p class="hint">scan with the camera, on the same Wi-Fi · it follows tome: same page, bookmarks and word wise · tome must stay open</p></div>
<div id="marks" class="popup"><h2>bookmarks</h2><button id="markHere">+ bookmark this page</button><div id="markList"></div>
  <p class="hint">B bookmarks the paragraph at the top · or click the left margin next to a paragraph</p></div>
<div id="garden"><div class="wrap">
  <header><span><b>garden</b><span class="summary"></span></span><button class="close" title="close (esc)">esc ×</button></header>
  <div class="body"></div>
  <div class="foot"><div class="legend"></div>
    <div class="row2"><span class="detail"></span><span class="goal">goal <span class="goalv"></span><button data-goal="-5" title="lower the goal (-)">−</button><button data-goal="5" title="raise the goal (+)">+</button></span></div></div>
</div></div>
<div id="settings">
  <h2>theme</h2><div class="row" data-key="theme"><button data-v="terminal">terminal</button><button data-v="paper">paper</button><button data-v="night">night</button></div>
  <h2>font</h2><div class="row" data-key="font"><button data-v="mono">mono</button><button data-v="serif">serif</button><button data-v="sans">sans</button></div>
  <h2>size</h2><div class="row" data-key="size"><button data-v="-1" title="smaller">A−</button><button data-v="0" class="cur"></button><button data-v="1" title="bigger">A+</button></div>
  <h2>word wise</h2><div class="row" data-key="ww"><button data-v="0">off</button><button data-v="3" title="only the rarest words">few</button><button data-v="2">some</button><button data-v="1" title="every word you may not know">all</button></div>
  <div class="row" data-key="wwm"><button data-v="1">in the margin</button><button data-v="0">in popups</button></div>
</div>
<script>
const data = {{DATA}};
const THEMES = {
  paper: { bg: "#f6f1e7", fg: "#2e2a24", muted: "#8a8170", line: "#e3dccd", h1: "#7d3c6b", h2: "#2f5d8a", h3: "#2f7a7a", accent: "#2f5d8a",
           kw: "#2f5d8a", str: "#4f7a2a", num: "#2f7a7a", type: "#7d3c6b", mark: "#b5442f", dark: false,
           tg: "#5f8f3e", tl: "#8bbf5a", tt: "#8a6240", tf: "#d77a9b", tr: "#c9473a", td: "#d8cfbd" },
  night: { bg: "#1d1c1a", fg: "#d6cebd", muted: "#8a8373", line: "#34322d", h1: "#c792b8", h2: "#8fb3d9", h3: "#86c1b9", accent: "#8fb3d9",
           kw: "#8fb3d9", str: "#a9c98a", num: "#86c1b9", type: "#c792b8", mark: "#e07a64", dark: true,
           tg: "#7fb069", tl: "#a8d672", tt: "#b58a5a", tf: "#f28fad", tr: "#f0645a", td: "#3a3833" },
};
const FONTS = {
  mono:  { font: '"SF Mono", Menlo, Monaco, "Cascadia Mono", Consolas, monospace', size: 16, measure: "72ch" },
  serif: { font: 'Literata, Georgia, "Times New Roman", serif', size: 18, measure: "680px" },
  sans:  { font: '"Be Vietnam Pro", system-ui, -apple-system, "Segoe UI", sans-serif', size: 17, measure: "680px" },
};
const store = { get(k, d) { try { return localStorage.getItem("tome." + k) || d; } catch { return d; } },
                set(k, v) { try { localStorage.setItem("tome." + k, v); } catch {} } };

// a phone: the whole screen, sheets, touch (the CSS has the same query)
const phoneUI = matchMedia("(max-width: 700px)");
const isPhone = () => phoneUI.matches;
const page = document.getElementById("page");
const host = document.getElementById("book");
const root = host.attachShadow({ mode: "open" });
const base = document.createElement("style");
base.textContent = ` + "`" + `
:host { display: block; font-family: var(--font); font-size: var(--size); line-height: 1.7; color: var(--fg); }
img, svg, video { max-width: 100%; height: auto; max-height: calc(var(--frame-h) - 2rem); object-fit: contain; }
pre { white-space: pre-wrap; overflow-wrap: anywhere; font-size: .85em; }
table { max-width: 100%; display: block; overflow-x: auto; }
.tome-chapter { padding-bottom: 4rem; }
[id] { scroll-margin-top: 1rem; }
::highlight(tome-hit) { background: color-mix(in srgb, var(--accent) 22%, transparent); }
::highlight(tome-cur) { background: var(--accent); color: var(--bg); }
.tome-bm, .tome-hover { position: relative; }
/* a ribbon in the margin, at the first line */
:is(.tome-bm, .tome-hover)::before { content: ""; position: absolute; left: calc(-1.5rem - var(--bm-x, 0px)); top: calc((1lh - 14px) / 2);
  width: 8px; height: 14px; background: var(--mark); clip-path: polygon(0 0, 100% 0, 100% 100%, 50% 72%, 0 100%); transition: opacity .15s; }
/* the paragraph under the mouse shows a faint one where a click bookmarks it */
.tome-hover:not(.tome-bm)::before { background: var(--muted); opacity: .3; }
.tome-hover.tome-edge:not(.tome-bm)::before { background: var(--mark); opacity: .75; }
.tome-bm.tome-edge::before { opacity: .35; } /* fading: a click removes it */
` + "`" + `;
root.appendChild(base);
for (const href of data.sheets) { const l = document.createElement("link"); l.rel = "stylesheet"; l.href = href; root.appendChild(l); }
for (const css of data.inline) { const s = document.createElement("style"); s.textContent = css; root.appendChild(s); }
// after the book's CSS: the reading font and theme colors win, like in tome
const theme = document.createElement("style");
theme.textContent = ` + "`" + `
/* in a layer: important rules in a layer beat the book's own important
   rules, however specific, so its black text can't hide on a dark theme */
@layer tome {
/* :where() keeps this at :host specificity so the colors below win */
:host :where(*:not(img, svg, svg *)) { color: inherit !important; background-color: transparent !important; border-color: var(--line) !important; }
:host :where(p, li, dd, blockquote, div, span, td, th) { font-family: var(--font) !important; }
:host h1 { color: var(--h1) !important; } :host h2 { color: var(--h2) !important; } :host :is(h3, h4, h5, h6) { color: var(--h3) !important; }
:host a { color: var(--accent) !important; }
:host :is(code, kbd, samp, tt) { color: var(--str) !important; font-family: "SF Mono", Menlo, monospace !important; }
:host :is(pre, pre *) { font-family: "SF Mono", Menlo, monospace !important; }
:host :is(pre code, pre code *) { color: inherit !important; }
:host :is(.k, .kd, .kn, .kr, .kp, .kc, .kv) { color: var(--kw) !important; } :host :is(.kt, .nc, .nb) { color: var(--type) !important; }
:host :is(.s, .s1, .s2, .sb, .sc, .sd, .se, .sh, .si, .sx, .sr, .ss) { color: var(--str) !important; }
:host :is(.m, .mi, .mf, .mh, .mo, .il) { color: var(--num) !important; }
:host :is(.c, .c1, .cm, .cs, .ch, .cp) { color: var(--muted) !important; font-style: italic; }
:host(.dark) img { background: #fff; }
/* Word Wise: the words the reader may not know */
:host .tome-ww { text-decoration: underline dashed !important; text-decoration-color: color-mix(in srgb, var(--muted) 75%, transparent) !important;
  text-decoration-thickness: 1px !important; text-underline-offset: .25em; cursor: pointer; }
:host .tome-ww:hover, :host .tome-ww.tome-ww-on { text-decoration-color: var(--accent) !important; }
/* a narrow column: no gaps from justified lines */
@media (max-width: 700px) { :host :where(p, li, dd, blockquote, div) { text-align: start !important; hyphens: auto; -webkit-hyphens: auto; } }
/* a heading that links back to the contents keeps the heading's color */
:host :is(h1, h2, h3, h4, h5, h6) a { color: inherit !important; }
}
` + "`" + `;
const content = document.createElement("div");
content.innerHTML = data.html;
root.appendChild(content);
root.appendChild(theme);

// ---- theme and font
function apply() {
  const tname = store.get("theme", "terminal");
  const t = tname === "terminal" ? (data.terminal || (matchMedia("(prefers-color-scheme: dark)").matches ? THEMES.night : THEMES.paper)) : THEMES[tname];
  for (const [k, v] of Object.entries(t)) if (k !== "dark") document.documentElement.style.setProperty("--" + k, v);
  host.classList.toggle("dark", !!t.dark);
  document.querySelector('meta[name="theme-color"]').content = t.bg;
  const f = FONTS[store.get("font", "serif")];
  document.documentElement.style.setProperty("--font", f.font);
  const step = +store.get("size", "0") || 0;
  document.documentElement.style.setProperty("--size", Math.round(f.size * (1 + step / 10)) + "px");
  document.querySelector('#settings [data-key="size"] .cur').textContent = (100 + step * 10) + "%";
  document.documentElement.style.setProperty("--measure", f.measure);
  for (const row of document.querySelectorAll("#settings .row"))
    if (!["size", "ww", "wwm"].includes(row.dataset.key)) for (const b of row.children) b.classList.toggle("on", b.dataset.v === store.get(row.dataset.key, row.dataset.key === "theme" ? "terminal" : "serif"));
  layout();
  placeMarks();
  if (vocab && vocab.margin) buildNotes(); // the measure may have changed
}
// the reading frame: at most data.lines lines tall, like tome's
let lineH = 32;
function layout() {
  const size = parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--size")) || 19;
  lineH = size * 1.7;
  if (isPhone()) { // the page scrolls, as tall as the screen allows
    page.style.height = document.getElementById("toc").style.height = "";
    document.documentElement.style.setProperty("--frame-h", (innerHeight - 140) + "px");
    return;
  }
  const room = innerHeight - 190;
  const lines = Math.max(8, Math.min(data.lines, Math.floor(room / lineH)));
  const h = Math.round(lines * lineH);
  page.style.height = h + "px";
  document.getElementById("toc").style.height = h + "px";
  document.documentElement.style.setProperty("--frame-h", h + "px");
}
const gear = document.getElementById("gear"), settings = document.getElementById("settings");
gear.addEventListener("click", e => {
  e.stopPropagation();
  const r = gear.getBoundingClientRect();
  settings.style.top = (r.bottom + 8) + "px";
  settings.style.right = (innerWidth - r.right) + "px";
  settings.classList.toggle("open");
});
settings.addEventListener("click", e => {
  e.stopPropagation();
  const b = e.target.closest("button"); if (!b) return;
  const key = b.parentElement.dataset.key;
  if (key === "ww" || key === "wwm") { // tome keeps these, and says back
    if (!vocab) { note("word wise needs tome running"); return; }
    if (key === "ww") wwSet(b.dataset.v !== "0", b.dataset.v === "0" ? vocab.level : +b.dataset.v);
    else wwSet(true, vocab.level, b.dataset.v === "1");
    return;
  }
  if (key === "size") { // steps of 10%, from 70% to 160%
    const n = Math.max(-3, Math.min(6, +store.get("size", "0") + +b.dataset.v));
    store.set("size", String(b.dataset.v === "0" ? 0 : n)); apply(); return;
  }
  store.set(b.parentElement.dataset.key, b.dataset.v); apply();
});
document.addEventListener("click", () => settings.classList.remove("open"));
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", apply);
phoneUI.addEventListener("change", apply);
addEventListener("resize", layout);

// ---- contents
function toggleTOC() {
  if (innerWidth <= 900) {
    document.documentElement.style.setProperty("--bar-h", document.getElementById("bar").getBoundingClientRect().bottom + "px");
    document.body.classList.toggle("toc-open");
    const cur = document.querySelector("#toc a.current");
    if (cur) cur.scrollIntoView({ block: "center" }); // where you are, not the cover
  }
  else document.body.classList.toggle("no-toc");
  store.set("toc", document.body.classList.contains("no-toc") ? "hidden" : "shown");
  if (vocab && vocab.margin) { buildNotes(); status(); } // the margin may fit now
}
if (store.get("toc", "shown") === "hidden") document.body.classList.add("no-toc");
document.getElementById("tocBtn").addEventListener("click", e => { e.stopPropagation(); toggleTOC(); });
// the drawer closes on a tap beside it, and the page stays where it was
document.addEventListener("click", e => {
  if (document.body.classList.contains("toc-open") && !e.target.closest("#toc")) { e.stopPropagation(); e.preventDefault(); document.body.classList.remove("toc-open"); }
}, true);
const links = [...document.querySelectorAll("#toc a")];
const targets = links.map(a => root.getElementById(a.dataset.target));
document.getElementById("toc").addEventListener("click", e => {
  const a = e.target.closest("a"); if (!a) return;
  e.preventDefault(); go(a.dataset.target); document.body.classList.remove("toc-open");
});
root.addEventListener("click", e => {
  const a = e.target.closest("a[href^='#']"); if (!a) return;
  e.preventDefault(); go(a.getAttribute("href").slice(1));
});
function go(id) { const el = root.getElementById(id); if (el) page.scrollTop += el.getBoundingClientRect().top - page.getBoundingClientRect().top - 8; }

// ---- status: chapter and progress, and the contents entry being read
function status() {
  const top = page.getBoundingClientRect().top + 24;
  let cur = -1;
  for (let i = 0; i < targets.length; i++) { const el = targets[i]; if (el && el.getBoundingClientRect().top <= top) cur = i; }
  links.forEach((a, i) => a.classList.toggle("current", i === cur));
  if (cur >= 0) {
    const a = links[cur], box = document.getElementById("toc");
    if (a.offsetTop < box.scrollTop || a.offsetTop > box.scrollTop + box.clientHeight - 40) box.scrollTop = a.offsetTop - box.clientHeight / 3;
  }
  const max = page.scrollHeight - page.clientHeight;
  const pct = max > 0 ? Math.round(100 * page.scrollTop / max) : 100;
  document.getElementById("where").textContent = (cur >= 0 ? links[cur].textContent + " · " : "") + pct + "%" +
    (gardenView && !isPhone() ? " · " + gardenView.today : "") + (vocab && vocab.on ? " · ww " + wwLevels[vocab.level] + (vocab.margin && !isPhone() ? (marginNarrow ? " · too narrow for the margin" + (document.body.classList.contains("no-toc") ? "" : ", t hides the contents") : " · margin") : "") : "");
}

// ---- keys, like tome: pages turn by the whole frame
addEventListener("keydown", e => {
  if (e.metaKey || e.ctrlKey || e.altKey) return;
  const step = { " ": 1, PageDown: 1, ArrowRight: 1, l: 1, b: -1, PageUp: -1, ArrowLeft: -1, h: -1 }[e.key];
  if (step) { e.preventDefault(); page.scrollTop += step * (page.clientHeight - (page.clientHeight % lineH)); return; }
  const line = { j: 1, ArrowDown: 1, k: -1, ArrowUp: -1 }[e.key];
  if (line) { e.preventDefault(); page.scrollTop += line * lineH; return; }
  if (e.key === "g" || e.key === "Home") { e.preventDefault(); page.scrollTop = 0; }
  if (e.key === "G" || e.key === "End") { e.preventDefault(); page.scrollTop = page.scrollHeight; }
  if (e.key === "t") toggleTOC();
  if (e.key === "Escape") { settings.classList.remove("open"); document.body.classList.remove("toc-open"); }
});

// ---- sync with tome: positions are (chapter, block), the same unit tome
// saves; elements that start a block carry data-tb
const sections = [...root.querySelectorAll("section.tome-chapter")];
// blockAt is the block at the top of the frame: the last element, in
// document order, that starts at or above that line. Containers start
// before their children, so nested elements resolve to the innermost one.
function blockAt() {
  const top = page.getBoundingClientRect().top + 8;
  for (const sec of sections) {
    if (sec.getBoundingClientRect().bottom <= top) continue;
    let best = null;
    for (const el of sec.querySelectorAll("[data-tb]")) {
      if (el.getBoundingClientRect().top > top) break;
      best = el;
    }
    return { c: +sec.id.slice(1), b: best ? +best.dataset.tb : 0 };
  }
  return null;
}
function showBlock(c, b) {
  const sec = root.getElementById("c" + c); if (!sec) return;
  let target = sec;
  for (const el of sec.querySelectorAll("[data-tb]")) { if (+el.dataset.tb <= b) target = el; else break; }
  page.scrollTop += target.getBoundingClientRect().top - page.getBoundingClientRect().top;
}
let quietUntil = 0, sent = "", timer = 0;
page.addEventListener("scroll", () => {
  requestAnimationFrame(status);
  if (Date.now() < quietUntil) return; // our own jump, don't echo it back
  clearTimeout(timer);
  timer = setTimeout(() => {
    const p = blockAt(); if (!p) return;
    const key = p.c + "," + p.b; if (key === sent) return;
    sent = key;
    fetch(data.base + "pos?c=" + p.c + "&b=" + p.b).catch(() => {});
  }, 120);
}, { passive: true });
function jump(c, b) { quietUntil = Date.now() + 400; sent = c + "," + b; showBlock(c, b); }
function connect() {
  const es = new EventSource(data.base + "events");
  const label = document.getElementById("sync");
  es.addEventListener("open", () => { label.textContent = "synced with tome"; label.className = "on"; });
  es.addEventListener("pos", e => { const [c, b] = e.data.split(",").map(Number); jump(c, b); });
  es.addEventListener("book", () => location.reload());
  es.addEventListener("bookmarks", e => {
    const before = marks ? marks.length : null;
    marks = JSON.parse(e.data);
    renderMarks();
    if (before !== null && before !== marks.length) note(marks.length > before ? "bookmarked" : "bookmark removed");
  });
  es.addEventListener("vocab", e => { vocab = JSON.parse(e.data); applyVocab(); });
  es.addEventListener("garden", e => { gardenView = JSON.parse(e.data); status(); if (gardenEl.classList.contains("open")) renderGarden(); });
  es.addEventListener("error", () => { label.textContent = "tome closed"; label.className = "off"; });
}

// ---- status notes
let noteTimer = 0;
function note(msg) {
  const el = document.getElementById("note"); el.textContent = msg;
  clearTimeout(noteTimer); noteTimer = setTimeout(() => { el.textContent = ""; }, 2500);
}

// ---- bookmarks, shared with tome (tome stores them; the page shows and toggles)
let marks = null;
function elementFor(c, b) {
  const sec = root.getElementById("c" + c); if (!sec) return null;
  let target = null;
  for (const el of sec.querySelectorAll("[data-tb]")) { if (+el.dataset.tb <= b) target = el; else break; }
  return target;
}
function chapterOf(el) {
  let title = "";
  for (let i = 0; i < targets.length; i++) {
    const t = targets[i];
    if (t && (t === el || t.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING)) title = links[i].textContent;
  }
  return title;
}
// ribbons sit in the margin left of the column, wherever the book indents
// the element itself
function placeMark(el) {
  const left = page.getBoundingClientRect().left + parseFloat(getComputedStyle(page).paddingLeft);
  el.style.setProperty("--bm-x", (el.getBoundingClientRect().left - left) + "px");
}
function placeMarks() { for (const el of root.querySelectorAll(".tome-bm")) placeMark(el); }
addEventListener("resize", placeMarks);

function renderMarks() {
  for (const el of root.querySelectorAll(".tome-bm")) el.classList.remove("tome-bm");
  for (const [c, b] of marks) { const el = elementFor(c, b); if (el) el.classList.add("tome-bm"); }
  placeMarks();
  const list = document.getElementById("markList");
  list.innerHTML = "";
  if (!marks.length) { list.innerHTML = '<p class="hint">no bookmarks yet</p>'; return; }
  marks.forEach(([c, b]) => {
    const el = elementFor(c, b);
    const row = document.createElement("div"); row.className = "row";
    const text = document.createElement("span");
    const ch = document.createElement("span"); ch.className = "ch"; ch.textContent = el ? chapterOf(el) : "";
    const sn = document.createElement("span"); sn.className = "snip";
    sn.textContent = el ? el.textContent.trim().replace(/\s+/g, " ").slice(0, 90) : c + ":" + b;
    text.append(ch, sn);
    const del = document.createElement("button"); del.className = "del"; del.textContent = "×"; del.title = "delete";
    del.addEventListener("click", e => { e.stopPropagation(); toggleMark(c, b); });
    row.append(text, del);
    row.addEventListener("click", () => { closePopups(); jump(c, b); report(); });
    list.append(row);
  });
}
function toggleMark(c, b) { fetch(data.base + "bookmark?c=" + c + "&b=" + b, { method: "POST" }).catch(() => note("tome isn't running")); }
function report() { setTimeout(() => { const p = blockAt(); if (p) fetch(data.base + "pos?c=" + p.c + "&b=" + p.b).catch(() => {}); }, 50); }
// a click in the left margin toggles the paragraph next to it, like tome
function marginBlock(e) {
  const box = host.getBoundingClientRect(), edge = e.clientX < box.left;
  const el = root.elementFromPoint(edge ? box.left + 12 : e.clientX, e.clientY);
  return { blk: el && el.closest("[data-tb]"), edge };
}
page.addEventListener("click", e => {
  if (isPhone()) return; // a tap by the edge is only a tap
  const { blk, edge } = marginBlock(e); if (!edge || !blk) return;
  toggleMark(+blk.closest("section").id.slice(1), +blk.dataset.tb);
});
// hovering shows where that click goes: a faint ribbon beside the paragraph,
// stronger with a pointer once the mouse is in the margin
let hovered = null;
function hover(blk, edge) {
  if (hovered !== blk) {
    if (hovered) hovered.classList.remove("tome-hover", "tome-edge");
    hovered = blk;
    if (blk) { blk.classList.add("tome-hover"); placeMark(blk); }
  }
  if (blk) blk.classList.toggle("tome-edge", edge);
  const on = !!blk && edge;
  page.style.cursor = on ? "pointer" : "";
  page.title = on ? (blk.classList.contains("tome-bm") ? "remove bookmark" : "bookmark this paragraph (B)") : "";
}
page.addEventListener("mousemove", e => { if (!isPhone()) { const { blk, edge } = marginBlock(e); hover(blk, edge); } });
page.addEventListener("mouseleave", () => hover(null, false));
function openPopup(id, button) {
  const pop = document.getElementById(id), r = document.getElementById(button).getBoundingClientRect();
  const wasOpen = pop.classList.contains("open");
  closePopups();
  if (wasOpen) return;
  pop.style.top = (r.bottom + 8) + "px"; pop.style.right = (innerWidth - r.right) + "px";
  pop.classList.add("open");
}
function closePopups() { for (const p of document.querySelectorAll(".popup, #settings")) p.classList.remove("open"); }
document.getElementById("marksBtn").addEventListener("click", e => { e.stopPropagation(); openPopup("marks", "marksBtn"); });
document.getElementById("marks").addEventListener("click", e => e.stopPropagation());
document.getElementById("markHere").addEventListener("click", () => {
  const p = blockAt(); if (!p) return;
  closePopups(); toggleMark(p.c, p.b);
});
// the QR code of this page on the local network, for a phone
document.getElementById("phoneBtn").addEventListener("click", async e => {
  e.stopPropagation();
  const pop = document.getElementById("phonePop");
  if (pop.classList.contains("open")) { closePopups(); return; }
  try {
    const r = await fetch(data.base + "phone", { method: "POST" });
    if (!r.ok) throw new Error(await r.text());
    const ph = await r.json();
    pop.querySelector(".qr").innerHTML = ph.svg;
    pop.querySelector(".url").textContent = ph.url;
    openPopup("phonePop", "phoneBtn");
  } catch (err) { note(err.message.trim() || "tome isn't running"); }
});
document.getElementById("phonePop").addEventListener("click", e => e.stopPropagation());
document.addEventListener("click", closePopups);

// ---- search, "smart accent" like tome: no accents typed = accents ignored
const hasHL = typeof Highlight !== "undefined" && CSS.highlights;
let hits = [], cur = -1, index = null;
function fold(s, keepMarks) {
  s = s.normalize("NFD").toLowerCase();
  if (!keepMarks) s = s.replace(/[̀-ͯ]/g, "").replace(/đ/g, "d");
  return s;
}
// one string for the whole book, each character mapped back to its text node
function buildIndex(keepMarks) {
  const chars = [], nodes = [], offs = [];
  const walker = document.createTreeWalker(content, NodeFilter.SHOW_TEXT);
  let prevBlock = null, lastSpace = true;
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const blk = n.parentElement && n.parentElement.closest("p, li, h1, h2, h3, h4, h5, h6, pre, td, th, div, blockquote, figcaption, dt, dd");
    if (blk !== prevBlock && !lastSpace) { chars.push(" "); nodes.push(n); offs.push(0); lastSpace = true; }
    prevBlock = blk;
    const t = n.data;
    for (let i = 0; i < t.length; i++) {
      if (/\s/.test(t[i])) { if (!lastSpace) { chars.push(" "); nodes.push(n); offs.push(i); lastSpace = true; } continue; }
      for (const f of fold(t[i], keepMarks)) { chars.push(f); nodes.push(n); offs.push(i); }
      lastSpace = false;
    }
  }
  return { text: chars.join(""), nodes, offs, keep: keepMarks };
}
function search(text) {
  text = text.trim().replace(/\s+/g, " ");
  hits = []; cur = -1;
  if (text) {
    const keep = fold(text, true) !== fold(text, false);
    if (!index || index.keep !== keep) index = buildIndex(keep);
    const needle = fold(text, keep);
    for (let at = index.text.indexOf(needle); at >= 0 && hits.length < 3000; at = index.text.indexOf(needle, at + needle.length)) {
      const end = at + needle.length - 1, r = document.createRange();
      r.setStart(index.nodes[at], index.offs[at]);
      r.setEnd(index.nodes[end], Math.min(index.nodes[end].data.length, index.offs[end] + 1));
      hits.push(r);
    }
  }
  if (hasHL) CSS.highlights.set("tome-hit", new Highlight(...hits));
  // start from the first hit at or after the top of the frame
  const top = page.getBoundingClientRect().top;
  cur = hits.findIndex(r => r.getBoundingClientRect().top >= top - 2);
  if (cur < 0 && hits.length) cur = 0;
  showHit();
}
function showHit() {
  const count = document.getElementById("count");
  if (!hits.length) { count.textContent = q.value.trim() ? "no matches" : ""; if (hasHL) CSS.highlights.delete("tome-cur"); return; }
  count.textContent = (cur + 1) + "/" + hits.length;
  const r = hits[cur];
  if (hasHL) CSS.highlights.set("tome-cur", new Highlight(r));
  const rect = r.getBoundingClientRect(), box = page.getBoundingClientRect();
  if (rect.top < box.top || rect.bottom > box.bottom) page.scrollTop += rect.top - box.top - box.height / 3;
}
function step(d) { if (!hits.length) return; cur = (cur + d + hits.length) % hits.length; showHit(); }
const q = document.getElementById("q");
function openFind() { document.body.classList.add("finding"); q.focus(); q.select(); }
function closeFind() {
  document.body.classList.remove("finding"); q.value = ""; hits = []; cur = -1; q.blur();
  document.getElementById("count").textContent = "";
  if (hasHL) { CSS.highlights.delete("tome-hit"); CSS.highlights.delete("tome-cur"); }
}
let typing = 0;
q.addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(() => search(q.value), 150); });
q.addEventListener("keydown", e => {
  e.stopPropagation();
  if (e.key === "Enter") { e.preventDefault(); if (!hits.length) search(q.value); else step(e.shiftKey ? -1 : 1); }
  if (e.key === "Escape") { e.preventDefault(); closeFind(); }
});
document.getElementById("findBtn").addEventListener("click", e => { e.stopPropagation(); openFind(); });

// keys for search and bookmarks (the page keys above handle paging)
addEventListener("keydown", e => {
  if (e.metaKey || e.ctrlKey || e.altKey || e.target === q) return;
  if (e.key === "/") { e.preventDefault(); openFind(); }
  else if (e.key === "n" && hits.length) step(1);
  else if (e.key === "N" && hits.length) step(-1);
  else if (e.key === "B") { const p = blockAt(); if (p) toggleMark(p.c, p.b); }
  else if (e.key === "'") { e.preventDefault(); openPopup("marks", "marksBtn"); }
  else if (e.key === ",") gear.click();
  else if (e.key === "P") document.getElementById("phoneBtn").click();
  else if (e.key === "Escape") { closePopups(); if (hits.length || document.body.classList.contains("finding")) closeFind(); }
});

// ---- the reading garden: tome sends the days, the page draws the trees
const gardenEl = document.getElementById("garden");
let gardenView = null, gardenSel = null;
const PIXEL = { g: "--tg", L: "--tl", T: "--tt", F: "--tf", R: "--tr", d: "--td" };
function treeSVG(level) {
  const grid = data.garden.grids[level];
  let r = "";
  grid.forEach((row, y) => { for (let x = 0; x < row.length; x++) {
    const v = PIXEL[row[x]];
    if (v) r += '<rect x="' + x + '" y="' + y + '" width="1" height="1" fill="var(' + v + ')"/>';
  } });
  return '<svg viewBox="0 0 9 10" aria-hidden="true">' + r + "</svg>";
}
const dotSVG = '<svg viewBox="0 0 9 10" aria-hidden="true"><rect x="4" y="9" width="1" height="1" fill="var(--muted)"/></svg>';
function esc(s) { return String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]); }
function renderGarden() {
  const v = gardenView;
  if (!v) { gardenEl.querySelector(".body").innerHTML = '<p class="empty">waiting for tome…</p>'; return; }
  gardenEl.querySelector(".summary").textContent = "♣ " + v.summary;
  let h = "";
  for (const m of v.months) {
    h += "<h3>" + esc(m.name) + " <span>· " + esc(m.stats) + "</span></h3>";
    for (const w of m.weeks) {
      h += '<div class="week">';
      for (const d of w) {
        if (gardenSel === null && d.today) gardenSel = d.key;
        h += '<div class="day' + (d.future ? " future" : "") + (d.key === gardenSel ? " sel" : "") + '" data-key="' + d.key + '" title="' + esc(d.detail) + '">' +
          (d.future ? dotSVG : treeSVG(d.level)) + '<span class="lbl">' + esc(d.label) + '</span><span class="mins">' + esc(d.mins) + "</span></div>";
      }
      h += "</div>";
    }
  }
  if (v.empty) h += '<p class="empty">read a book and your first tree grows here</p>';
  gardenEl.querySelector(".body").innerHTML = h;
  gardenEl.querySelector(".legend").innerHTML = v.legend.map(l => "<div>" + treeSVG(l.level) + esc(l.label) + "</div>").join("");
  gardenEl.querySelector(".goalv").textContent = v.goal + "m/day";
  let detail = "";
  for (const m of v.months) for (const w of m.weeks) for (const d of w) if (d.key === gardenSel) detail = d.detail;
  gardenEl.querySelector(".detail").textContent = detail;
}
function openGarden() {
  closePopups();
  gardenEl.classList.add("open");
  renderGarden();
  const sel = gardenEl.querySelector(".day.sel");
  if (sel) sel.scrollIntoView({ block: "center" });
}
function closeGarden() { gardenEl.classList.remove("open"); }
gardenEl.addEventListener("click", e => {
  const d = e.target.closest(".day");
  if (d && !d.classList.contains("future")) { gardenSel = d.dataset.key; renderGarden(); }
  const b = e.target.closest("button[data-goal]");
  if (b && gardenView) {
    const m = Math.max(5, Math.min(120, gardenView.goal + +b.dataset.goal));
    fetch(data.base + "goal?m=" + m, { method: "POST" }).catch(() => note("tome isn't running"));
  }
  if (e.target.closest(".close")) closeGarden();
});
document.getElementById("gardenBtn").addEventListener("click", e => { e.stopPropagation(); openGarden(); });
// days on screen, oldest first, for arrow keys
function gardenMove(n) {
  const keys = [];
  for (const m of gardenView.months) for (const w of m.weeks) for (const d of w) if (!d.future) keys.push(d.key);
  const i = keys.indexOf(gardenSel);
  if (i < 0) return;
  gardenSel = keys[Math.max(0, Math.min(keys.length - 1, i + n))];
  renderGarden();
  const sel = gardenEl.querySelector(".day.sel");
  if (sel) sel.scrollIntoView({ block: "nearest" });
}
addEventListener("keydown", e => {
  if (e.ctrlKey && e.key === "g") { e.preventDefault(); gardenEl.classList.contains("open") ? closeGarden() : openGarden(); return; }
  if (!gardenEl.classList.contains("open")) return;
  e.stopImmediatePropagation();
  if (e.key === "Escape" || e.key === "q") closeGarden();
  else if (!gardenView) return;
  else if (e.key === "ArrowLeft" || e.key === "h") gardenMove(-1);
  else if (e.key === "ArrowRight" || e.key === "l") gardenMove(1);
  else if (e.key === "ArrowUp") { e.preventDefault(); gardenMove(-7); }
  else if (e.key === "ArrowDown") { e.preventDefault(); gardenMove(7); }
  else if (e.key === "+" || e.key === "=") gardenEl.querySelector('[data-goal="5"]').click();
  else if (e.key === "-") gardenEl.querySelector('[data-goal="-5"]').click();
}, true);

// reading here counts in tome even without scrolling: tell it, at most
// every 20 seconds, that someone is at the page
let lastActive = 0;
function active() {
  const now = Date.now();
  if (document.visibilityState !== "visible" || now - lastActive < 20000) return;
  lastActive = now;
  fetch(data.base + "active", { method: "POST" }).catch(() => {});
}
for (const ev of ["keydown", "wheel", "mousemove", "pointerdown", "touchstart"]) addEventListener(ev, active, { passive: true });

// ---- Word Wise: tome sends each chapter's card; hard words get a dashed
// underline and a click shows the meaning. Ticks and additions go to tome.
var vocab = null, wwOpen = null, marginNarrow = false; // var: status() runs before this line does
const wwLevels = { 3: "few", 2: "some", 1: "all" };
function wwFold(s) { return s.toLowerCase().replace(/[’‘ʼ]/g, "'").replace(/[“”]/g, '"').replace(/[–—]/g, "-"); }
function wwClear() {
  for (const sp of [...root.querySelectorAll(".tome-ww")]) {
    const parent = sp.parentNode;
    parent.replaceChild(document.createTextNode(sp.textContent), sp);
    parent.normalize();
  }
}
// wwWrap underlines a chapter's items, in reading order, at word boundaries
function wwWrap(sec, items) {
  // the chapter's text as one string, white space collapsed, each
  // character mapped back to its text node, blocks kept apart by a space
  const chars = [], nodes = [], offs = [];
  const walker = document.createTreeWalker(sec, NodeFilter.SHOW_TEXT);
  let prevBlock = null;
  const space = (n, i) => { if (chars.length && chars[chars.length - 1] !== " ") { chars.push(" "); nodes.push(n); offs.push(i); } };
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const blk = n.parentElement && n.parentElement.closest("p, li, h1, h2, h3, h4, h5, h6, pre, td, th, div, blockquote, figcaption, dt, dd");
    if (blk !== prevBlock) space(n, 0);
    prevBlock = blk;
    const t = n.data;
    for (let i = 0; i < t.length; i++) {
      if (/\s/.test(t[i])) space(n, i);
      else { chars.push(wwFold(t[i])); nodes.push(n); offs.push(i); }
    }
  }
  const hay = chars.join(""), isWord = c => /[\p{L}\p{N}]/u.test(c || "");
  const found = [];
  let from = 0;
  for (const [k, it] of items.entries()) {
    const key = wwFold(it.text.trim()).replace(/\s+/g, " ");
    if (!key) continue;
    const at = start => {
      for (let i = hay.indexOf(key, start); i >= 0; i = hay.indexOf(key, i + 1)) {
        const okStart = !(isWord(hay[i - 1]) && isWord(hay[i]));
        const okEnd = !(isWord(hay[i + key.length - 1]) && isWord(hay[i + key.length]));
        if (okStart && okEnd) return i;
      }
      return -1;
    };
    let i = at(from);
    if (i < 0) i = at(0);
    if (i < 0) continue;
    found.push([i, i + key.length, k]);
    from = i + key.length;
  }
  // wrap from the end so earlier offsets stay valid
  found.sort((a, b) => b[0] - a[0]);
  for (const [s, e, k] of found) {
    // the pieces of the match, one per text node, last first
    const pieces = [];
    for (let i = s; i < e; i++) {
      const last = pieces[pieces.length - 1];
      if (last && last.node === nodes[i]) last.end = offs[i] + 1;
      else pieces.push({ node: nodes[i], start: offs[i], end: offs[i] + 1 });
    }
    for (const p of pieces.reverse()) {
      if (p.end > p.node.data.length) p.end = p.node.data.length;
      if (p.start >= p.end) continue;
      const mid = p.node.splitText(p.start);
      mid.splitText(p.end - p.start);
      const sp = document.createElement("span");
      sp.className = "tome-ww"; sp.dataset.k = k;
      mid.parentNode.replaceChild(sp, mid);
      sp.appendChild(mid);
    }
  }
}
function applyVocab() {
  wwClose();
  const y = page.scrollTop;
  wwClear();
  index = null; // search reads the text nodes again
  if (vocab && vocab.on) {
    for (const [spine, items] of Object.entries(vocab.chapters || {})) {
      const sec = root.getElementById("c" + spine);
      if (sec) wwWrap(sec, items.filter(it => !it.known && (it.added || it.level >= vocab.level)).map(it => it));
    }
  }
  buildNotes();
  page.scrollTop = y;
  status();
  const btn = document.getElementById("wwBtn");
  btn.classList.toggle("on", !!(vocab && vocab.on));
  const mb = document.getElementById("marginBtn");
  mb.hidden = !(vocab && vocab.on);
  for (const i of mb.querySelectorAll(".seg i")) i.classList.toggle("on", (i.dataset.m === "1") === !!(vocab && vocab.margin));
  const ls = document.getElementById("levelSeg");
  ls.hidden = !(vocab && vocab.on);
  for (const i of ls.children) i.classList.toggle("on", vocab && +i.dataset.l === vocab.level);
  // and the same in the settings
  for (const b of document.querySelectorAll('#settings [data-key="ww"] button')) b.classList.toggle("on", !!vocab && (vocab.on ? +b.dataset.v === vocab.level : b.dataset.v === "0"));
  for (const b of document.querySelectorAll('#settings [data-key="wwm"] button')) b.classList.toggle("on", !!vocab && vocab.on && (b.dataset.v === "1") === !!vocab.margin);
}
// ---- Word Wise in the margin: a note per item, at the line of its first
// word, or under the note before when they would overlap
const notesEl = document.getElementById("notes");
const wwShown = spine => (vocab.chapters[spine] || []).filter(it => !it.known && (it.added || it.level >= vocab.level));
function buildNotes() {
  notesEl.textContent = "";
  document.body.classList.remove("ww-margin");
  marginNarrow = false;
  if (!vocab || !vocab.on || !vocab.margin || isPhone()) return;
  document.body.classList.add("ww-margin");
  if (document.getElementById("frame").getBoundingClientRect().width > innerWidth - 24) {
    document.body.classList.remove("ww-margin"); // popups, until the window is wider
    marginNarrow = true;
    return;
  }
  const frag = document.createDocumentFragment();
  for (const sec of sections) {
    const items = wwShown(sec.id.slice(1)), seen = new Set();
    for (const sp of sec.querySelectorAll(".tome-ww")) {
      const k = sp.dataset.k, it = items[+k];
      if (seen.has(k) || !it) continue;
      seen.add(k);
      const n = document.createElement("div");
      n.className = "wn";
      n.innerHTML = "<b>" + esc(it.text) + "</b>" + '<span class="m">' + esc(it.meaning || "") + "</span>" + (it.added ? "<i>+ you added</i>" : "");
      n.span = sp;
      sp.note = n;
      frag.appendChild(n);
    }
  }
  notesEl.appendChild(frag);
  placeNotes();
}
function placeNotes() {
  const ns = [...notesEl.children];
  if (!ns.length) return;
  const pr = page.getBoundingClientRect();
  notesEl.style.left = (host.getBoundingClientRect().right - pr.left + parseFloat(getComputedStyle(document.documentElement).fontSize) * 2.75) + "px";
  for (const n of ns) n.hidden = false; // to measure them all
  // read everything, then write: one layout
  const tops = ns.map(n => { const r = n.span.getBoundingClientRect(); return r.top - pr.top + page.scrollTop + (r.height - 19.6) / 2; });
  const hs = ns.map(n => n.offsetHeight);
  const order = ns.map((_, i) => i).sort((a, b) => tops[a] - tops[b]);
  // notes that would overlap form a group, centered on where its notes
  // want to be, so a crowded paragraph's notes use the room above too
  // (placeNotes in tome's wordwise.go does the same)
  const gap = 6, gs = [];
  const settle = i => { const g = gs[i], low = i ? gs[i - 1].start + gs[i - 1].h : 0; g.start = Math.max(low, g.sum / g.ids.length); };
  for (const i of order) {
    gs.push({ ids: [i], sum: tops[i], h: hs[i] + gap, start: 0 });
    settle(gs.length - 1);
    while (gs.length > 1) {
      const a = gs[gs.length - 2], b = gs[gs.length - 1];
      if (b.sum / b.ids.length >= a.start + a.h) break;
      a.sum += b.sum - b.ids.length * a.h; a.ids.push(...b.ids); a.h += b.h;
      gs.pop();
      settle(gs.length - 1);
    }
  }
  // a note put far from its line stays out: its word keeps the popup
  for (const g of gs) {
    let y = g.start;
    for (const i of g.ids) {
      const out = Math.abs(y - tops[i]) > 5 * lineH;
      ns[i].hidden = out;
      ns[i].style.top = y + "px";
      y += hs[i] + gap;
    }
  }
}
// the book's height changes as images load: the notes follow
let placeQueued = false;
new ResizeObserver(() => {
  if (placeQueued || !notesEl.children.length) return;
  placeQueued = true;
  requestAnimationFrame(() => { placeQueued = false; placeNotes(); });
}).observe(host);
// and the notes' own height, once their font has loaded
const replace = () => { if (notesEl.children.length) placeNotes(); };
document.fonts.addEventListener("loadingdone", replace);
document.fonts.ready.then(replace);
let rebuildTimer = 0;
addEventListener("resize", () => { clearTimeout(rebuildTimer); rebuildTimer = setTimeout(() => { if (vocab && vocab.margin) { buildNotes(); status(); } }, 150); });
// a note and its words light up together
function wwLight(sp, on) {
  if (!sp) return;
  const sec = sp.closest("section");
  for (const s of sec.querySelectorAll('.tome-ww[data-k="' + sp.dataset.k + '"]')) s.classList.toggle("tome-ww-on", on || !!(wwOpen && wwOpen.k === sp.dataset.k && wwOpen.sec === sec));
  if (sp.note) sp.note.classList.toggle("on", on);
}
notesEl.addEventListener("mouseover", e => { const n = e.target.closest(".wn"); if (n) wwLight(n.span, true); });
notesEl.addEventListener("mouseout", e => { const n = e.target.closest(".wn"); if (n && !n.contains(e.relatedTarget)) wwLight(n.span, false); });
root.addEventListener("mouseover", e => { const sp = e.target.closest && e.target.closest(".tome-ww"); if (sp && sp.note) sp.note.classList.add("on"); });
root.addEventListener("mouseout", e => { const sp = e.target.closest && e.target.closest(".tome-ww"); if (sp && sp.note) sp.note.classList.remove("on"); });
notesEl.addEventListener("click", e => {
  const n = e.target.closest(".wn"); if (!n) return;
  e.stopPropagation();
  wwToggle(n.span);
});
function vocabPage() { fetch(data.base + "vocabpage", { method: "POST" }).then(r => { if (!r.ok) note("run tome vocab for this book"); }).catch(() => note("tome isn't running")); }
document.getElementById("marginBtn").addEventListener("click", e => {
  e.stopPropagation();
  if (vocab) wwSet(true, vocab.level, !vocab.margin);
});
document.getElementById("levelSeg").addEventListener("click", e => {
  e.stopPropagation();
  const i = e.target.closest("i"); if (i && vocab) wwSet(true, +i.dataset.l);
});
document.getElementById("vocabBtn").addEventListener("click", e => { e.stopPropagation(); vocabPage(); });
document.getElementById("wwBtn").addEventListener("click", e => {
  e.stopPropagation();
  if (vocab) wwSet(!vocab.on, vocab.level); else note("word wise needs tome running");
});
function wwItem(sp) {
  const sec = sp.closest("section.tome-chapter"); if (!sec || !vocab) return null;
  const spine = sec.id.slice(1), items = (vocab.chapters[spine] || []).filter(it => !it.known && (it.added || it.level >= vocab.level));
  return { spine: +spine, item: items[+sp.dataset.k] };
}
function wwClose() {
  document.getElementById("wwpop").classList.remove("open");
  for (const s of root.querySelectorAll(".tome-ww-on")) s.classList.remove("tome-ww-on");
  wwOpen = null;
}
// a click on the word, or its note, whose popup is open closes it
function wwToggle(sp) {
  if (wwOpen && wwOpen.k === sp.dataset.k && wwOpen.sec === sp.closest("section")) wwClose();
  else wwShow(sp);
}
function wwShow(sp) {
  const w = wwItem(sp); if (!w || !w.item) return;
  wwClose();
  const it = w.item, pop = document.getElementById("wwpop");
  pop.innerHTML = '<div class="t">' + esc(it.text) + (it.page ? "<span>p." + it.page + "</span>" : "") + "</div>" +
    '<p class="m">' + esc(it.meaning || "") + "</p>" + (it.note ? '<p class="n">' + esc(it.note) + "</p>" : "") +
    (it.added ? '<div class="k"><span>you added this · esc close</span><button>remove</button></div>'
      : '<div class="k"><span>k known · esc close</span><button>known</button></div>');
  pop.querySelector("button").addEventListener("click", e => { e.stopPropagation(); it.added ? wwRemove() : wwKnown(); });
  for (const s of root.querySelectorAll('.tome-ww[data-k="' + sp.dataset.k + '"]')) if (s.closest("section") === sp.closest("section")) s.classList.add("tome-ww-on");
  pop.classList.add("open");
  const r = sp.getBoundingClientRect();
  if (isPhone()) { // a sheet at the bottom: keep the word above it
    const over = r.bottom + 16 - (innerHeight - pop.offsetHeight);
    if (over > 0) page.scrollBy({ top: over, behavior: "smooth" });
    w.k = sp.dataset.k; w.sec = sp.closest("section");
    wwOpen = w;
    return;
  }
  let top = r.bottom + scrollY + 6;
  if (top + pop.offsetHeight > innerHeight - 8) top = r.top + scrollY - pop.offsetHeight - 6;
  pop.style.left = Math.max(8, Math.min(r.left + scrollX, innerWidth - pop.offsetWidth - 8)) + "px";
  pop.style.top = Math.max(8, top) + "px";
  w.k = sp.dataset.k; w.sec = sp.closest("section");
  wwOpen = w;
}
function wwKnown() {
  if (!wwOpen) return;
  const w = wwOpen; wwClose();
  fetch(data.base + "known?c=" + w.spine + "&t=" + encodeURIComponent(w.item.text), { method: "POST" })
    .then(() => note("“" + w.item.text + "” marked known")).catch(() => note("tome isn't running"));
}
function wwRemove() {
  if (!wwOpen) return;
  const w = wwOpen; wwClose();
  fetch(data.base + "remove?c=" + w.spine + "&t=" + encodeURIComponent(w.item.text), { method: "POST" })
    .then(r => note(r.ok ? "removed “" + w.item.text + "”" : "couldn't remove it")).catch(() => note("tome isn't running"));
}
function wwSet(on, level, margin = vocab.margin) {
  fetch(data.base + "ww?on=" + (on ? 1 : 0) + "&l=" + level + "&m=" + (margin ? 1 : 0), { method: "POST" }).catch(() => note("tome isn't running"));
}
root.addEventListener("click", e => {
  const sp = e.target.closest && e.target.closest(".tome-ww");
  if (!sp || String(getSelection())) return;
  e.stopPropagation();
  wwToggle(sp);
});
document.getElementById("wwpop").addEventListener("click", e => e.stopPropagation());
document.addEventListener("click", () => { wwClose(); document.getElementById("wwadd").style.display = "none"; });
// a selection in the book can go on its chapter's card
const wwAdd = document.getElementById("wwadd");
let wwSel = null, selTimer = 0;
// the selection in the book, and its chapter
function bookSelection() {
  const sel = root.getSelection ? root.getSelection() : getSelection();
  const text = String(sel || "").replace(/\s+/g, " ").trim();
  if (!text) return null;
  const n = sel.anchorNode, el = n && (n.nodeType === 1 ? n : n.parentElement);
  let sec = el && el.closest ? el.closest("section.tome-chapter") : null;
  if (!sec) { const p = blockAt(); sec = p && root.getElementById("c" + p.c); } // Safari keeps the node outside
  return sec ? { spine: +sec.id.slice(1), text } : null;
}
// on a phone, a long press selects: the button waits at the bottom,
// clear of the system's copy menu
document.addEventListener("selectionchange", () => {
  if (!isPhone()) return;
  clearTimeout(selTimer);
  selTimer = setTimeout(() => {
    const sel = vocab && vocab.on ? bookSelection() : null;
    if (!sel || sel.text.length > 120) { wwAdd.style.display = "none"; return; }
    wwSel = sel;
    wwAdd.textContent = "+ add “" + (sel.text.length > 28 ? sel.text.slice(0, 27) + "…" : sel.text) + "” to the card";
    wwAdd.style.display = "block";
  }, 250);
});
page.addEventListener("mouseup", e => {
  if (isPhone()) return; // selectionchange does it
  setTimeout(() => {
    const text = String(getSelection()).replace(/\s+/g, " ").trim();
    const el = root.elementFromPoint ? root.elementFromPoint(e.clientX, e.clientY) : null;
    const sec = el && el.closest("section.tome-chapter");
    if (!vocab || !vocab.on || !text || text.length > 120 || !sec) { wwAdd.style.display = "none"; return; }
    wwSel = { spine: +sec.id.slice(1), text };
    wwAdd.textContent = "+ add to card";
    wwAdd.style.left = Math.min(e.clientX + scrollX + 8, innerWidth - 140) + "px";
    wwAdd.style.top = (e.clientY + scrollY + 12) + "px";
    wwAdd.style.display = "block";
  }, 0);
});
wwAdd.addEventListener("mousedown", e => e.preventDefault()); // keep the selection
wwAdd.addEventListener("click", async e => {
  e.stopPropagation();
  wwAdd.style.display = "none";
  if (!wwSel) return;
  note("adding “" + wwSel.text + "”…");
  try {
    const r = await fetch(data.base + "add?c=" + wwSel.spine + "&t=" + encodeURIComponent(wwSel.text), { method: "POST" });
    note(await r.text());
  } catch { note("tome isn't running"); }
  (root.getSelection ? root.getSelection() : getSelection()).removeAllRanges();
  getSelection().removeAllRanges();
});
addEventListener("keydown", e => {
  if (e.metaKey || e.ctrlKey || e.altKey || e.target === q) return;
  if (wwOpen && e.key === "k") { e.preventDefault(); e.stopImmediatePropagation(); wwKnown(); return; }
  if (wwOpen && e.key === "Escape") { wwClose(); return; }
  if (!vocab) return;
  if (e.key === "w") wwSet(!vocab.on, vocab.level);
  else if (e.key === "W") wwSet(true, vocab.on ? { 2: 1, 1: 3, 3: 2 }[vocab.level] : vocab.level);
  else if (e.key === "M") wwSet(true, vocab.level, !(vocab.on && vocab.margin));
  else if (e.key === "V") vocabPage();
}, true);

apply();
Promise.all([...root.querySelectorAll("link")].map(l => new Promise(r => { l.onload = l.onerror = r; }))).then(() => {
  const m = location.hash.match(/^#p(\d+)-(\d+)$/);
  if (m) jump(+m[1], +m[2]); else if (location.hash) go(location.hash.slice(1));
  status();
  connect();
});
</script>
</body>
</html>
`
