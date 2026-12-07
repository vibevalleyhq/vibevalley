// project_sound.rs: pure-Rust multi-stem mixing, voice detection & cached ducking, BS.1770 loudness,
// 4x true-peak limiting, waveform peaks, and concurrent stem + master WAV writing.

use std::collections::BTreeMap;
use std::ffi::{CStr, CString, c_char, c_void};
use std::fs;
use std::path::{Path, PathBuf};
use std::slice;

use crate::AudioError;
use crate::dsp::mix::{ClipMixInput, Limiter, Loudness, Waveform, detect_speech, duck_envelope, mix_stem};
use crate::dsp::sound_generated::{LAYER_NAMES, ProjectSoundSpec, SAMPLE_RATE, SoundClipSpec, SoundMasterSpec};
use crate::dsp::wav::{write_wav_f32, write_wav_i16};

/// Stereo source slice borrowed from Swift (or constructed in tests).
#[derive(Clone, Copy)]
pub struct StereoSource<'a> {
    pub left: &'a [f32],
    pub right: &'a [f32],
}

/// Result of mixing and writing a `ProjectSoundSpec`.
#[derive(Debug, Clone, PartialEq)]
pub struct ProjectSoundRenderOutput {
    pub master_path: PathBuf,
    pub stem_paths: BTreeMap<String, PathBuf>,
    pub waves: BTreeMap<String, Vec<f32>>,
}

/// Computes `base` with its single extension replaced by `<name>.wav` (matching `URL.deletingPathExtension()`).
pub fn sibling_wav_path(base: &Path, name: &str) -> PathBuf {
    let file_name = base.file_name().and_then(|n| n.to_str()).unwrap_or("sound");
    let stem = match file_name.rfind('.') {
        Some(idx) if idx > 0 => &file_name[..idx],
        _ => file_name,
    };
    let next_name = format!("{stem}.{name}.wav");
    match base.parent() {
        Some(parent) if !parent.as_os_str().is_empty() => parent.join(next_name),
        _ => PathBuf::from(next_name),
    }
}

