# Word Wise in tome

Vocabulary help while reading in tome, in the terminal and the browser view. The hard words of a chapter are underlined with a dashed line, and clicking one opens a popup with its meaning. It uses the same profile and cards as `tome vocab`, which stays for paper books (bookmarks, phone PDF, QR).

## Intent

- **Goal:** read an English book in tome without stopping to look words up, the way Kindle's Word Wise works.
- **For:** readers who already have a profile from `tome vocab`.
- **Success:** press `w`, keep reading, and glance at a popup only when a word is underlined.
- **Workflow after this round:**
  - **First time:** run `tome vocab` and mark one chapter.
  - **Reading on screen:** open tome, press `w`, and read.
  - **Reading on paper:** run `tome vocab`, then print, save the PDF, or scan the QR code.

### Decisions so far

- Glosses are never written into the text, in either view. Hard words get a dashed underline, and the meaning shows in a popup.
- Cards are made only for chapters being read: the current one and the next. Unread chapters cost nothing.
- Ticking "known" and adding a missed word work the same way as in `tome vocab`, and write to the same files.
- Calibrating inside tome, the paper-export page and the relevel hint at the end of a book came in round 2 (below).

## Data

There is nothing new on disk. tome reads and writes the files `tome vocab` already uses:

- `<state>/vocab/profile.json`
- `<state>/vocab/<key>/cards.json`, with one entry per item: text, meaning, note, level, page, before/after context, offset, and the `added` flag
- `<state>/vocab/<key>/feedback.json`, which holds the items ticked as known

The `vocab` package splits into a core and the `tome vocab` server.

**`vocab.Book`** is the core. It is opened with a state dir, a book key and an `*epub.Book`. It loads the profile, deck and feedback, and offers:

- `Entries(spine int) []Entry`: the card of a spine chapter, empty if not made yet.
- `Ensure(spine int)`: makes that chapter's card in the background if it is missing. It never runs two jobs for the same chapter, and it calls `OnChange` when done.
- `Add(spine int, texts []string) (AddResult, error)`: as now.
- `SetKnown(spine int, text string, known bool)` and `Known(spine int) map[string]bool`.
- `HasProfile() bool`.
- `OnChange func(spine int)`: tells the UI and the browser to redraw.

The `tome vocab` App becomes a thin HTTP layer over `vocab.Book`. Its behavior doesn't change.

Two tome windows, or tome and `tome vocab`, may write the same files. Every write re-reads the file, merges and writes atomically, as reading time already does. The deck merges per chapter, and known items merge as a set union.

## Finding the words on screen

Card entries are offsets into `vocab`'s plain text of a chapter, but the screen shows tome's rendered lines. A per-chapter index maps between the two:

- **Building it:** join the chapter's rendered lines, with a space where a line wrapped, and fold them the way `Place` does (lower case, straight quotes). Find each entry in order after the previous one, at word boundaries, and record its pieces as (line, startCol, endCol). A phrase that wraps gives two pieces.
- **Missing entries:** an entry not found on screen is skipped, for example text inside a table that renders differently.
- **Caching:** the index is rebuilt when the width changes or the card changes, and only for chapters that have a card.

## Terminal

**Turning it on.** `w` toggles Word Wise. The choice is saved in prefs, like the table of contents, and holds for every book. While Word Wise is on:

- The status line shows `ww`. It shows `ww …` while the current chapter's card is being made.
- `W` cycles the level shown: Ít (3), Vừa (≥2, the default) and Đủ (all). Items the reader added always show.
- Reaching a chapter calls `Ensure` for it and for the next one.

**Underline.** Hard words get a dashed underline (`SGR 4:5`) in the theme's muted color (`SGR 58`). Terminals without dashed underlines fall back to a plain underline. Under `NO_COLOR` it is a plain underline. Known items are not underlined. `renderLine` gains a fifth kind, next to plain, match, current and selected.

**Popup.** Clicking an underlined word opens a small overlay next to it, inside the text column:

