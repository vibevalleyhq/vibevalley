use std::cmp::Ordering;
use std::sync::OnceLock;

pub const CTYPE_NEWLINE: u16 = 0;
pub const CTYPE_ALPHA: u16 = 1;
pub const CTYPE_BLANK: u16 = 2;
pub const CTYPE_CNTRL: u16 = 3;
pub const CTYPE_DIGIT: u16 = 4;
pub const CTYPE_GRAPH: u16 = 5;
pub const CTYPE_LOWER: u16 = 6;
pub const CTYPE_PRINT: u16 = 7;
pub const CTYPE_PUNCT: u16 = 209;
pub const CTYPE_SPACE: u16 = 9;
pub const CTYPE_UPPER: u16 = 10;
pub const CTYPE_XDIGIT: u16 = 11;
pub const CTYPE_WORD: u16 = 12;
pub const CTYPE_ALNUM: u16 = 13;
pub const CTYPE_ASCII: u16 = 14;
pub const CTYPE_ANY: u16 = 20;
pub const CTYPE_ASSIGNED: u16 = 23;
pub const CTYPE_L: u16 = 131;
pub const CTYPE_M: u16 = 149;
pub const CTYPE_N: u16 = 173;
pub const CTYPE_PC: u16 = 215;
pub const CTYPE_ZS: u16 = 289;
pub const CTYPE_ZL: u16 = 287;
pub const CTYPE_ZP: u16 = 288;
pub const CTYPE_EXTENDEDPICTOGRAPHIC: u16 = 81;

// Binary layout (little-endian):
//   [ranges_count: u32][slices_count: u32][names_count: u32]
//   ranges:     ranges_count * (lo: u32, hi: u32)
//   slices:     slices_count * (off: u32, cnt: u16)
//   name_index: names_count  * (name_off: u32, name_len: u16, ctype: u16)
//   name_blob:  concatenated ASCII property names
const PROPS_BIN: &[u8] = include_bytes!("data/props.bin");

#[inline]
fn read_u32(bytes: &[u8], off: usize) -> u32 {
    u32::from_le_bytes([bytes[off], bytes[off + 1], bytes[off + 2], bytes[off + 3]])
}

#[inline]
fn read_u16(bytes: &[u8], off: usize) -> u16 {
    u16::from_le_bytes([bytes[off], bytes[off + 1]])
}

fn prop_ranges() -> &'static [(u32, u32)] {
    static RANGES: OnceLock<Box<[(u32, u32)]>> = OnceLock::new();
    RANGES.get_or_init(|| {
        let count = read_u32(PROPS_BIN, 0) as usize;
        let mut out = Vec::with_capacity(count);
        let mut pos = 12;
        for _ in 0..count {
            let lo = read_u32(PROPS_BIN, pos);
            let hi = read_u32(PROPS_BIN, pos + 4);
            out.push((lo, hi));
            pos += 8;
        }
        out.into_boxed_slice()
    })
}

pub fn ctype_ranges(ctype: u16) -> &'static [(u32, u32)] {
    let ranges_count = read_u32(PROPS_BIN, 0) as usize;
    let slice_pos = 12 + ranges_count * 8 + ctype as usize * 6;
    let off = read_u32(PROPS_BIN, slice_pos) as usize;
    let cnt = read_u16(PROPS_BIN, slice_pos + 4) as usize;
    &prop_ranges()[off..off + cnt]
}

pub fn lookup_prop_name(norm: &str) -> Option<u16> {
    let ranges_count = read_u32(PROPS_BIN, 0) as usize;
    let slices_count = read_u32(PROPS_BIN, 4) as usize;
    let names_count = read_u32(PROPS_BIN, 8) as usize;
    let index_start = 12 + ranges_count * 8 + slices_count * 6;
    let blob_start = index_start + names_count * 8;
    let target = norm.as_bytes();

    let mut low = 0usize;
    let mut high = names_count;
    while low < high {
        let mid = (low + high) >> 1;
        let entry = index_start + mid * 8;
        let name_off = read_u32(PROPS_BIN, entry) as usize;
        let name_len = read_u16(PROPS_BIN, entry + 4) as usize;
        let name = &PROPS_BIN[blob_start + name_off..blob_start + name_off + name_len];
        match name.cmp(target) {
            Ordering::Less => low = mid + 1,
            Ordering::Greater => high = mid,
            Ordering::Equal => return Some(read_u16(PROPS_BIN, entry + 6)),
        }
    }
    None
}
