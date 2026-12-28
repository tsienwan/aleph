// Package kindle 只读处理单卷 Palm 数据库中的未加密 MOBI 和独立 KF8。
// ReaderAt 可能通过网络读取，记录表、首记录与正文按连续区间读取，不逐图查头。
package kindle

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var (
	ErrEncrypted   = errors.New("这本书已加密，请使用授权阅读器")
	ErrUnsupported = errors.New("暂不支持这本书的格式或大小")
	ErrCompression = fmt.Errorf("%w（HUFF/CDIC 压缩）", ErrUnsupported)
	ErrHybrid      = fmt.Errorf("%w（MOBI 与 KF8 混合版）", ErrUnsupported)
	ErrInvalid     = errors.New("图书文件不完整或记录异常")
	be             = binary.BigEndian
)

const (
	maxText  = 16 << 20
	maxImage = 32 << 20
	maxPages = 4096
)

// Page 指向原始文件中的图片记录。未检查实际内容时 Ext 留空，提供图片前仍须核对文件头。
type Page struct {
	Offset, Size int64
	Ext          string
}

type book struct {
	r                               io.ReaderAt
	offsets                         []int64 // 末尾补文件大小，简化最后一条记录的边界处理
	header                          []byte
	version                         uint32
	compression                     uint16
	textSize, textCount             int
	firstImage, endImage, thumbnail int
}

func read(r io.ReaderAt, offset, size int64) ([]byte, error) {
	data := make([]byte, size)
	n, err := r.ReadAt(data, offset)
	if n != len(data) {
		if err != nil && err != io.EOF {
			return nil, err
		}
		return nil, ErrInvalid
	}
	return data, nil
}

// Format 与保存前的检查共用同一套记录和加密校验。只识别容器，不要求一定有漫画页。
func Format(r io.ReaderAt, size int64) (string, error) {
	b, err := open(r, size)
	if err != nil {
		return "", err
	}
	if b.version == 8 {
		return "azw3", nil
	}
	return "mobi", nil
}

func open(r io.ReaderAt, size int64) (*book, error) {
	if r == nil || size < 94 {
		return nil, ErrInvalid
	}
	if size > 1<<32-1 {
		return nil, ErrUnsupported
	}
	head, err := read(r, 0, 78)
	if err != nil {
		return nil, err
	}
	count := int(be.Uint16(head[76:]))
	if string(head[60:68]) != "BOOKMOBI" || string(head[:2]) == "MZ" || head[0] == '<' ||
		count < 2 || 78+int64(count)*8 >= size {
		return nil, ErrInvalid
	}
	table, err := read(r, 78, int64(count)*8)
	if err != nil {
		return nil, err
	}
	offsets := make([]int64, count+1)
	prev := int64(77 + len(table))
	for i := range count {
		pos := int64(be.Uint32(table[i*8:]))
		if pos <= prev || pos >= size {
			return nil, ErrInvalid
		}
		offsets[i], prev = pos, pos
	}
	offsets[count] = size
	n := offsets[1] - offsets[0]
	if n < 40 || n > 1<<20 {
		return nil, ErrInvalid
	}
	rec, err := read(r, offsets[0], n)
	if err != nil {
		return nil, err
	}
	if be.Uint16(rec[12:]) != 0 {
		return nil, ErrEncrypted
	}
	end := 16 + int64(be.Uint32(rec[20:]))
	if string(rec[16:20]) != "MOBI" || end < 40 || end > n {
		return nil, ErrInvalid
	}
	h := rec[:end]
	b := &book{
		r: r, offsets: offsets, header: h, version: be.Uint32(h[36:]),
		compression: be.Uint16(h), textSize: int(be.Uint32(h[4:])), textCount: int(be.Uint16(h[8:])),
		firstImage: count, endImage: count, thumbnail: -1,
	}
	if b.version < 1 || b.version > 8 {
		return nil, ErrUnsupported
	}
	if b.textCount >= count || b.textSize < 0 || (b.textCount == 0) != (b.textSize == 0) {
		return nil, ErrInvalid
	}
	if b.textCount > 0 && b.compression != 1 && b.compression != 2 && b.compression != 17480 {
		return nil, ErrUnsupported
	}
	if len(h) >= 184 {
		drm := be.Uint32(h[168:])
		if drm != 0 && drm != 0xffffffff || be.Uint32(h[172:]) != 0 || be.Uint32(h[176:]) != 0 {
			return nil, ErrEncrypted
		}
	}
	if len(h) >= 112 {
		first := be.Uint32(h[108:])
		if first != 0 && first != 0xffffffff {
			if first > uint32(count) || first <= uint32(b.textCount) {
				return nil, ErrInvalid
			}
			b.firstImage = int(first)
		}
	}
	// 图像之后常跟有排版数据、索引和其他附加记录。
	for _, field := range []int{192, 200, 208, 248} {
		if field+4 > len(h) || field == 192 && b.version != 8 {
			continue
		}
		idx := be.Uint32(h[field:])
		if idx > uint32(b.firstImage) && idx < uint32(b.endImage) {
			b.endImage = int(idx)
		}
	}
	if len(h) >= 132 && be.Uint32(h[128:])&0x40 != 0 {
		if err := b.metadata(rec[end:]); err != nil {
			return nil, err
		}
	}
	// 部分混合版缺少 EXTH 121。只对长度恰好为 8、后跟疑似卷头的记录核对
	// BOUNDARY，限制额外读取次数，避免用伪造的记录表制造大量远端请求。
	if b.version < 8 {
		probes := 0
		for i := b.textCount + 1; i+1 < count; i++ {
			if offsets[i+1]-offsets[i] != 8 || offsets[i+2]-offsets[i+1] < 40 {
				continue
			}
			if probes >= 2 {
				return nil, ErrUnsupported
			}
			probes++
			marker, err := read(r, offsets[i], 8)
			if err != nil {
				return nil, err
			}
			if string(marker) == "BOUNDARY" {
				return nil, ErrHybrid
			}
		}
	}
	return b, nil
}

func (b *book) metadata(data []byte) error {
	if len(data) < 12 || string(data[:4]) != "EXTH" {
		return ErrInvalid
	}
	n, count := be.Uint32(data[4:]), be.Uint32(data[8:])
	if n < 12 || n > uint32(len(data)) || count > 4096 {
		return ErrInvalid
	}
	data = data[12:n]
	var boundary uint32
	for range count {
		if len(data) < 8 {
			return ErrInvalid
		}
		kind, length := be.Uint32(data), be.Uint32(data[4:])
		if length < 8 || length > uint32(len(data)) {
			return ErrInvalid
		}
		if kind == 121 || kind == 202 {
			if length != 12 {
				return ErrInvalid
			}
			value := be.Uint32(data[8:])
			if value != 0xffffffff {
				if kind == 121 {
					// 拆分后的独立 KF8 有时保留旧边界编号，实际已落在图片区。
					// 只核验一个编号，避免重复字段导致过多网盘请求。
					if boundary != 0 || b.version != 8 || value < uint32(b.firstImage) || value >= uint32(b.endImage) ||
						b.offsets[value+1]-b.offsets[value] < 12 || b.offsets[value]-b.offsets[value-1] == 8 {
						return ErrHybrid
					}
					boundary = value
				} else if value < uint32(b.endImage-b.firstImage) {
					b.thumbnail = b.firstImage + int(value)
				}
			}
		}
		data = data[length:]
	}
	if boundary != 0 {
		h, err := read(b.r, b.offsets[boundary], 12)
		if err != nil {
			return err
		}
		if imageExt(h) == "" {
			return ErrHybrid
		}
	}
	return nil
}