```
 ┌ gnarled ─────────────── p.34 ┐
 │ xương xẩu, sần sùi           │
 │ tay người già, nhiều đốt     │
 │                              │
 │ k biết rồi · esc đóng        │
 └──────────────────────────────┘
```

- It shows the text, the print page if known, the meaning, and the note if there is one.
- Pressing `k` marks the item known, removes its underline and closes the popup.
- From the keyboard, `e` opens the popup for the first underlined item on the cursor line. Inside the popup, `e` moves to the next item on that line.

**Adding a word.** Drag over a word or phrase, as when copying. While the selection is up, `a` sends it to `Add`:

- The status line shows `thêm… ` and then `đã thêm "x"`, `"x" có sẵn` or `không tìm thấy "x"`.
- The new item is underlined at once.
- Dragging still copies, as now. `a` is extra.

**No profile yet.** `w` shows `chưa có hồ sơ trình độ: chạy tome vocab để đánh dấu một chương` and stays off.

**No `claude` command.** The card can't be made, so the status line says so once. Cards that already exist still show.

## Browser view

The page gets the cards from the server, as it already gets bookmarks and the garden:

- **Data:** a `vocab` SSE event carries `{on, level, chapters: {spine: [{text, meaning, note, page, level, added, known}]}}`, only for chapters with a card.
- **Underline:** the page wraps matches in each chapter's text nodes in `<span class="ww">`, finding them in order and at word boundaries like the terminal. The underline is dashed, in the theme's muted color.
- **Popup:** clicking a word opens a small card under it with the meaning, note and page, plus a "biết rồi" button. It closes on `esc` or a click outside.
- **Adding a word:** selecting text shows a small "Thêm vào thẻ" button by the selection, which posts to the server. The terminal calls `Add`.
- **Toggles:** `w` and the level work on the page too, and stay in sync with the terminal through the same position channel.
- **Reaching a chapter:** reading position updates already reach tome. When a chapter becomes current, tome calls `Ensure`, the same as in the terminal.

## Errors

- **A card job fails** (Claude error, unreadable reply): the status line says `ww: không làm được thẻ chương này` once. Moving to that chapter again retries.
- **Add fails:** the status line shows the error. Nothing changes on the card.
- **Cards made by an older run with a different profile** are used as they are. Round 2's relevel decides when to redo them.

## Round 2 (done)

- **Marking in tome:** pressing `w` with no profile opens the vocabulary page, served by tome itself, at the marking step on the book's first long chapter. When the profile is made, Word Wise turns on. Marking again later revises the old profile rather than starting over.
- **The vocabulary page from tome:** menu `m` → vocabulary, or `V` in the browser view, opens the same page as `tome vocab` for the book being read: the level, the chapters, printing, the phone PDF and the QR code. Printing offers to card the chapters not read yet.
- **End of the book:** near the end, a one-time hint points to the vocabulary page to update the level.
- **Defaults:** Word Wise turns on by itself for a book that has cards, until the reader turns it off with `w`. Books with cards show `Aa` in the book list.

Still out of scope: glosses written into the text.

## Testing

- **Index:**
  - An entry is found on a wrapped line and on a phrase split across two lines.
  - Curly and straight quotes match, and only whole words.
  - A missing entry is skipped.
  - The index is rebuilt after a resize.
- **Terminal:**
  - `w` and `W` change what is underlined.
  - `NO_COLOR` falls back to a plain underline.
  - A click opens the popup at the item, and `k` marks it known and saves to `feedback.json`.
  - `e` walks the items on the cursor line.
  - A selection plus `a` calls `Add`, with a fake `Ask`.
  - With no profile, `w` shows the hint.
- **Ensure:**
  - Entering a chapter starts the current and next chapters once.
  - A second call while working does nothing.
  - `OnChange` fires.
  - A failure is reported once.
- **Browser:**
  - The `vocab` event's content.
  - Known items are not wrapped.
  - Adding from the page reaches `Add`.
- **Concurrency:** a deck saved by `tome vocab` meanwhile is merged, not overwritten.
