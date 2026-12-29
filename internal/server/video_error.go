package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/tsienwan/aleph/internal/lumibox"
)

// 对外只返回固定原因。工具输出、回环票据、网盘返回的正文和链接都不能进任务状态。
type videoError struct{ code, message string }

func (e *videoError) Error() string { return e.message }

var (
	videoBusy        = &videoError{"video_busy", "视频处理繁忙，请稍后重试。"}
	videoAccess      = &videoError{"video_access", "无权读取原片，请检查网盘授权。"}
	videoMissing     = &videoError{"video_missing", "原片已移动或删除，请刷新文件列表。"}
	videoRange       = &videoError{"video_range", "网盘无法读取所需片段，请刷新后重试。"}
	videoRead        = &videoError{"video_read", "网盘读取中断，请检查连接后重试。"}
	videoSlow        = &videoError{"video_slow", "读取视频信息超时，请稍后重试。"}
	videoProbeFailed = &videoError{"video_probe", "无法识别视频信息，请检查文件是否完整。"}
	videoNoTrack     = &videoError{"video_track", "文件中没有找到可播放的视频轨道。"}
	videoConvert     = &videoError{"video_convert", "转换未完成，请尝试播放原片。"}
	videoSave        = &videoError{"video_save", "无法保存转换结果，请检查服务器的可用空间。"}
	videoSpace       = &videoError{"video_space", "服务器可用空间不足，已停止转换。请清理缓存或播放原片。"}
	videoStopped     = &videoError{"video_stopped", "播放已停止。"}
	videoLimit       = &videoError{"video_limit", "转换超时，请尝试播放原片。"}
)

func sourceIssue(err error) *videoError {
	var le *lumibox.Error
	if errors.As(err, &le) {
		switch le.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return videoAccess
		case http.StatusNotFound, http.StatusGone:
			return videoMissing
		case http.StatusRequestedRangeNotSatisfiable:
			return videoRange
		case http.StatusTooManyRequests:
			return videoBusy
		case http.StatusRequestTimeout, http.StatusGatewayTimeout:
			return videoSlow
		}
	}
	return videoRead
}

func videoIssue(err error) *videoError {
	var issue *videoError
	if errors.As(err, &issue) {
		return issue
	}
	if errors.Is(err, context.Canceled) {
		return videoStopped
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return videoSlow
	}
	return videoConvert
}
