# tome

[![ci](https://github.com/huyphung1602/tome/actions/workflows/ci.yml/badge.svg)](https://github.com/huyphung1602/tome/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/huyphung1602/tome)](https://github.com/huyphung1602/tome/releases)
[![license](https://img.shields.io/github/license/huyphung1602/tome)](LICENSE)

**A calm EPUB reader for your terminal.**

Open a book, and tome gives you a quiet page: one readable column, a table of contents beside it, and nothing else asking for attention. It remembers where you stopped, finds every book on your machine, and runs anywhere as a single small binary.

![Reading a book in tome](docs/screenshots/reading.png)

## Why tome

- **Reading layout**: a centered column of 72 characters and 36 lines, so your eyes stay in one place on wide screens. The whole book scrolls as one page.
- **Theme colors**: tome has no theme of its own. Headings and code use your terminal's palette.
- **Book picker**: run `tome` to choose from recent books or every EPUB in your home folder. Type to filter, with or without accents.
- **Saved progress**: each book reopens at the paragraph you were reading, even after a window resize.
- **Search and bookmarks**: find any phrase in the book, bookmark paragraphs, and jump back to them later.
- **Reading garden**: tome counts the minutes you spend reading each day, across all your books, and grows a tree for each day. Read longer and the tree grows bigger, then flowers and bears fruit. See this week above your books, or press `ctrl+g` for the whole garden, in the terminal or the browser view.
- **Word Wise**: the words you may not know get a dashed underline, and a click shows their meaning in that sentence, in Vietnamese. The same cards print as bookmarks for the paper book. See [Word Wise](#word-wise-and-vocabulary-cards).
- **Keyboard and mouse**: Vim keys, clicks and scrolling all work. Drag over text to copy clean paragraphs.
- **Browser view**: press `o`, or click the book title, to open the book in your browser at the paragraph you're reading. Scrolling in either one moves the other. The page has the same calm frame, with a terminal theme that takes your terminal's colors, a light and a dark theme, and mono, serif or sans text. Search and bookmarks work there too, and bookmarks are shared with tome.
- **On your phone**: menu `m` → read on phone (or the phone icon in the browser view) shows a QR code. Scan it on the same Wi-Fi and the book opens on the phone at your page, laid out for a small screen: tap an underlined word for its meaning, long press to select a word the card missed and add it, and the page, bookmarks and Word Wise stay in step with tome. tome has to stay open on the computer. The address keeps the same between runs, so you can add it to your home screen.

### Inline images

On [Ghostty](https://ghostty.org), illustrations and diagrams appear inline with the text. Click one to view it full size with its caption.

![An inline image in tome](docs/screenshots/images.png)

### Syntax-highlighted code

Code blocks get a subtle frame and highlighting in your theme's colors, using the book's own markup when it has some. Copy a snippet and it comes out exactly as written.

![A highlighted code block in tome](docs/screenshots/code.png)

## Install

macOS, Linux and FreeBSD, no dependencies:

```sh
curl -fsSL https://raw.githubusercontent.com/huyphung1602/tome/main/scripts/install.sh | sh
```

This installs `tome` to `~/.local/bin`. Run it again to update, or delete that file to uninstall.

Prefer a download? Grab the archive for your system from [Releases](https://github.com/huyphung1602/tome/releases), including Windows. If macOS blocks a binary downloaded in the browser, run `xattr -d com.apple.quarantine tome` once. With Go 1.26 or later you can also run `go install github.com/huyphung1602/tome/cmd/tome@latest`.

## Usage

```sh
tome                 # pick a book from your home folder
tome ~/Books         # pick a book from a folder
tome book.epub       # open a book directly
```

The buttons above the text show the most useful keys: `t` for the table of contents, `?` for every keybind, and `m` for the menu.

| Key | Action |
|---|---|
| `space` `b` or `→` `←` | next / previous page |
| `j` `k` | move the cursor line by line |
| `n` `p` | next / previous chapter |
| `/` | search, then `n` `N` between matches |
| `B` and `'` | bookmark a paragraph, list bookmarks |
| `ctrl+g` | your reading garden: a tree for each day you read |
| `w` `W` | Word Wise on or off, fewer or more words |
| `e` | meaning of the underlined word on the cursor line (or click it) |
| `M` | Word Wise meanings in the margin beside the text, or in popups |
| drag, then `a` | add a word the card missed |
| `t` | show or hide the contents |
| `-` `+` | shorter or taller page |
| `i` | view the image on screen |
| `o` | open the book in your browser (or click its title) |
| `esc` | step back: close a panel, clear a search, then back to your books |

## Word Wise and vocabulary cards

For English books, tome helps with the words and phrases you may not know, on screen and on paper. It needs [Claude Code](https://claude.com/claude-code) installed.

1. **Once:** press `w` in a book. Your browser opens on the book's first chapter: click each word you don't know, drag over each phrase, and leave the rest. Claude works out your level from that, and Word Wise turns on. Marking again later, from the vocabulary page, revises your level rather than starting over.
2. **Reading in tome:** the words you may not know get a dashed underline. Click one, or press `e`, for its meaning in that sentence, in Vietnamese. Press `M` to show the meanings in the margin instead, beside the line of each word, to scan a page at a glance (the terminal or browser window needs room for it). `k` in the popup marks it known; drag over a word the card missed and press `a` to add it, and `d` in its popup removes it if you added it by mistake. Cards are made for the chapter you are reading and the next, so unread chapters cost nothing. Books with cards show `Aa` in the book list.
3. **Reading on paper:** menu `m` → vocabulary (or `V` in the browser view) opens the vocabulary page for the book. Print bookmark strips to keep inside the book, save a PDF sized for a phone, or scan the QR code to open the cards on a phone on the same Wi-Fi. Each line has the print page, the word, and its meaning. On the phone, tap what you knew and type what the card missed.
4. **Review what you read:** open the review from the vocabulary page (or its QR code on a phone, or "Ôn tập" on the phone cards), pick the chapters you read, and answer one multiple choice question per card item: the item in its sentence, and its meaning among three others from the same book. No AI is used. Two right answers in a row, in two reviews, tick an item known; the results show your score by difficulty and the misses, to review again.
5. **After a few chapters:** update your level on the vocabulary page, or from the review's results. It reads what you ticked, added and still missed in reviews, marks the cards made with the old level, and offers to make the unread chapters again (or one chapter, or the whole book). What you added and ticked stays.
6. **After the book:** tome suggests updating your level once more, so the next book's cards fit you better.

`tome vocab book.epub` opens the same page without the reader, for a book you only read on paper.

Everything stays on your computer, in tome's state folder. "Export" on the vocabulary page saves the book's cards, ticks, reviews and your level in one JSON file; "Import" on another machine (or after a reinstall) puts them back, keeping what was there as `before-import.json`.

### Another model or another AI

Word Wise asks Claude Code's `claude` command, with your Claude login. The chapter being carded is sent along with your level, and the usage counts toward your plan.

- **Another Claude model:** `TOME_MODEL=opus` (the default is `sonnet`). `tome vocab -model opus` does it for one run.
- **Another account, an API key, Bedrock or Vertex:** point `TOME_AI` at a script that sets Claude Code's own variables, then runs it:

  ```sh
  #!/bin/sh
  export ANTHROPIC_API_KEY=sk-ant-...   # or CLAUDE_CODE_USE_BEDROCK=1, CLAUDE_CODE_USE_VERTEX=1, ANTHROPIC_BASE_URL=...
  exec claude "$@"
  ```

- **Any other AI:** `TOME_AI` can be any command that answers like `claude -p`. It gets the system prompt after `--system-prompt` (and `--model`, which it may ignore), the prompt on stdin, and prints the reply, JSON, on stdout. This one uses an OpenAI-compatible API (OpenAI, OpenRouter, Ollama, LM Studio) and needs `jq`:

  ```sh
  #!/bin/sh
  system=""
  while [ $# -gt 0 ]; do
    case "$1" in --system-prompt) system="$2"; shift 2 ;; *) shift ;; esac
  done
  jq -n --arg s "$system" --arg p "$(cat)" --arg m "${LLM_MODEL:-gpt-4.1}" \
    '{model: $m, messages: [{role: "system", content: $s}, {role: "user", content: $p}]}' |
  curl -sSf "${LLM_URL:-https://api.openai.com/v1}/chat/completions" \
    -H "Authorization: Bearer $LLM_KEY" -H "Content-Type: application/json" -d @- |
  jq -r '.choices[0].message.content'
  ```

  For Ollama: `LLM_URL=http://localhost:11434/v1 LLM_MODEL=qwen2.5:14b`. A card needs a whole chapter read well and explained in Vietnamese, so small models often get meanings wrong or break the JSON; the status line then shows `ww ✗`.

## Images

tome checks at startup whether your terminal supports the [kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/).

| Terminal | Images |
|---|---|
| Ghostty, also inside herdr | inline in the text |
| kitty, WezTerm | should work, not yet tested |
| others | an `[Image]` line you can open with `i`, then `o` for your image viewer |

Set `TOME_IMAGES=inline`, `modal` or `off` to choose for yourself.

## Settings

There is no config file. Your reading position, bookmarks, reading time, layout and vocabulary cards are saved in `~/.local/state/tome/` (or `$XDG_STATE_HOME/tome/`). Set `NO_COLOR=1` for plain text without colors.

## Development

```sh
go test ./...
go run ./cmd/tome book.epub
scripts/build.sh     # release archives for every platform in dist/
```

Push a tag like `v1.0.0` and GitHub Actions builds every platform and publishes the release. Design notes live in [docs/design.md](docs/design.md).

## License

[MIT](LICENSE). The browser view bundles [Literata](https://github.com/googlefonts/literata) and [Be Vietnam Pro](https://github.com/bettergui/BeVietnamPro) under the [SIL Open Font License](internal/web/fonts/). Screenshots show [Game Programming Patterns](https://gameprogrammingpatterns.com) by Robert Nystrom.
