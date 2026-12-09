#!/usr/bin/env python3
"""
纯标准库生成 macOS DMG 根目录 .DS_Store（不依赖 AppleScript / Finder GUI，无头 CI 100% 稳定）。
写入内容：
- '.' 的 bwsp（窗口大小 600x428、锁定图标视图 icnv、隐藏工具栏/侧栏/路径栏/状态栏/标签栏）
- '.' 的 icvp（backgroundType=2 + 真实 HFS+ Carbon Alias Record 指向 .background/background.tiff + 128px 大图标）
- '.' 的 vSrn（版本号 1）
- 'Nomi.app' Iloc = (170, 195)，'Applications' Iloc = (430, 195)
- '.background'、'.VolumeIcon.icns'、'.fseventsd' Iloc 移出可视区 (170, 820)

用法：python3 apps/desktop-go/packaging/mac/write-dsstore.py <mount_point> <volume_name>
"""
import os
import plistlib
import struct
import sys

# Mac HFS+ Epoch: 1904-01-01 00:00:00 UTC 与 Unix Epoch 的秒差
MAC_EPOCH_OFFSET = 2082844800


def mac_timestamp(unix_ts: float) -> int:
    return int(unix_ts) + MAC_EPOCH_OFFSET


def build_alias_record(vol_mount: str, vol_name: str, target_rel: str) -> bytes:
    """
    构造 macOS Carbon Alias Record v2（Big-Endian），供 Finder icvp backgroundImageAlias 解析。
    使用目标文件的真实 HFS+ CNID（st_ino）、父目录 CNID、卷创建时间与 POSIX 路径扩展标签（18/19）。
    """
    target_abs = os.path.join(vol_mount, target_rel)
    parent_abs = os.path.dirname(target_abs)
    vol_stat = os.stat(vol_mount)
    parent_stat = os.stat(parent_abs)
    target_stat = os.stat(target_abs)

    vol_birth = getattr(vol_stat, 'st_birthtime', vol_stat.st_mtime)
    target_birth = getattr(target_stat, 'st_birthtime', target_stat.st_mtime)

    vol_mac_bytes = vol_name.encode('mac_roman', errors='replace')[:27]
    file_name = os.path.basename(target_abs)
    file_mac_bytes = file_name.encode('mac_roman', errors='replace')[:63]

    # Carbon path: "<volName>:<rel:colon:path>"
    carbon_rel = target_rel.replace('/', ':')
    carbon_path = f'{vol_name}:{carbon_rel}'.encode('utf-8')
    vol_utf16 = vol_name.encode('utf-16be')
    file_utf16 = file_name.encode('utf-16be')

    tags = bytearray()

    def add_tag(tag_id: int, payload: bytes) -> None:
        tags.extend(struct.pack('>hH', tag_id, len(payload)))
        tags.extend(payload)
        if len(payload) & 1:
            tags.append(0)

    # Tag 0: parent directory name
    parent_name = os.path.basename(parent_abs).encode('utf-8')
    add_tag(0, parent_name)
    # Tag 1: parent directory CNID (4 bytes BE)
    add_tag(1, struct.pack('>I', parent_stat.st_ino & 0xFFFFFFFF))
    # Tag 2: Carbon full path
    add_tag(2, carbon_path)
    # Tag 14: Unicode file name (uint16 char_count + UTF-16BE)
    add_tag(14, struct.pack('>H', len(file_name)) + file_utf16)
    # Tag 15: Unicode volume name (uint16 char_count + UTF-16BE)
    add_tag(15, struct.pack('>H', len(vol_name)) + vol_utf16)
    # Tag 18: POSIX path relative to volume root (with leading '/')
    posix_rel = ('/' + target_rel.lstrip('/')).encode('utf-8')
    add_tag(18, posix_rel)
    # Tag 19: POSIX volume mount path
    add_tag(19, f'/Volumes/{vol_name}'.encode('utf-8'))
    # End marker
    tags.extend(struct.pack('>hH', -1, 0))

    # Fixed 150-byte Alias v2 header
    # struct: userType(4) + recSize(2) + version(2) + aliasKind(2)
    # + volNameLen(1) + volName(27) + volCreateDate(4) + volSig(2) + drvType(2)
    # + parDirID(4) + fileNameLen(1) + fileName(63) + fileNum(4) + fileCreateDate(4)
    # + fileType(4) + fileCreator(4) + nlvlFrom(2) + nlvlTo(2) + volAttrs(4) + volFSID(2)
    # + reserved(10)
    fixed_hdr_len = 150
    total_len = fixed_hdr_len + len(tags)
    hdr = bytearray(fixed_hdr_len)
    struct.pack_into('>IHhh', hdr, 0, 0, total_len, 2, 0)
    hdr[10] = len(vol_mac_bytes)
    hdr[11 : 11 + len(vol_mac_bytes)] = vol_mac_bytes
    struct.pack_into('>I2sH', hdr, 38, mac_timestamp(vol_birth), b'H+', 5)
    struct.pack_into('>I', hdr, 46, parent_stat.st_ino & 0xFFFFFFFF)
    hdr[50] = len(file_mac_bytes)
    hdr[51 : 51 + len(file_mac_bytes)] = file_mac_bytes
    struct.pack_into(
        '>II4s4shhIH10s',
        hdr,
        114,
        target_stat.st_ino & 0xFFFFFFFF,
        mac_timestamp(target_birth),
        b'\x00\x00\x00\x00',
        b'\x00\x00\x00\x00',
        -1,
        -1,
        0,
        0,
        b'\x00' * 10,
    )
    return bytes(hdr) + bytes(tags)


