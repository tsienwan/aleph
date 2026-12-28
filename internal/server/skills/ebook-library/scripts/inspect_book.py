"""只读检查本地书籍或外层 ZIP。结果只用于选版，不代表文件安全可执行。"""
import codecs
import json
from pathlib import Path, PurePosixPath
import stat
import struct
import sys
import unicodedata
import zipfile

MIB = 1024 * 1024
BOOKS = {".epub", ".pdf", ".txt", ".azw3", ".mobi", ".cbz", ".fb2", ".djvu"}
IMAGES = {".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif"}
RESERVED = {"con", "prn", "aux", "nul", *(f"{x}{i}" for x in ("com", "lpt") for i in range(1, 10))}


def review(reason):
    return {"action": "review", "reason": reason}


def inspect_azw3(f, head):
    # 只检查 Palm 数据库的记录边界和独立 KF8 头，不展开正文和图片。
    if len(head) < 94 or head[60:68] != b"BOOKMOBI":
        return review("缺少 Kindle 文件头")
    count = int.from_bytes(head[76:78], "big")
    size = f.seek(0, 2)
    if count < 2 or 78 + count * 8 > size:
        return review("Kindle 记录表不完整")
    f.seek(78)
    table = f.read(count * 8)
    if len(table) != count * 8:
        return review("Kindle 记录表读取失败")
    offsets = [offset for offset, _ in struct.iter_unpack(">II", table)]
    if (offsets[0] < 78 + len(table) or offsets[-1] >= size
            or any(a >= b for a, b in zip(offsets, offsets[1:]))):
        return review("Kindle 记录位置异常")
    f.seek(offsets[0])
    record = f.read(40)
    if len(record) < 40 or record[16:20] != b"MOBI":
        return review("缺少 MOBI 文件头")
    length = int.from_bytes(record[20:24], "big")
    if length < 24 or 16 + length > offsets[1] - offsets[0]:
        return review("MOBI 文件头长度异常")
    if int.from_bytes(record[36:40], "big") != 8:
        return review("未确认独立 KF8，可能是旧版 MOBI、混合格式或扩展名不符")
    if record[12:14] != b"\x00\x00":
        return {**review("文件头标记了加密，请用已授权的阅读器打开"), "format": "AZW3"}
    return {"action": "keep", "format": "AZW3"}


def inspect_zip(f, size, ext):
    # 限制读取目录之前的内存占用。分卷、ZIP64 和格式异常的包交给人工判断。
    f.seek(max(0, size - 65557))
    tail = f.read()
    i = tail.rfind(b"PK\x05\x06")
    if i < 0 or len(tail) - i < 22:
        return review("缺少完整的 ZIP 目录")
    disk, first, local, count, length, offset, comment = struct.unpack_from("<4H2IH", tail, i + 4)
    if (disk or first or local != count or not 0 < count <= 4096 or length > 4 * MIB
            or offset + length + 22 + comment != size or len(tail) - i != 22 + comment
            or tail[max(0, i-20):i].startswith(b"PK\x06\x07")):
        return review("目录异常、过大或需要分卷处理")
    with zipfile.ZipFile(f) as z:
        infos = z.infolist()
        if len(infos) != count:
            return review("ZIP 条目数量不符")
        seen, files, total = set(), [], 0
        for item in infos:
            name = unicodedata.normalize("NFC", item.orig_filename)
            parts = name.removesuffix("/").split("/")
            if ("\\" in name or ":" in name or len(name) > 512
                    or any(unicodedata.category(c).startswith("C") for c in name)
                    or any(not p or p.endswith((".", " ")) or p.split(".")[0].casefold() in RESERVED for p in parts)
                    or name.rstrip("/").casefold() in seen
                    or stat.S_IFMT(item.external_attr >> 16) not in (0, stat.S_IFREG, stat.S_IFDIR)
                    or item.flag_bits & 1):
                return review("包内含异常路径、重名、链接或加密条目")
            seen.add(name.rstrip("/").casefold())
            total += item.file_size
            if total > 512 * MIB or item.file_size > max(4 * MIB, 200 * item.compress_size):
                return review("预计展开体积或比例过大")
            if not item.is_dir():
                files.append(item.filename)
        if "mimetype" in files and "META-INF/container.xml" in files:
            mime = z.getinfo("mimetype")
            if ext in {".epub", ".zip"} and mime.file_size == 20 and z.read(mime) == b"application/epub+zip":
                return {"action": "keep", "format": "EPUB"}
            return review("EPUB 标识或扩展名异常")
        if ext not in {".cbz", ".zip"}:
            return review("压缩包与所标注格式不符")
        types = [PurePosixPath(n).suffix.lower() for n in files]
        if files and all(t in IMAGES or n.casefold() == "comicinfo.xml" for t, n in zip(types, files)) and any(t in IMAGES for t in types):
            return {"action": "keep", "format": "CBZ" if ext == ".cbz" else "ZIP 图片集"}
        if ext != ".zip" or not files or not all(t in BOOKS or t in IMAGES for t in types):
            return review("内容与扩展名不符或混有未知文件")
        choices = [n for n, t in zip(files, types) if t in BOOKS]
        if 0 < len(choices) <= 50:
            return {"action": "select", "members": choices}
        return review("可选书籍数量异常")


def inspect(path):
    if path.is_symlink() or not path.is_file():
        return review("仅接受已授权的普通文件")
    ext = path.suffix.lower()
    with path.open("rb") as f:
        head = f.read(4096)
        if ext == ".azw3":
            return inspect_azw3(f, head)
        if head.startswith(b"PK\x03\x04"):
            return inspect_zip(f, f.seek(0, 2), ext)
        if ext == ".pdf" and head.startswith(b"%PDF-"):
            return {"action": "keep", "format": "PDF"}
        if ext == ".txt" and head and b"\x00" not in head:
            # 预览边界可能落在一个汉字中间，只在文件确实结束时检查尾部残缺。
            try:
                decoder = codecs.getincrementaldecoder("utf-8-sig")()
                text = decoder.decode(head, final=not f.read(1)).strip().lower()
            except UnicodeDecodeError:
                return review("文本编码需要核实")
            if text and not text.startswith(("<", "{", "[")):
                return {"action": "keep", "format": "TXT"}
    return review("空文件、未知格式或下载到了网页，请核实")


if __name__ == "__main__":
    try:
        result = inspect(Path(sys.argv[1])) if len(sys.argv) == 2 else review("请提供一个文件")
    except (OSError, zipfile.BadZipFile, RuntimeError, ValueError, EOFError, NotImplementedError):
        result = review("文件无法读取或压缩格式异常")
    print(json.dumps(result, ensure_ascii=True))
