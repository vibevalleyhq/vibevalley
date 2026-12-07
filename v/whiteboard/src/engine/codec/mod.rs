mod board_file;
mod decode;
mod encode;
#[cfg(feature = "paint")]
mod json_canvas;
pub mod wire;

pub use board_file::{
    BoardCodecError, board_file_entries, decode_board_json, encode_board_json, encode_board_meta_value, grid_style_from_value, grid_style_str,
    parse_board_json, viewport_from_value,
};
pub use decode::{
    decode_board_entries, decode_element, decode_element_value, decode_meta, decode_presence, decode_presences_json, decode_presences_wire,
    merge_live_presences,
};
pub use encode::{
    encode_element_delete, encode_element_json, encode_element_patch, encode_element_value, encode_element_write, encode_meta_write, encode_presence_write,
};
#[cfg(feature = "paint")]
pub use json_canvas::import_json_canvas;
pub use wire::{CodecError, WhiteboardEntry, WhiteboardEntryKind, WhiteboardEntryOp, WhiteboardWriteInput, WirePresence};