def encode_record(filename: str, code: str, dtype: str, value) -> bytes:
    name_u16 = filename.encode('utf-16be')
    out = bytearray()
    out += struct.pack('>I', len(filename))
    out += name_u16
    out += code.encode('ascii')
    out += dtype.encode('ascii')
    if dtype == 'long':
        out += struct.pack('>I', value)
    elif dtype == 'shor':
        out += struct.pack('>I', value & 0xFFFF)
    elif dtype == 'bool':
        out += struct.pack('B', 1 if value else 0)
    elif dtype == 'blob':
        out += struct.pack('>I', len(value))
        out += value
    elif dtype == 'ustr':
        u16 = value.encode('utf-16be')
        out += struct.pack('>I', len(value))
        out += u16
    else:
        raise ValueError(f'unsupported dtype {dtype}')
    return bytes(out)


def encode_iloc(x: int, y: int) -> bytes:
    return struct.pack('>IIII', x, y, 0xFFFFFFFF, 0xFFFF0000)


def build_ds_store(records: list[tuple[str, str, str, object]]) -> bytes:
    """
    严格按照 macOS 原生 .DS_Store Buddy Allocator + B-Tree 规范构建文件。
    """
    records = sorted(records, key=lambda r: (r[0].lower(), r[1]))
    rec_blobs = [encode_record(*r) for r in records]

    # B-Tree leaf node (Block 2, 4096 bytes, exp=12, offset=0x1000)
    leaf_data = struct.pack('>II', 0, len(rec_blobs)) + b''.join(rec_blobs)
    if len(leaf_data) > 4096:
        raise RuntimeError(f'DS_Store leaf overflow: {len(leaf_data)} > 4096')
    leaf_block = leaf_data.ljust(4096, b'\x00')

    # B-Tree superblock (Block 1, 32 bytes, exp=5, offset=0x0040)
    # rootNode=2, height=0 (leaf), numRecords, numNodes=1, treeNodePageSize=4096
    btree_hdr = struct.pack('>IIIII', 2, 0, len(rec_blobs), 1, 4096).ljust(32, b'\x00')

    # Allocator block (Block 0, 2048 bytes, exp=11, offset=0x2000)
    alloc_off = 0x2000
    alloc_exp = 11  # 2048 bytes
    dsdb_off = 0x0040
    dsdb_exp = 5    # 32 bytes
    leaf_off = 0x1000
    leaf_exp = 12   # 4096 bytes

    blk_addrs = [
        alloc_off | alloc_exp,
        dsdb_off | dsdb_exp,
        leaf_off | leaf_exp,
    ]

    alloc = bytearray()
    alloc.extend(struct.pack('>II', len(blk_addrs), 0))
    # 块地址表固定 256 个 uint32 槽位（1024 字节），使 TOC 固定位于偏移 1032
    for i in range(256):
        alloc.extend(struct.pack('>I', blk_addrs[i] if i < len(blk_addrs) else 0))
    # Table of contents (1 entry: 'DSDB' -> Block 1)
    alloc.extend(struct.pack('>IB', 1, 4) + b'DSDB' + struct.pack('>I', 1))

    # 32 个伙伴空闲列表桶（扣除已占用 [0x0..0x20), [0x40..0x60), [0x1000..0x2000), [0x2000..0x2800)）
    free_buckets: dict[int, list[int]] = {
        5: [0x20, 0x60],
        7: [0x80],
        8: [0x100],
        9: [0x200],
        10: [0x400],
        11: [0x800, 0x2800],
        12: [0x3000],
    }
    for exp in range(14, 31):
        free_buckets[exp] = [1 << exp]

    for exp in range(32):
        lst = free_buckets.get(exp, [])
        alloc.extend(struct.pack('>I', len(lst)))
        for off in lst:
            alloc.extend(struct.pack('>I', off))

    if len(alloc) > (1 << alloc_exp):
        raise RuntimeError('allocator block overflow')
    alloc_block = bytes(alloc).ljust(1 << alloc_exp, b'\x00')

    total_buddy_size = 0x2800
    buddy_buf = bytearray(total_buddy_size)
    struct.pack_into(
        '>4sIII16s',
        buddy_buf,
        0,
        b'Bud1',
        alloc_off,
        1 << alloc_exp,
        alloc_off,
        b'\x00' * 16,
    )
    buddy_buf[dsdb_off : dsdb_off + len(btree_hdr)] = btree_hdr
    buddy_buf[leaf_off : leaf_off + len(leaf_block)] = leaf_block
    buddy_buf[alloc_off : alloc_off + len(alloc_block)] = alloc_block

    return b'\x00\x00\x00\x01' + bytes(buddy_buf)


