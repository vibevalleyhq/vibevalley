//! Coherent traveling 2D wind-wave field for foliage, crops, banners, smoke, and petals.

/// Evaluates a smooth coherent traveling wind gust at isometric grid `(u, v)` and time `elapsed`.
#[inline]
pub fn wind_gust(u: f32, v: f32, elapsed: f32) -> f32 {
    let primary = (elapsed * 2.1 - u * 0.42 - v * 0.28).sin();
    let gust = (elapsed * 0.75 - u * 0.16 + v * 0.12).sin().max(0.0);
    primary * (0.65 + gust * 0.75)
}
