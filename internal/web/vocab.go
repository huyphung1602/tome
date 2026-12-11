package web

// Word Wise in the browser: tome sends the cards of the chapters it has,
// as JSON; the page underlines the words and shows their meanings, and
// tells tome when the reader ticks or adds one.

// SetVocab sends open pages the Word Wise state:
// {"on":bool,"level":n,"margin":bool,"chapters":{"spine":[{text,meaning,note,page,level,added,known}]}}.
func (s *Server) SetVocab(json string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if json == s.vocab {
		return
	}
	s.vocab = json
	s.broadcast("vocab", json)
}

// SetOnWordWise is called when the page turns Word Wise on or off, or
// changes its level or where the meanings show.
func (s *Server) SetOnWordWise(fn func(on bool, level int, margin bool)) {
	s.mu.Lock()
	s.onWW = fn
	s.mu.Unlock()
}

// SetOnKnown is called when the reader ticks an item on the page.
func (s *Server) SetOnKnown(fn func(spine int, text string)) {
	s.mu.Lock()
	s.onKnown = fn
	s.mu.Unlock()
}

// SetOnAdd is called when the reader adds a selection to a chapter's card;
// it returns what to tell them.
func (s *Server) SetOnAdd(fn func(spine int, text string) (string, error)) {
	s.mu.Lock()
	s.onAdd = fn
	s.mu.Unlock()
}

// SetOnRemove is called when the reader removes an item they added; it
// reports whether there was one.
func (s *Server) SetOnRemove(fn func(spine int, text string) bool) {
	s.mu.Lock()
	s.onRemove = fn
	s.mu.Unlock()
}

// SetOnVocabPage is called when the page asks for the vocabulary page
// (profile, paper cards), which tome opens.
func (s *Server) SetOnVocabPage(fn func()) { s.mu.Lock(); s.onVocabPage = fn; s.mu.Unlock() }
