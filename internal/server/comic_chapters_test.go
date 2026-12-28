package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tsienwan/aleph/internal/kindle"
)

func TestNamedChapters(t *testing.T) {
	ch := func(title string, page, depth int) kindle.Chapter {
		return kindle.Chapter{Title: title, Page: page, Depth: depth}
	}
	for _, tc := range []struct {
		name  string
		files []string
		want  []kindle.Chapter
	}{
		{"卷和话", []string{
			"封面.jpg", "星海/第九卷/第1话 启航/1.jpg", "星海/第九卷/第1话 启航/2.jpg", "星海/第九卷/第2话/1.jpg",
			"星海/第十卷/第3话/1.jpg", "星海/第十卷/第4话/1.jpg",
		}, []kindle.Chapter{ch("第九卷", 2, 0), ch("第1话 启航", 2, 1), ch("第2话", 4, 1), ch("第十卷", 5, 0), ch("第3话", 5, 1), ch("第4话", 6, 1)}},
		{"数字目录保持原序", []string{"书/002/001.jpg", "书/002/002.jpg", "书/001/001.jpg"},
			[]kindle.Chapter{ch("002", 1, 0), ch("001", 3, 0)}},
		{"目录包装", []string{"星海/第一卷/第1章_001.jpg", "星海/第一卷/第1章_002.jpg", "星海/第一卷/第2章_001.png"},
			[]kindle.Chapter{ch("第1章", 1, 0), ch("第2章", 3, 0)}},
		{"话名", []string{"星海_第０１話_1.jpg", "星海_第０１話_2.jpg", "星海 第2.5话_01.png"},
			[]kindle.Chapter{ch("第０１話", 1, 0), ch("第2.5话", 3, 0)}},
		{"英文", []string{"Star Chapter 10 - 001.jpg", "Star Chapter 10 - 002.jpg", "Star Ch.11_p001.jpg"},
			[]kindle.Chapter{ch("Chapter 10", 1, 0), ch("Ch.11", 3, 0)}},
		{"页码", []string{"001.jpg", "002.jpg", "Page003.jpg", "第4页.jpg", "p5.webp", "Beach01.jpg", "Beach02.jpg"}, nil},
		{"单个目录", []string{"001/001.jpg", "001/002.jpg"}, nil},
		{"非同级目录", []string{"甲/001/1.png", "乙/002/1.png"}, nil},
		{"无章节的目录", []string{"images/1.jpg", "covers/2.jpg"}, nil},
		{"交错章节", []string{"第1话_01.jpg", "第2话_01.jpg", "第1话_02.jpg"}, nil},
		{"不可信路径", []string{
			"../第1章/1.jpg", "第2章\u202e/1.jpg", "第3章<script>/1.jpg", "第4章\n/1.jpg", "第5章\xff/1.jpg",
			"第6章" + strings.Repeat("字", 200) + "/1.png", "第7章/1.jpg", "第8章/1.jpg",
		}, []kindle.Chapter{ch("第7章", 7, 0), ch("第8章", 8, 0)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := namedChapters(tc.files); !slices.Equal(got, tc.want) {
				t.Fatalf("得到 %+v，应为 %+v", got, tc.want)
			}
		})
	}
}

func TestNamedChaptersLimit(t *testing.T) {
	files := make([]string, 4097)
	for i := range files {
		files[i] = fmt.Sprintf("第%d话_001.jpg", i)
	}
	if got := namedChapters(files); len(got) != 0 {
		t.Fatalf("目录超限后仍返回 %d 条", len(got))
	}
}
