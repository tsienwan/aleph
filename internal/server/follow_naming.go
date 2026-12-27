package server

import (
	"context"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 手动挑选、逐次确认和自动追更共用订阅的保存设置。集数等只取自这次匹配的资源。
func (a *lb) followView(ctx context.Context, c *lumibox.Client, dst string, entries []lumibox.Entry, follow *followToken, title string, cats []int, lang string, sh shelfView) matchView {
	t := followGuess(follow.rule, title, cats).Target()
	t.Title, t.Year = follow.rule.SaveWork()
	sv := saveOf(t, "", "", lang)
	sv.FolderStyle = follow.rule.FolderStyle
	view := sv.preview(matchOwn, t, sh)
	if view.Joined {
		a.useSelectedWork(ctx, c, dst, entries, &view)
	}
	return view
}

func (a *lb) useSelectedWork(ctx context.Context, c *lumibox.Client, dst string, entries []lumibox.Entry, view *matchView) {
	if data := a.selectedWork(ctx, c, dst, entries, view.Save); data.State == matchTaken {
		view.State, view.Joined = matchTaken, false
	} else if data.Existing {
		view.Poster, view.Overview, view.Existing = data.Poster, data.Overview, true
	}
}
