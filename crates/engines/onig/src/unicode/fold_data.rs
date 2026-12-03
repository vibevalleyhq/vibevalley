use std::sync::OnceLock;

// Binary layout (little-endian):
//   [pool_count: u32][groups_count: u32][map_count: u32][multi_pool_count: u32][multi_count: u32]
//   fold1_pool:      pool_count       * u32
//   fold1_groups:    groups_count     * (off: u16, cnt: u8)
//   fold1_map:       map_count        * (cp: u32, gid: u16)
//   fold_multi_pool: multi_pool_count * u32
//   fold_multi:      multi_count      * (cp: u32, off: u16, cnt: u8)
const FOLD_BIN: &[u8] = include_bytes!("data/fold.bin");

pub struct FoldTables {
    pub fold1_pool: Box<[u32]>,
    pub fold1_groups: Box<[(u16, u8)]>,
    pub fold1_map: Box<[(u32, u16)]>,
    pub fold_multi_pool: Box<[u32]>,
    pub fold_multi: Box<[(u32, u16, u8)]>,
}

#[inline]
fn read_u32(bytes: &[u8], off: usize) -> u32 {
    u32::from_le_bytes([bytes[off], bytes[off + 1], bytes[off + 2], bytes[off + 3]])
}

#[inline]
fn read_u16(bytes: &[u8], off: usize) -> u16 {
    u16::from_le_bytes([bytes[off], bytes[off + 1]])
}

pub fn fold_tables() -> &'static FoldTables {
    static TABLES: OnceLock<FoldTables> = OnceLock::new();
    TABLES.get_or_init(|| {
        let pool_count = read_u32(FOLD_BIN, 0) as usize;
        let groups_count = read_u32(FOLD_BIN, 4) as usize;
        let map_count = read_u32(FOLD_BIN, 8) as usize;
        let multi_pool_count = read_u32(FOLD_BIN, 12) as usize;
        let multi_count = read_u32(FOLD_BIN, 16) as usize;

        let mut pos = 20;
        let mut fold1_pool = Vec::with_capacity(pool_count);
        for _ in 0..pool_count {
            fold1_pool.push(read_u32(FOLD_BIN, pos));
            pos += 4;
        }

        let mut fold1_groups = Vec::with_capacity(groups_count);
        for _ in 0..groups_count {
            fold1_groups.push((read_u16(FOLD_BIN, pos), FOLD_BIN[pos + 2]));
            pos += 3;
        }

        let mut fold1_map = Vec::with_capacity(map_count);
        for _ in 0..map_count {
            fold1_map.push((read_u32(FOLD_BIN, pos), read_u16(FOLD_BIN, pos + 4)));
            pos += 6;
        }

        let mut fold_multi_pool = Vec::with_capacity(multi_pool_count);
        for _ in 0..multi_pool_count {
            fold_multi_pool.push(read_u32(FOLD_BIN, pos));
            pos += 4;
        }

        let mut fold_multi = Vec::with_capacity(multi_count);
        for _ in 0..multi_count {
            fold_multi.push((read_u32(FOLD_BIN, pos), read_u16(FOLD_BIN, pos + 4), FOLD_BIN[pos + 6]));
            pos += 7;
        }

        FoldTables {
            fold1_pool: fold1_pool.into_boxed_slice(),
            fold1_groups: fold1_groups.into_boxed_slice(),
            fold1_map: fold1_map.into_boxed_slice(),
            fold_multi_pool: fold_multi_pool.into_boxed_slice(),
            fold_multi: fold_multi.into_boxed_slice(),
        }
    })
}
