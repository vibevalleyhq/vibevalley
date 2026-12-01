fn main() {
    let meta = vibevalley_rich::metadata::rich_metadata();
    println!("{}", serde_json::to_string_pretty(&meta).expect("serialize rich metadata"));
}
