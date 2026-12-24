package server

// 作品资料给页面看的样子，以及存、补这些资料。

// infoView 是详情页用的资料：简介、简介的来源，和别的那些；没选过资料时 info 是 nil。
func (a *lb) infoView(t target, list []part) (desc, from string, info map[string]any) {
	if a.o.Infos == nil {
		return "", "", nil
	}
	in, ok := a.o.Infos.Get(t.kind, t.dir, t.e.Name)
	if !ok {
		return "", "", nil
	}
	cast, _ := a.o.Infos.Cast(in)
	people := make([]map[string]any, 0, len(cast))
	for _, p := range cast {
		people = append(people, map[string]any{"ref": p.Ref, "name": p.Name, "role": p.Role, "job": p.Job, "photo": imageURL(p.File)})
	}
	return in.Overview, in.Source, map[string]any{"source": in.Source, "title": in.Title, "year": in.Year, "genres": filledList(in.Genres),
		"rating": in.Rating, "tagline": in.Tagline, "people": people}
}

// filledList 让空的列表在 JSON 里写成 []，不是 null。
func filledList(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