fn resolve_clip_source<'a>(
    clip: &SoundClipSpec,
    file_sources: &[(&str, StereoSource<'a>)],
    drawn_clips: &[(i64, StereoSource<'a>)],
    drawn_events: Option<StereoSource<'a>>,
) -> Result<StereoSource<'a>, AudioError> {
    if let Some(k) = clip.draw {
        if k < 0 {
            return drawn_events.ok_or(AudioError::MissingDrawnEvents);
        }
        return drawn_clips
            .iter()
            .find(|(idx, _)| *idx == k)
            .map(|(_, s)| *s)
            .ok_or(AudioError::MissingDrawnClip(k));
    }
    let src = clip.src.as_deref().unwrap_or("");
    file_sources
        .iter()
        .find(|(key, _)| *key == src)
        .map(|(_, s)| *s)
        .ok_or_else(|| AudioError::MissingSourceFile(src.to_owned()))
}

fn build_stem(clips: &[(&SoundClipSpec, StereoSource<'_>, Option<&[f32]>)], frames: usize) -> (Vec<f32>, Vec<f32>) {
    if clips.len() == 1 {
        let (c, src, duck_env) = clips[0];
        let src_len = src.left.len().min(src.right.len());
        if !c.loop_clip
            && duck_env.is_none()
            && c.at == 0.0
            && c.from == 0.0
            && c.gain == 0.0
            && c.fade_in == 0.0
            && c.fade_out == 0.0
            && c.length.is_none()
            && src_len == frames
            && frames > 0
        {
            return (src.left[..frames].to_vec(), src.right[..frames].to_vec());
        }
    }
    if frames == 0 {
        return (Vec::new(), Vec::new());
    }
    let inputs: Vec<ClipMixInput<'_>> = clips
        .iter()
        .map(|(c, src, duck_env)| ClipMixInput {
            at: c.at,
            gain: c.gain,
            fade_in: c.fade_in,
            fade_out: c.fade_out,
            from: c.from,
            length: c.length,
            loop_clip: c.loop_clip,
            src_left: src.left,
            src_right: src.right,
            duck_env: *duck_env,
        })
        .collect();
    mix_stem(&inputs, frames)
}

fn scale_stereo(left: &mut [f32], right: &mut [f32], gain: f32) {
    if gain == 1.0 {
        return;
    }
    for s in left {
        *s = *s * gain;
    }
    for s in right {
        *s = *s * gain;
    }
}

/// Mixes stems, computes master loudness/limiting + optional waveforms, and writes stem & master WAVs concurrently.
pub fn render_project_sound(
    spec: &ProjectSoundSpec,
    duration: f64,
    base_path: &Path,
    include_waves: bool,
    write_stems: bool,
    file_sources: &[(&str, StereoSource<'_>)],
    drawn_clips: &[(i64, StereoSource<'_>)],
    drawn_events: Option<StereoSource<'_>>,
) -> Result<ProjectSoundRenderOutput, AudioError> {
    if let Some(parent) = base_path.parent()
        && !parent.as_os_str().is_empty()
    {
        fs::create_dir_all(parent).map_err(|source| AudioError::CreateDir {
            path: parent.to_path_buf(),
            source,
        })?;
    }
    let frames = ((duration * SAMPLE_RATE).round() as isize).max(0) as usize;

    let mut stems: BTreeMap<String, (Vec<f32>, Vec<f32>)> = BTreeMap::new();
    if !spec.voice.is_empty() {
        let mut voice_clips = Vec::with_capacity(spec.voice.len());
        for c in &spec.voice {
            let src = resolve_clip_source(c, file_sources, drawn_clips, drawn_events)?;
            voice_clips.push((c, src, None));
        }
        stems.insert("voice".to_owned(), build_stem(&voice_clips, frames));
    }

    let needs_speech = spec.music.iter().any(|c| c.duck.is_some());
    let speech = if needs_speech {
        stems.get("voice").map(|(l, r)| detect_speech(l, r)).unwrap_or_default()
    } else {
        Vec::new()
    };

    if !spec.music.is_empty() {
        let mut duck_cache: BTreeMap<u64, Vec<f32>> = BTreeMap::new();
        for c in &spec.music {
            if let Some(by) = c.duck {
                duck_cache.entry(by.to_bits()).or_insert_with(|| duck_envelope(&speech, by, frames));
            }
        }
        let mut music_clips = Vec::with_capacity(spec.music.len());
        for c in &spec.music {
            let src = resolve_clip_source(c, file_sources, drawn_clips, drawn_events)?;
            let env = c.duck.and_then(|by| duck_cache.get(&by.to_bits()).map(Vec::as_slice));
            music_clips.push((c, src, env));
        }
        stems.insert("music".to_owned(), build_stem(&music_clips, frames));
    }

    let events_synthetic = SoundClipSpec {
        src: None,
        draw: Some(-1),
        at: 0.0,
        gain: 0.0,
        fade_in: 0.0,
        fade_out: 0.0,
        from: 0.0,
        length: None,
        loop_clip: false,
        duck: None,
    };
    let mut effect_clips = Vec::with_capacity(spec.effects.len() + usize::from(drawn_events.is_some()));
    for c in &spec.effects {
        let src = resolve_clip_source(c, file_sources, drawn_clips, drawn_events)?;
        effect_clips.push((c, src, None));
    }
    if let Some(ev_src) = drawn_events {
        effect_clips.push((&events_synthetic, ev_src, None));
    }
    if !effect_clips.is_empty() {
        stems.insert("effects".to_owned(), build_stem(&effect_clips, frames));
    }

    if stems.is_empty() {
        return Err(AudioError::EmptyProjectSound);
    }

    let mut stem_paths = BTreeMap::new();
    if write_stems {
        for layer in stems.keys() {
            stem_paths.insert(layer.clone(), sibling_wav_path(base_path, layer));
        }
    }
    let master_path = sibling_wav_path(base_path, "sound");

    let mut master_result: Result<BTreeMap<String, Vec<f32>>, AudioError> = Ok(BTreeMap::new());
    let mut stem_write_errors: Vec<AudioError> = Vec::new();

    std::thread::scope(|scope| {
        let mut handles = Vec::new();
        if write_stems {
            for (layer, (sl, sr)) in &stems {
                let path = stem_paths.get(layer).expect("stem path exists");
                let sl_ref = sl.as_slice();
                let sr_ref = sr.as_slice();
                handles.push(scope.spawn(move || write_wav_f32(path, sl_ref, sr_ref, SAMPLE_RATE as u32)));
            }
        }

        master_result = (|| -> Result<BTreeMap<String, Vec<f32>>, AudioError> {
            let mut sum: Option<(Vec<f32>, Vec<f32>)> = None;
            for &layer in LAYER_NAMES {
                let Some((sl, sr)) = stems.get(layer) else {
                    continue;
                };
                match &mut sum {
                    None => sum = Some((sl.clone(), sr.clone())),
                    Some((acc_l, acc_r)) => {
                        crate::dsp::simd::add_into_f32(acc_l, sl);
                        crate::dsp::simd::add_into_f32(acc_r, sr);
                    }
                }
            }
            let (mut sum_l, mut sum_r) = sum.unwrap_or_else(|| (vec![0.0f32; frames], vec![0.0f32; frames]));

            if let Some(target) = spec.master.loudness
                && let Some(measured) = Loudness::integrated(&sum_l, &sum_r, 0, None)
            {
                let gain = 10.0f64.powf((target - measured) / 20.0) as f32;
                scale_stereo(&mut sum_l, &mut sum_r, gain);
            }

            let ceiling = 10.0f64.powf(spec.master.peak.min(0.0) / 20.0) as f32;
            let (mixed_l, mixed_r) = Limiter::limited(&sum_l, &sum_r, ceiling, 0.005, 0.05).unwrap_or((sum_l, sum_r));

            write_wav_i16(&master_path, &mixed_l, &mixed_r, SAMPLE_RATE as u32)?;

            let mut waves = BTreeMap::new();
            if include_waves {
                for (layer, (sl, sr)) in &stems {
                    waves.insert(layer.clone(), Waveform::peaks(sl, sr, Some(duration), 2000));
                }
                waves.insert("master".to_owned(), Waveform::peaks(&mixed_l, &mixed_r, Some(duration), 2000));
            }
            Ok(waves)
        })();

        for handle in handles {
            match handle.join() {
                Ok(Ok(())) => {}
                Ok(Err(e)) => stem_write_errors.push(e),
                Err(_) => stem_write_errors.push(AudioError::StemWriterPanicked),
            }
        }
    });

    if let Some(err) = stem_write_errors.into_iter().next() {
        return Err(err);
    }
    let waves = master_result?;

    Ok(ProjectSoundRenderOutput {
        master_path,
        stem_paths,
        waves,
    })
}

// ---- Minimal zero-dependency JSON parser for ProjectSoundSpec ----

#[derive(Debug, Clone)]
enum JsonVal {
    Null,
    Bool(bool),
    Num(f64),
    Str(String),
    Arr(Vec<JsonVal>),
    Obj(Vec<(String, JsonVal)>),
}

impl JsonVal {
    fn as_obj(&self) -> Option<&[(String, JsonVal)]> {
        match self {
            Self::Obj(entries) => Some(entries),
            _ => None,
        }
    }

    fn as_arr(&self) -> Option<&[JsonVal]> {
        match self {
            Self::Arr(items) => Some(items),
            _ => None,
        }
    }

    fn get(&self, key: &str) -> Option<&JsonVal> {
        self.as_obj()?.iter().find(|(k, _)| k == key).map(|(_, v)| v)
    }

    fn as_str(&self) -> Option<&str> {
        match self {
            Self::Str(s) => Some(s),
            _ => None,
        }
    }

    fn as_f64(&self) -> Option<f64> {
        match self {
            Self::Num(n) => Some(*n),
            _ => None,
        }
    }

    fn as_i64(&self) -> Option<i64> {
        let n = self.as_f64()?;
        if n.is_finite() && n.fract() == 0.0 && n >= (i64::MIN as f64) && n <= (i64::MAX as f64) {
            Some(n as i64)
        } else {
            None
        }
    }

    fn as_bool(&self) -> Option<bool> {
        match self {
            Self::Bool(b) => Some(*b),
            _ => None,
        }
    }

    fn is_null(&self) -> bool {
        matches!(self, Self::Null)
    }
}

struct JsonParser<'a> {
    bytes: &'a [u8],
    pos: usize,
}

impl<'a> JsonParser<'a> {
    fn new(src: &'a str) -> Self {
        Self { bytes: src.as_bytes(), pos: 0 }
    }

    fn skip_ws(&mut self) {
        while self.pos < self.bytes.len() && matches!(self.bytes[self.pos], b' ' | b'\t' | b'\n' | b'\r') {
            self.pos += 1;
        }
    }

    fn peek(&self) -> Option<u8> {
        self.bytes.get(self.pos).copied()
    }

    fn next(&mut self) -> Option<u8> {
        let b = self.peek()?;
        self.pos += 1;
        Some(b)
    }

    fn parse_value(&mut self) -> Result<JsonVal, AudioError> {
        self.skip_ws();
        let Some(b) = self.peek() else {
            return Err(AudioError::JsonSyntax("unexpected end of JSON".to_owned()));
        };
        match b {
            b'{' => self.parse_obj(),
            b'[' => self.parse_arr(),
            b'"' => self.parse_string().map(JsonVal::Str),
            b't' => self.expect_lit(b"true", JsonVal::Bool(true)),
            b'f' => self.expect_lit(b"false", JsonVal::Bool(false)),
            b'n' => self.expect_lit(b"null", JsonVal::Null),
            b'-' | b'0'..=b'9' => self.parse_number(),
            other => Err(AudioError::JsonSyntax(format!("unexpected JSON byte '{}'", other as char))),
        }
    }

    fn expect_lit(&mut self, lit: &[u8], val: JsonVal) -> Result<JsonVal, AudioError> {
        if self.bytes[self.pos..].starts_with(lit) {
            self.pos += lit.len();
            Ok(val)
        } else {
            Err(AudioError::JsonSyntax("invalid JSON literal".to_owned()))
        }
    }

    fn parse_obj(&mut self) -> Result<JsonVal, AudioError> {
        self.pos += 1;
        let mut entries = Vec::new();
        self.skip_ws();
        if self.peek() == Some(b'}') {
            self.pos += 1;
            return Ok(JsonVal::Obj(entries));
        }
        loop {
            self.skip_ws();
            if self.peek() != Some(b'"') {
                return Err(AudioError::JsonSyntax("expected object key string".to_owned()));
            }
            let key = self.parse_string()?;
            self.skip_ws();
            if self.next() != Some(b':') {
                return Err(AudioError::JsonSyntax("expected ':' after object key".to_owned()));
            }
            let val = self.parse_value()?;
            entries.push((key, val));
            self.skip_ws();
            match self.next() {
                Some(b',') => continue,
                Some(b'}') => return Ok(JsonVal::Obj(entries)),
                _ => return Err(AudioError::JsonSyntax("expected ',' or '}' in JSON object".to_owned())),
            }
        }
    }

    fn parse_arr(&mut self) -> Result<JsonVal, AudioError> {
        self.pos += 1;
        let mut items = Vec::new();
        self.skip_ws();
        if self.peek() == Some(b']') {
            self.pos += 1;
            return Ok(JsonVal::Arr(items));
        }
        loop {
            items.push(self.parse_value()?);
            self.skip_ws();
            match self.next() {
                Some(b',') => continue,
                Some(b']') => return Ok(JsonVal::Arr(items)),
                _ => return Err(AudioError::JsonSyntax("expected ',' or ']' in JSON array".to_owned())),
            }
        }
    }

    fn parse_hex4(&mut self) -> Result<u16, AudioError> {
        if self.pos + 4 > self.bytes.len() {
            return Err(AudioError::JsonSyntax("incomplete \\uXXXX escape".to_owned()));
        }
        let s = std::str::from_utf8(&self.bytes[self.pos..self.pos + 4]).map_err(|source| AudioError::InvalidUtf8 {
            context: "\\uXXXX escape",
            source,
        })?;
        let val = u16::from_str_radix(s, 16).map_err(|source| AudioError::InvalidHex { text: s.to_owned(), source })?;
        self.pos += 4;
        Ok(val)
    }

    fn parse_string(&mut self) -> Result<String, AudioError> {
        self.pos += 1;
        let mut out = String::new();
        while self.pos < self.bytes.len() {
            let b = self.bytes[self.pos];
            if b == b'"' {
                self.pos += 1;
                return Ok(out);
            }
            if b == b'\\' {
                self.pos += 1;
                let Some(esc) = self.next() else {
                    return Err(AudioError::JsonSyntax("unterminated escape in JSON string".to_owned()));
                };
                match esc {
                    b'"' => out.push('"'),
                    b'\\' => out.push('\\'),
                    b'/' => out.push('/'),
                    b'b' => out.push('\u{0008}'),
                    b'f' => out.push('\u{000c}'),
                    b'n' => out.push('\n'),
                    b'r' => out.push('\r'),
                    b't' => out.push('\t'),
                    b'u' => {
                        let code = self.parse_hex4()?;
                        if (0xD800..=0xDBFF).contains(&code) {
                            if !self.bytes[self.pos..].starts_with(b"\\u") {
                                return Err(AudioError::JsonSyntax("unpaired high surrogate in JSON string".to_owned()));
                            }
                            self.pos += 2;
                            let low = self.parse_hex4()?;
                            if !(0xDC00..=0xDFFF).contains(&low) {
                                return Err(AudioError::JsonSyntax("invalid low surrogate in JSON string".to_owned()));
                            }
                            let cp = 0x10000 + (((u32::from(code) - 0xD800) << 10) | (u32::from(low) - 0xDC00));
                            let ch = char::from_u32(cp).ok_or_else(|| AudioError::JsonSyntax("invalid Unicode scalar value".to_owned()))?;
                            out.push(ch);
                        } else {
                            let ch = char::from_u32(u32::from(code)).ok_or_else(|| AudioError::JsonSyntax("invalid Unicode scalar value".to_owned()))?;
                            out.push(ch);
                        }
                    }
                    other => return Err(AudioError::JsonSyntax(format!("invalid escape '\\{}'", other as char))),
                }
                continue;
            }
            let rest = std::str::from_utf8(&self.bytes[self.pos..]).map_err(|source| AudioError::InvalidUtf8 {
                context: "JSON string",
                source,
            })?;
            let ch = rest.chars().next().unwrap();
            out.push(ch);
            self.pos += ch.len_utf8();
        }
        Err(AudioError::JsonSyntax("unterminated JSON string".to_owned()))
    }

    fn parse_number(&mut self) -> Result<JsonVal, AudioError> {
        let start = self.pos;
        if self.peek() == Some(b'-') {
            self.pos += 1;
        }
        while let Some(b) = self.peek() {
            if matches!(b, b'0'..=b'9' | b'.' | b'e' | b'E' | b'+' | b'-') {
                self.pos += 1;
            } else {
                break;
            }
        }
        let s = std::str::from_utf8(&self.bytes[start..self.pos]).map_err(|source| AudioError::InvalidUtf8 {
            context: "JSON number",
            source,
        })?;
        let n: f64 = s.parse().map_err(|source| AudioError::InvalidNumber { text: s.to_owned(), source })?;
        Ok(JsonVal::Num(n))
    }
}

fn opt_str(obj: &JsonVal, key: &str) -> Result<Option<String>, AudioError> {
    match obj.get(key) {
        None => Ok(None),
        Some(v) if v.is_null() => Ok(None),
        Some(v) => v
            .as_str()
            .map(|s| Some(s.to_owned()))
            .ok_or_else(|| AudioError::InvalidSpec(format!("sound spec: {key} must be a string"))),
    }
}

fn opt_i64(obj: &JsonVal, key: &str) -> Result<Option<i64>, AudioError> {
    match obj.get(key) {
        None => Ok(None),
        Some(v) if v.is_null() => Ok(None),
        Some(v) => v
            .as_i64()
            .map(Some)
            .ok_or_else(|| AudioError::InvalidSpec(format!("sound spec: {key} must be an integer"))),
    }
}

fn opt_f64(obj: &JsonVal, key: &str) -> Result<Option<f64>, AudioError> {
    match obj.get(key) {
        None => Ok(None),
        Some(v) if v.is_null() => Ok(None),
        Some(v) => v
            .as_f64()
            .map(Some)
            .ok_or_else(|| AudioError::InvalidSpec(format!("sound spec: {key} must be a number"))),
    }
}

fn req_f64(obj: &JsonVal, key: &str) -> Result<f64, AudioError> {
    obj.get(key)
        .and_then(JsonVal::as_f64)
        .ok_or_else(|| AudioError::InvalidSpec(format!("sound spec: missing or invalid {key}")))
}

fn req_bool(obj: &JsonVal, key: &str) -> Result<bool, AudioError> {
    obj.get(key)
        .and_then(JsonVal::as_bool)
        .ok_or_else(|| AudioError::InvalidSpec(format!("sound spec: missing or invalid {key}")))
}

fn parse_clip(v: &JsonVal) -> Result<SoundClipSpec, AudioError> {
    if v.as_obj().is_none() {
        return Err(AudioError::InvalidSpec("sound spec: clip must be an object".to_owned()));
    }
    Ok(SoundClipSpec {
        src: opt_str(v, "src")?,
        draw: opt_i64(v, "draw")?,
        at: req_f64(v, "at")?,
        gain: req_f64(v, "gain")?,
        fade_in: req_f64(v, "fadeIn")?,
        fade_out: req_f64(v, "fadeOut")?,
        from: req_f64(v, "from")?,
        length: opt_f64(v, "length")?,
        loop_clip: req_bool(v, "loop")?,
        duck: opt_f64(v, "duck")?,
    })
}

fn parse_layer(root: &JsonVal, key: &str) -> Result<Vec<SoundClipSpec>, AudioError> {
    let arr = root
        .get(key)
        .and_then(JsonVal::as_arr)
        .ok_or_else(|| AudioError::InvalidSpec(format!("sound spec: missing or invalid {key} array")))?;
    arr.iter().map(parse_clip).collect()
}

pub fn parse_project_sound_json(json: &str) -> Result<ProjectSoundSpec, AudioError> {
    let mut parser = JsonParser::new(json);
    let root = parser.parse_value()?;
    if root.as_obj().is_none() {
        return Err(AudioError::InvalidSpec("sound spec: expected JSON object".to_owned()));
    }
    let voice = parse_layer(&root, "voice")?;
    let music = parse_layer(&root, "music")?;
    let effects = parse_layer(&root, "effects")?;
    let events = root
        .get("events")
        .and_then(JsonVal::as_i64)
        .ok_or_else(|| AudioError::InvalidSpec("sound spec: missing or invalid events".to_owned()))?;
    let master_obj = root
        .get("master")
        .ok_or_else(|| AudioError::InvalidSpec("sound spec: missing master".to_owned()))?;
    if master_obj.as_obj().is_none() {
        return Err(AudioError::InvalidSpec("sound spec: master must be an object".to_owned()));
    }
    let master = SoundMasterSpec {
        loudness: opt_f64(master_obj, "loudness")?,
        peak: req_f64(master_obj, "peak")?,
    };
    Ok(ProjectSoundSpec {
        voice,
        music,
        effects,
        events,
        master,
    })
}

pub mod ffi {
    use super::*;

    #[repr(C)]
    pub struct DollyAudioSourceBuffer {
        pub key: *const c_char,
        pub draw_index: i64,
        pub is_drawn: bool,
        pub is_events: bool,
        pub left: *const f32,
        pub right: *const f32,
        pub len: usize,
    }

    #[repr(C)]
    pub struct DollyAudioStemOutput {
        pub layer: *const c_char,
        pub path: *const c_char,
    }

    #[repr(C)]
    pub struct DollyAudioWaveOutput {
        pub name: *const c_char,
        pub peaks_ptr: *const f32,
        pub peaks_len: usize,
    }

    #[repr(C)]
    pub struct DollyAudioRenderResult {
        pub ok: bool,
        pub error: *const c_char,
        pub master_path: *const c_char,
        pub stems_ptr: *const DollyAudioStemOutput,
        pub stems_len: usize,
        pub waves_ptr: *const DollyAudioWaveOutput,
        pub waves_len: usize,
        pub owner: *mut c_void,
    }

    struct OwnedRenderResult {
        _error: Option<CString>,
        _master_path: Option<CString>,
        _strings: Vec<CString>,
        _stems: Vec<DollyAudioStemOutput>,
        _wave_vecs: Vec<Vec<f32>>,
        _waves: Vec<DollyAudioWaveOutput>,
    }

    fn fail_result(msg: String) -> DollyAudioRenderResult {
        let c_err = CString::new(msg).unwrap_or_else(|_| CString::new("sound render error").unwrap());
        let err_ptr = c_err.as_ptr();
        let owner = Box::into_raw(Box::new(OwnedRenderResult {
            _error: Some(c_err),
            _master_path: None,
            _strings: Vec::new(),
            _stems: Vec::new(),
            _wave_vecs: Vec::new(),
            _waves: Vec::new(),
        })) as *mut c_void;
        DollyAudioRenderResult {
            ok: false,
            error: err_ptr,
            master_path: std::ptr::null(),
            stems_ptr: std::ptr::null(),
            stems_len: 0,
            waves_ptr: std::ptr::null(),
            waves_len: 0,
            owner,
        }
    }

    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_audio_project_sound_render(
        spec_json_utf8: *const c_char,
        duration: f64,
        base_path_utf8: *const c_char,
        include_waves: bool,
        write_stems: bool,
        sources_ptr: *const DollyAudioSourceBuffer,
        sources_len: usize,
    ) -> DollyAudioRenderResult {
        if spec_json_utf8.is_null() || base_path_utf8.is_null() {
            return fail_result("sound: null spec or base path".to_owned());
        }
        let Ok(spec_json) = (unsafe { CStr::from_ptr(spec_json_utf8) }).to_str() else {
            return fail_result("sound: spec JSON is not valid UTF-8".to_owned());
        };
        let Ok(base_path_str) = (unsafe { CStr::from_ptr(base_path_utf8) }).to_str() else {
            return fail_result("sound: base path is not valid UTF-8".to_owned());
        };

        let spec = match parse_project_sound_json(spec_json) {
            Ok(s) => s,
            Err(e) => return fail_result(e.to_string()),
        };

        let raw_sources = if sources_ptr.is_null() || sources_len == 0 {
            &[]
        } else {
            unsafe { slice::from_raw_parts(sources_ptr, sources_len) }
        };

        let mut file_sources: Vec<(&str, StereoSource<'_>)> = Vec::new();
        let mut drawn_clips: Vec<(i64, StereoSource<'_>)> = Vec::new();
        let mut drawn_events: Option<StereoSource<'_>> = None;

        for item in raw_sources {
            let (l, r): (&[f32], &[f32]) = if item.left.is_null() || item.right.is_null() || item.len == 0 {
                (&[], &[])
            } else {
                unsafe { (slice::from_raw_parts(item.left, item.len), slice::from_raw_parts(item.right, item.len)) }
            };
            let stereo = StereoSource { left: l, right: r };
            if item.is_events {
                drawn_events = Some(stereo);
            } else if item.is_drawn {
                drawn_clips.push((item.draw_index, stereo));
            } else if !item.key.is_null()
                && let Ok(key) = unsafe { CStr::from_ptr(item.key) }.to_str()
            {
                file_sources.push((key, stereo));
            }
        }

        let output = match render_project_sound(
            &spec,
            duration,
            Path::new(base_path_str),
            include_waves,
            write_stems,
            &file_sources,
            &drawn_clips,
            drawn_events,
        ) {
            Ok(o) => o,
            Err(e) => return fail_result(e.to_string()),
        };

        let master_c = CString::new(output.master_path.to_string_lossy().as_ref()).unwrap_or_else(|_| CString::new("").unwrap());
        let master_ptr = master_c.as_ptr();

        let mut strings = Vec::new();
        let mut stems = Vec::with_capacity(output.stem_paths.len());
        for (layer, path) in &output.stem_paths {
            let cl = CString::new(layer.as_str()).unwrap_or_else(|_| CString::new("").unwrap());
            let cp = CString::new(path.to_string_lossy().as_ref()).unwrap_or_else(|_| CString::new("").unwrap());
            let l_ptr = cl.as_ptr();
            let p_ptr = cp.as_ptr();
            strings.push(cl);
            strings.push(cp);
            stems.push(DollyAudioStemOutput { layer: l_ptr, path: p_ptr });
        }

        let mut wave_vecs = Vec::with_capacity(output.waves.len());
        let mut waves = Vec::with_capacity(output.waves.len());
        for (name, peaks) in output.waves {
            let cn = CString::new(name.as_str()).unwrap_or_else(|_| CString::new("").unwrap());
            let n_ptr = cn.as_ptr();
            strings.push(cn);
            let peaks_len = peaks.len();
            let peaks_ptr = if peaks_len == 0 { std::ptr::null() } else { peaks.as_ptr() };
            wave_vecs.push(peaks);
            waves.push(DollyAudioWaveOutput {
                name: n_ptr,
                peaks_ptr,
                peaks_len,
            });
        }

        let stems_ptr = if stems.is_empty() { std::ptr::null() } else { stems.as_ptr() };
        let stems_len = stems.len();
        let waves_ptr = if waves.is_empty() { std::ptr::null() } else { waves.as_ptr() };
        let waves_len = waves.len();

        let owner = Box::into_raw(Box::new(OwnedRenderResult {
            _error: None,
            _master_path: Some(master_c),
            _strings: strings,
            _stems: stems,
            _wave_vecs: wave_vecs,
            _waves: waves,
        })) as *mut c_void;

        DollyAudioRenderResult {
            ok: true,
            error: std::ptr::null(),
            master_path: master_ptr,
            stems_ptr,
            stems_len,
            waves_ptr,
            waves_len,
            owner,
        }
    }

    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_audio_project_sound_render_free(res: DollyAudioRenderResult) {
        if !res.owner.is_null() {
            unsafe {
                drop(Box::from_raw(res.owner as *mut OwnedRenderResult));
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::f64::consts::PI;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir(label: &str) -> PathBuf {
        let nanos = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_nanos()).unwrap_or(0);
        let dir = std::env::temp_dir().join(format!("dolly-sound-{label}-{}-{nanos}", std::process::id()));
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    fn sine(freq: f64, level: f32, seconds: f64) -> (Vec<f32>, Vec<f32>) {
        let n = (seconds * SAMPLE_RATE) as usize;
        let ch: Vec<f32> = (0..n).map(|i| level * ((2.0 * PI * freq * (i as f64) / SAMPLE_RATE).sin() as f32)).collect();
        (ch.clone(), ch)
    }

    #[test]
    fn sibling_wav_preserves_dotted_stems() {
        assert_eq!(
            sibling_wav_path(Path::new("/tmp/out/v1.2.wav"), "effects"),
            PathBuf::from("/tmp/out/v1.2.effects.wav")
        );
        assert_eq!(
            sibling_wav_path(Path::new("/tmp/out/v1.2.sound.wav"), "sound"),
            PathBuf::from("/tmp/out/v1.2.sound.sound.wav")
        );
        assert_eq!(
            sibling_wav_path(Path::new("/tmp/out/page.mp4"), "sound"),
            PathBuf::from("/tmp/out/page.sound.wav")
        );
    }

    #[test]
    fn parses_spec_and_renders_stems_ducking_master_and_waves() {
        let spec_json = r#"{
            "voice": [{ "src": "vo.wav", "draw": null, "at": 0.6, "gain": 0, "fadeIn": 0, "fadeOut": 0, "from": 0.1, "length": 0.3, "loop": false, "duck": null }],
            "music": [{ "src": null, "draw": 0, "at": 0, "gain": -3, "fadeIn": 0, "fadeOut": 0, "from": 0, "length": null, "loop": false, "duck": 8 }],
            "effects": [],
            "events": 1,
            "master": { "loudness": -20, "peak": -3 }
        }"#;
        let spec = parse_project_sound_json(spec_json).expect("valid sound JSON");
        assert_eq!(spec.voice.len(), 1);
        assert_eq!(spec.music.len(), 1);
        assert_eq!(spec.music[0].duck, Some(8.0));
        assert_eq!(spec.master.loudness, Some(-20.0));
        assert_eq!(spec.master.peak, -3.0);

        let (vo_l, vo_r) = sine(880.0, 0.5, 0.5);
        let (mu_l, mu_r) = sine(220.0, 0.4, 1.5);
        let (ev_l, ev_r) = sine(3_000.0, 0.3, 1.5);

        let dir = temp_dir("mix");
        let base = dir.join("v1.2.mp4");
        let out = render_project_sound(
            &spec,
            1.5,
            &base,
            true,
            true,
            &[("vo.wav", StereoSource { left: &vo_l, right: &vo_r })],
            &[(0, StereoSource { left: &mu_l, right: &mu_r })],
            Some(StereoSource { left: &ev_l, right: &ev_r }),
        )
        .expect("render succeeds");

        assert!(out.master_path.exists());
        assert_eq!(out.stem_paths.len(), 3);
        for p in out.stem_paths.values() {
            assert!(p.exists());
        }
        assert_eq!(out.waves.len(), 4);
        assert_eq!(out.waves["master"].len(), 2000);

        // Verify write_stems=false skips writing stem WAV files while still computing stem waves.
        let dir2 = temp_dir("nowrite");
        let base2 = dir2.join("preview.mp4");
        let out2 = render_project_sound(
            &spec,
            1.5,
            &base2,
            true,
            false,
            &[("vo.wav", StereoSource { left: &vo_l, right: &vo_r })],
            &[(0, StereoSource { left: &mu_l, right: &mu_r })],
            None,
        )
        .expect("render without stems succeeds");
        assert!(out2.master_path.exists());
        assert!(out2.stem_paths.is_empty());
        assert!(!dir2.join("preview.voice.wav").exists());
        assert_eq!(out2.waves.len(), 3);

        let _ = fs::remove_dir_all(&dir);
        let _ = fs::remove_dir_all(&dir2);
    }

    #[test]
    fn empty_sound_returns_error() {
        let spec_json = r#"{ "voice": [], "music": [], "effects": [], "events": 0, "master": { "loudness": null, "peak": -1 } }"#;
        let spec = parse_project_sound_json(spec_json).unwrap();
        let dir = temp_dir("empty");
        let err = render_project_sound(&spec, 1.0, &dir.join("x.mp4"), false, true, &[], &[], None).expect_err("empty sound must fail");
        assert!(err.to_string().contains("nothing in it"));
        let _ = fs::remove_dir_all(&dir);
    }
}
