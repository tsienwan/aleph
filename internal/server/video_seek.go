package server

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// 从容器索引附近开始读，避免为拖到片尾而下载整部视频。前置 -ss 在复制画面时会
// 回退到关键帧。音轨也从该处开始转换，避免开头几秒黑屏或没有声音。
func playbackArgs(args []string, start float64, mode string) []string {
	var input []string
	if start > 0 {
		input = append(input, "-ss", strconv.FormatFloat(start, 'f', 6, 64))
		if mode == "copy" {
			input = append(input, "-noaccurate_seek")
			// 同一进程只旁路首个视频包的时间戳，不额外请求网盘，也不依赖另一次
			// ffprobe 跳到相同位置。该输出占用标准输出，进度按已完成的分片计算。
			i := slices.Index(args, "-progress")
			args = slices.Delete(args, i, i+2)
			args = append(args, "-map", "0:V:0", "-c:v", "copy", "-frames:v", "1",
				"-avoid_negative_ts", "disabled", "-flush_packets", "1", "-f", "framecrc", "pipe:1")
		}
	}
	return slices.Insert(args, slices.Index(args, "-i"), input...)
}

// framecrc 的时间基是分数，首个包的时间戳相对 -ss 位置。分片 MP4 把首个
// 解码时间移到零，带 B 帧的片子与第一幅画面的显示时间会相差几帧。
type frameStamp struct{ tick float64 }

func (s *frameStamp) origin(line string, requested float64) (float64, bool) {
	if tb, ok := strings.CutPrefix(line, "#tb 0: "); ok {
		n, d, _ := strings.Cut(tb, "/")
		num, e := strconv.Atoi(n)
		den, f := strconv.Atoi(d)
		if e == nil && f == nil && num > 0 && den > 0 {
			s.tick = float64(num) / float64(den)
		}
		return 0, false
	}
	if !strings.HasPrefix(line, "0,") || s.tick <= 0 {
		return 0, false
	}
	fields := strings.SplitN(line, ",", 4)
	if len(fields) < 4 {
		return 0, false
	}
	dts, err := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64)
	if err != nil || dts == math.MinInt64 {
		dts, err = strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 64)
	}
	first := requested + float64(dts)*s.tick
	if err != nil || first < -2 || first > requested+0.5 {
		return 0, false
	}
	return max(0, first), true
}
