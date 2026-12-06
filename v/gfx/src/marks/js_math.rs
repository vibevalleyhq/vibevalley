//! ECMAScript IEEE-754 number semantics, hash, 1D value noise, and seeded PRNGs.

/// ECMAScript `ToInt32`, as `x | 0` evaluates it.
#[inline(always)]
pub fn js_int32(x: f64) -> i32 {
    if x.abs() < 2_147_483_648.0 {
        return x.trunc() as i32;
    }
    if !x.is_finite() {
        return 0;
    }
    let mut m = x.trunc() % 4_294_967_296.0;
    if m < 0.0 {
        m += 4_294_967_296.0;
    }
    (m as u32) as i32
}

/// Loop-invariant seed contribution of `js_hash(_, seed)`.
#[inline(always)]
pub fn js_seed_term(seed: f64) -> u32 {
    (js_int32(seed * 4096.0) as u32).wrapping_mul(0x85EB_CA77)
}

/// Raw 32-bit hash bits matching `js_hash_int` (`(bits as f64) / 2^32`).
#[inline(always)]
pub fn js_hash_u32(k: i32, seed_term: u32) -> u32 {
    let mut a = (k as u32).wrapping_mul(0x9E37_79B1).wrapping_add(seed_term);
    a ^= a >> 15;
    a = a.wrapping_mul(0x2C1B_3C6D);
    a ^= a >> 12;
    a = a.wrapping_mul(0x297A_2D39);
    a ^= a >> 15;
    a
}

#[inline(always)]
pub fn js_hash_int(k: i32, seed_term: u32) -> f64 {
    (js_hash_u32(k, seed_term) as f64) / 4_294_967_296.0
}

#[inline(always)]
pub fn js_hash_fast(k: f64, seed_term: u32) -> f64 {
    js_hash_int(js_int32(k), seed_term)
}

/// `core.js hash(k, seed)`: one integer to a `0..1` float.
#[inline(always)]
pub fn js_hash(k: f64, seed: f64) -> f64 {
    js_hash_int(js_int32(k), js_seed_term(seed))
}

/// `core.js noise1(x, seed)` with precomputed `seed_term`: smooth 1D value noise in `-1..1`.
#[inline(always)]
pub fn js_noise1_fast(x: f64, seed_term: u32) -> f64 {
    let i = x.floor();
    let f = x - i;
    let u = f * f * (3.0 - 2.0 * f);
    let a = js_hash_fast(i, seed_term) * 2.0 - 1.0;
    let b = js_hash_fast(i + 1.0, seed_term) * 2.0 - 1.0;
    a + (b - a) * u
}

#[inline(always)]
pub fn js_noise1(x: f64, seed: f64) -> f64 {
    js_noise1_fast(x, js_seed_term(seed))
}

/// ECMAScript `Math.max` for two arguments: `NaN` wins, `+0.0` beats `-0.0`.
#[inline(always)]
pub fn js_max(a: f64, b: f64) -> f64 {
    if a.is_nan() || b.is_nan() {
        f64::NAN
    } else if a > b {
        a
    } else if b > a {
        b
    } else if a == 0.0 && a.is_sign_positive() {
        a
    } else {
        b
    }
}

/// ECMAScript `Math.min` for two arguments: `NaN` wins, `-0.0` beats `+0.0`.
#[inline(always)]
pub fn js_min(a: f64, b: f64) -> f64 {
    if a.is_nan() || b.is_nan() {
        f64::NAN
    } else if a < b {
        a
    } else if b < a {
        b
    } else if a == 0.0 && a.is_sign_negative() {
        a
    } else {
        b
    }
}

/// ECMAScript `Math.hypot` with two arguments (libm `hypot`).
#[inline(always)]
pub fn js_hypot(a: f64, b: f64) -> f64 {
    a.hypot(b)
}

/// ECMAScript `Math.round`: ties toward `+infinity`.
#[inline(always)]
pub fn js_round(v: f64) -> f64 {
    let i = v.ceil();
    i - if i - v > 0.5 { 1.0 } else { 0.0 }
}

/// `core.js rng(seed)`: seeded generator of `0..1` floats.
#[derive(Clone, Copy, Debug)]
pub struct JsRng {
    pub a: u32,
}

impl JsRng {
    #[inline(always)]
    pub fn new(seed: f64) -> Self {
        Self {
            a: js_int32(seed * 1_000_003.0) as u32,
        }
    }

    #[inline(always)]
    pub fn next(&mut self) -> f64 {
        self.a = self.a.wrapping_add(0x6D2B_79F5);
        let mut t = (self.a ^ (self.a >> 15)).wrapping_mul(1 | self.a);
        t = t.wrapping_add((t ^ (t >> 7)).wrapping_mul(61 | t)) ^ t;
        ((t ^ (t >> 14)) as f64) / 4_294_967_296.0
    }
}

/// `hand` `rng()`: Mulberry32 using ECMAScript `ToUint32` on `seed * 1_000_003`.
#[derive(Clone, Copy, Debug)]
pub struct Mulberry32 {
    a: u32,
}

impl Mulberry32 {
    #[inline(always)]
    pub fn new(seed: f64) -> Self {
        let x = seed * 1_000_003.0;
        if !x.is_finite() {
            return Self { a: 0 };
        }
        let mut m = x.trunc() % 4_294_967_296.0;
        if m < 0.0 {
            m += 4_294_967_296.0;
        }
        Self { a: m as u32 }
    }

    #[inline(always)]
    pub fn next(&mut self) -> f64 {
        self.a = self.a.wrapping_add(0x6D2B_79F5);
        let mut t = (self.a ^ (self.a >> 15)).wrapping_mul(1 | self.a);
        t = t.wrapping_add((t ^ (t >> 7)).wrapping_mul(61 | t)) ^ t;
        ((t ^ (t >> 14)) as f64) / 4_294_967_296.0
    }
}
