package store

// BookSource 的 ID 标识一个连接，Revision 只在这个连接被修改时更新。
type BookSource struct {
	BookAccount
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Disabled   bool   `json:"disabled,omitempty"`
	BrowseOnly bool   `json:"browse_only,omitempty"`
}

func migrateBookSources(raw map[string]any) {
	old, _ := raw["book_account"].(map[string]any)
	for _, key := range []string{"book_account", "book_sources", "book_epoch", "book_imports", "book_site"} {
		delete(raw, key)
	}
	revision, _ := old["revision"].(string)
	if address, _ := old["url"].(string); address == "" {
		if revision != "" {
			raw["book_epoch"] = revision
		}
		return
	}
	if revision == "" {
		revision = NewID()
	}
	raw["book_sources"] = []map[string]any{{
		"id": NewID(), "name": "OPDS", "kind": "opds", "revision": revision,
		"url": old["url"], "user": old["user"], "password": old["password"],
	}}
}

// BookSource 显式查询可读到停用的来源，以便重新设置。无编号的旧客户端只能访问首个启用的 OPDS。
func (s State) BookSource(id string) (BookSource, bool) {
	for _, source := range s.BookSources {
		if id != "" && id == source.ID || id == "" && source.Kind == "opds" && !source.Disabled {
			return source, true
		}
	}
	return BookSource{}, false
}

// DefaultBookAccount 为旧客户端保留断开后的编号，避免先前的连接请求重新生效。
func (s State) DefaultBookAccount() BookAccount {
	if b, ok := s.BookSource(""); ok {
		return b.BookAccount
	}
	return BookAccount{Revision: s.BookEpoch}
}
