package bookcatalog

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

const opdsJSON = "application/opds+json"

type jsonLink struct {
	Href, Type string
	Title, Rel json.RawMessage
	Templated  bool
	Length     json.Number
	Properties struct {
		Price, IndirectAcquisition, Authenticate, Encrypted json.RawMessage
		Availability                                        struct{ State string }
	}
}
type jsonPublication struct {
	Metadata struct {
		Title, Author, Language, Translator json.RawMessage
		Published, Identifier               string
	}
	Links []jsonLink
}
type jsonCollection struct {
	Metadata          struct{ Title json.RawMessage }
	Links, Navigation []jsonLink
	Publications      []jsonPublication
}

// OPDS 文本可能是语言映射，作者和译者可能是名称、对象或列表。
func textValues(raw json.RawMessage) string {
	var value any
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	var valueOf func(any, int) string
	valueOf = func(v any, depth int) string {
		if depth > 3 {
			return ""
		}
		switch x := v.(type) {
		case string:
			return clean(x)
		case []any:
			var parts []string
			for _, e := range x {
				if name := valueOf(e, depth+1); name != "" {
					parts = append(parts, name)
				}
			}
			return strings.Join(parts, ", ")
		case map[string]any:
			for _, key := range []string{"name", "zh-Hans", "zh", "en"} {
				if n, ok := x[key]; ok {
					return valueOf(n, depth+1)
				}
			}
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			if len(keys) > 0 {
				return valueOf(x[keys[0]], depth+1)
			}
		}
		return ""
	}
	return valueOf(value, 0)
}
func (l jsonLink) has(rel string) bool {
	var single string
	if json.Unmarshal(l.Rel, &single) == nil {
		return single == rel
	}
	var multi []string
	return json.Unmarshal(l.Rel, &multi) == nil && slices.Contains(multi, rel)
}

var queryTemplate = regexp.MustCompile(`\{([?&])([a-zA-Z0-9._,-]+)\}`)

func feedLink(link jsonLink, nav bool) atomLink {
	a := atomLink{Type: atomType, Href: link.Href}
	if mediaType(link.Type) != opdsJSON {
		return atomLink{}
	}
	switch {
	case link.Templated && link.has("search"):
		a.Rel = "search"
		a.Href = queryTemplate.ReplaceAllStringFunc(link.Href, func(s string) string {
			if slices.Contains(strings.Split(s[2:len(s)-1], ","), "query") {
				return s[1:2] + "query={searchTerms}"
			}
			return ""
		})
		a.Href = strings.ReplaceAll(a.Href, "{query}", "{searchTerms}")
	case !link.Templated && link.has("next"):
		a.Rel = "next"
	case !link.Templated && nav:
		a.Rel = "subsection"
	default:
		return atomLink{}
	}
	return a
}
func publicationLink(l jsonLink) atomLink {
	if l.Templated {
		return atomLink{}
	}
	const acq = "http://opds-spec.org/acquisition"
	a := atomLink{Href: l.Href, Type: l.Type, Length: l.Length.String()}
	// 2.0 同时允许短关系名和 1.x 的 URI。多重关系先检查是否只授予试读、借阅或购买。
	for _, rel := range []struct{ short, long string }{
		{"preview", acq + "/sample"}, {"borrow", acq + "/borrow"}, {"buy", acq + "/buy"},
		{"subscribe", acq + "/subscribe"}, {"download", acq + "/open-access"}, {"acquisition", acq},
	} {
		if l.has(rel.short) || l.has(rel.long) {
			a.Rel = rel.long
			break
		}
	}
	p := l.Properties
	if p.Price != nil || p.IndirectAcquisition != nil || p.Authenticate != nil || p.Encrypted != nil || p.Availability.State != "" && p.Availability.State != "available" {
		a.Indirect = &struct{}{}
	}
	return a
}

// 两种协议共用分页、同源解析、可获取关系及结果数量限制。
func decodeOPDS2(body []byte, f *atomFeed) error {
	var raw struct {
		jsonCollection
		Groups []jsonCollection
	}
	if json.Unmarshal(body, &raw) != nil || textValues(raw.Metadata.Title) == "" || len(raw.Links) == 0 || raw.Navigation == nil && raw.Publications == nil && raw.Groups == nil {
		return ErrContent
	}
	for _, l := range raw.Links {
		if a := feedLink(l, false); a.Rel != "" {
			f.Links = append(f.Links, a)
		}
	}
	for _, g := range append([]jsonCollection{raw.jsonCollection}, raw.Groups...) {
		for _, l := range g.Navigation {
			if a := feedLink(l, true); a.Rel == "subsection" {
				f.Entries = append(f.Entries, atomEntry{Title: textValues(l.Title), Links: []atomLink{a}})
			}
		}
		for _, pub := range g.Publications {
			m := pub.Metadata
			e := atomEntry{Publication: true, ID: m.Identifier, Identifier: m.Identifier, Title: textValues(m.Title), Language: textValues(m.Language), AuthorText: textValues(m.Author), Translator: textValues(m.Translator), Published: m.Published}
			for _, l := range pub.Links {
				if a := publicationLink(l); a.Rel != "" {
					e.Links = append(e.Links, a)
				}
			}
			f.Entries = append(f.Entries, e)
		}
	}
	return nil
}
