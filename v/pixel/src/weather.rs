//! Dynamic pixel-art weather engine (`Clear`, `Blossom`, `Rain`) supporting slanted misty rain
//! streaks, animated ground/canal raindrop splash rings, and wind-driven blossom storms.

use crate::gbuf::{MAT_DEFAULT, MAT_UNLIT, N_TOP, PixelBuf, hash2};
use crate::iso::{IsoProj, iso_depth};
use crate::wind::wind_gust;

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash)]
pub enum WeatherKind {
    #[default]
    Clear,
    Blossom,
    Rain,
}

impl WeatherKind {
    pub fn next(self) -> Self {
        match self {
            WeatherKind::Clear => WeatherKind::Blossom,
            WeatherKind::Blossom => WeatherKind::Rain,
            WeatherKind::Rain => WeatherKind::Clear,
        }
    }

    pub fn key(self) -> &'static str {
        match self {
            WeatherKind::Clear => "clear",
            WeatherKind::Blossom => "blossom",
            WeatherKind::Rain => "rain",
        }
    }

    pub fn wetness(self) -> f32 {
        match self {
            WeatherKind::Rain => 1.0,
            WeatherKind::Clear | WeatherKind::Blossom => 0.0,
        }
    }
}

/// Renders active dynamic weather particles over the pixel G-buffer (`Blossom` petal swirl or `Rain` streaks + splashes).
pub fn draw_weather_overlay(pb: &mut PixelBuf, proj: &IsoProj, weather: WeatherKind, elapsed: f32, is_night: bool, world_u_max: f32, world_v_max: f32) {
    match weather {
        WeatherKind::Clear => {}
        WeatherKind::Blossom => {
            // Lush swirling Jiangnan cherry/peach blossom storm riding the traveling wind wave!
            let w = pb.w as f32;
            let h = pb.h as f32;
            pb.brush.depth = 1_260;
            pb.brush.occ = 0;
            pb.brush.emis = if is_night { 45 } else { 25 };
            pb.brush.mat = MAT_DEFAULT;
            pb.brush.ztest = false;
            pb.set_normal(N_TOP);
            let petals = [0xffdce4_u32, 0xf2b0be, 0xf8c6d2, 0xffeef2];
            for k in 0..42_i32 {
                let speed = 0.14 + hash2(k, 5, 31) * 0.14;
                let cyc = (elapsed * speed + hash2(k, 9, 31)).fract();
                let gust = wind_gust(k as f32 * 0.6, cyc * 12.0, elapsed);
                let x = ((hash2(k, 1, 31) * w + cyc * w * 0.65 + gust * 14.0).rem_euclid(w)) as i32;
                let y = ((cyc * (h + 24.0) - 12.0) + (elapsed * 2.4 + k as f32).sin() * 4.0) as i32;
                let col = petals[(k as usize) % petals.len()];
                if k % 3 == 0 {
                    pb.fill_rect(x, y, 2, 2, col);
                } else {
                    pb.fill_rect(x, y, 2, 1, col);
                }
            }
            pb.brush.emis = 0;
            pb.brush.ztest = true;
        }
        WeatherKind::Rain => {
            // 1. Slanted translucent-feel silver-blue pixel rain streaks (烟雨江南)
            let w = pb.w as f32;
            let h = pb.h as f32;
            pb.brush.depth = 1_240;
            pb.brush.occ = 0;
            pb.brush.emis = if is_night { 55 } else { 30 };
            pb.brush.mat = MAT_UNLIT;
            pb.brush.ztest = false;
            let streak_col = if is_night { 0x6f98bc } else { 0xb6d6ea };
            let tip_col = if is_night { 0x9ec4e2 } else { 0xdcf0fa };
            for k in 0..76_i32 {
                let speed = 1.45 + hash2(k, 3, 71) * 0.65;
                let cyc = (elapsed * speed + hash2(k, 7, 71)).fract();
                let x0 = (hash2(k, 1, 71) * (w + 60.0) - cyc * 46.0).rem_euclid(w) as i32;
                let y0 = (cyc * (h + 28.0) - 14.0) as i32;
                let len = 6 + (k % 5);
                for s in 0..len {
                    let rx = x0 - (s / 3);
                    let ry = y0 + s;
                    pb.put(rx, ry, if s >= len - 2 { tip_col } else { streak_col });
                }
            }

            // 2. Animated raindrop splash rings hitting flagstones, farm beds, and the canal!
            pb.brush.mat = MAT_DEFAULT;
            pb.brush.emis = 20;
            pb.set_normal(N_TOP);
            let splash_col = if is_night { 0x8cb8d8 } else { 0xd4eef8 };
            for k in 0..22_i32 {
                let rate = 1.8 + hash2(k, 13, 83) * 0.9;
                let cyc = (elapsed * rate + hash2(k, 17, 83)).fract();
                let bucket = (elapsed * rate + hash2(k, 17, 83)).floor() as i32;
                let su = 0.8 + hash2(k + bucket * 7, 3, 83) * (world_u_max - 1.6);
                let sv = 0.8 + hash2(k + bucket * 11, 5, 83) * (world_v_max - 1.6);
                let sh = if (10.6..=13.4).contains(&su) {
                    2.6
                } else if (su < 10.6 && sv < 6.6) || (su > 13.4 && sv < 7.2) {
                    10.2
                } else {
                    4.2
                };
                let (sx, sy) = proj.iso(su, sv, sh);
                pb.brush.depth = iso_depth(su, sv, sh + 1.5, -0.005);
                pb.brush.ztest = true;
                if cyc < 0.35 {
                    pb.put(sx, sy - 1, splash_col);
                    pb.put(sx - 1, sy, splash_col);
                    pb.put(sx + 1, sy, splash_col);
                } else if cyc < 0.80 {
                    let r = 2 + ((cyc - 0.35) * 6.0) as i32;
                    pb.put(sx - r, sy, splash_col);
                    pb.put(sx + r, sy, splash_col);
                    pb.put(sx, sy - (r / 2).max(1), splash_col);
                    pb.put(sx, sy + (r / 2).max(1), splash_col);
                }
            }
            pb.brush.emis = 0;
            pb.brush.ztest = true;
        }
    }
}