def main() -> None:
    if len(sys.argv) < 3:
        sys.exit('usage: write-dsstore.py <mount_point> <volume_name>')
    mount_point = os.path.abspath(sys.argv[1])
    vol_name = sys.argv[2]

    alias_bytes = build_alias_record(mount_point, vol_name, '.background/background.tiff')

    bwsp = plistlib.dumps(
        {
            'ContainerShowSidebar': False,
            'ShowPathbar': False,
            'ShowSidebar': False,
            'ShowStatusBar': False,
            'ShowTabView': False,
            'ShowToolbar': False,
            'WindowBounds': '{{200, 140}, {600, 428}}',
        },
        fmt=plistlib.FMT_BINARY,
    )

    icvp = plistlib.dumps(
        {
            'arrangeBy': 'none',
            'backgroundColorBlue': 0.8627450980392157,
            'backgroundColorGreen': 0.9098039215686274,
            'backgroundColorRed': 0.9529411764705882,
            'backgroundImageAlias': alias_bytes,
            'backgroundType': 2,
            'gridOffsetX': 0.0,
            'gridOffsetY': 0.0,
            'gridSpacing': 100.0,
            'iconSize': 128.0,
            'labelOnBottom': True,
            'showIconPreview': True,
            'showItemInfo': False,
            'textSize': 13.0,
            'viewOptionsVersion': 1,
        },
        fmt=plistlib.FMT_BINARY,
    )

    records = [
        ('.', 'bwsp', 'blob', bwsp),
        ('.', 'icvp', 'blob', icvp),
        ('.', 'vSrn', 'long', 1),
        ('.VolumeIcon.icns', 'Iloc', 'blob', encode_iloc(170, 820)),
        ('.background', 'Iloc', 'blob', encode_iloc(260, 820)),
        ('.fseventsd', 'Iloc', 'blob', encode_iloc(350, 820)),
        ('Applications', 'Iloc', 'blob', encode_iloc(430, 195)),
        ('Nomi.app', 'Iloc', 'blob', encode_iloc(170, 195)),
    ]

    ds_bytes = build_ds_store(records)
    ds_path = os.path.join(mount_point, '.DS_Store')
    with open(ds_path, 'wb') as f:
        f.write(ds_bytes)
    print(f'wrote {ds_path} ({len(ds_bytes)} bytes, alias={len(alias_bytes)} bytes)')


if __name__ == '__main__':
    main()
