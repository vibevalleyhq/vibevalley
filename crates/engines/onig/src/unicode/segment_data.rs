// Binary layout (little-endian):
//   [egcb_count: u32][wb_count: u32]
//   egcb_ranges: egcb_count * (lo: u32, hi: u32, kind: u8)
//   wb_ranges:   wb_count   * (lo: u32, hi: u32, kind: u8)
const SEGMENT_BIN: &[u8] = include_bytes!("data/segment.bin");

#[inline]
fn read_u32(bytes: &[u8], off: usize) -> u32 {
    u32::from_le_bytes([bytes[off], bytes[off + 1], bytes[off + 2], bytes[off + 3]])
}

fn lookup_table(start: usize, count: usize, cp: u32) -> u8 {
    let mut low = 0usize;
    let mut high = count;
    while low < high {
        let mid = (low + high) >> 1;
        let hi = read_u32(SEGMENT_BIN, start + mid * 9 + 4);
        if cp > hi {
            low = mid + 1;
        } else {
            high = mid;
        }
    }
    if low < count {
        let entry = start + low * 9;
        let lo = read_u32(SEGMENT_BIN, entry);
        if cp >= lo {
            return SEGMENT_BIN[entry + 8];
        }
    }
    0
}

#[inline]
pub fn egcb_type(cp: u32) -> u8 {
    let egcb_count = read_u32(SEGMENT_BIN, 0) as usize;
    lookup_table(8, egcb_count, cp)
}

#[inline]
pub fn wb_type(cp: u32) -> u8 {
    let egcb_count = read_u32(SEGMENT_BIN, 0) as usize;
    let wb_count = read_u32(SEGMENT_BIN, 4) as usize;
    lookup_table(8 + egcb_count * 9, wb_count, cp)
}
