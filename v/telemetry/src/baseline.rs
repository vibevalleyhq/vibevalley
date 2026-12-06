//! Quantitative latency, cadence, and hitch-ratio statistics shared across baselines and probes.

use serde::Serialize;

/// Rounds a floating-point duration or rate to two decimal places.
#[inline]
pub fn round2(v: f64) -> f64 {
    (v * 100.0).round() / 100.0
}

/// One sequence-numbered timing sample in milliseconds.
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct TimedSample {
    pub seq: u64,
    pub ms: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub label: Option<String>,
}

/// Distribution summary with tail percentiles, optional `1% Low FPS`, and hitch percentage.
#[derive(Debug, Clone, Default, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct StatSummary {
    pub count: usize,
    pub mean_ms: f64,
    pub p50_ms: f64,
    pub p95_ms: f64,
    pub p99_ms: f64,
    pub max_ms: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub one_pct_low_fps: Option<f64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub hitch_pct: Option<f64>,
}

/// Summarizes a slice of durations in milliseconds.
///
/// When `hitch_budget_ms` is provided (e.g. `16.67` for 60Hz or `25.0` for 1.5×VSync),
/// `hitch_pct` reports the percentage of samples strictly exceeding the budget and
/// `one_pct_low_fps` reports `1000 / p99_ms`.
pub fn summarize_ms(samples: &[f64], hitch_budget_ms: Option<f64>) -> StatSummary {
    if samples.is_empty() {
        return StatSummary::default();
    }
    let mut vals = samples.to_vec();
    vals.sort_by(f64::total_cmp);
    let n = vals.len();
    let mean = vals.iter().sum::<f64>() / n as f64;
    let at = |q: f64| vals[((n as f64 * q).floor() as usize).min(n - 1)];
    let p50 = at(0.50);
    let p95 = at(0.95);
    let p99 = at(0.99);
    let max = vals[n - 1];
    let (one_pct_low_fps, hitch_pct) = match hitch_budget_ms {
        Some(budget) if budget > 0.0 => {
            let low = (p99 > 0.0).then(|| round2(1_000.0 / p99));
            let hitches = vals.iter().filter(|&&v| v > budget).count();
            let pct = round2((hitches as f64 / n as f64) * 100.0);
            (low, Some(pct))
        }
        _ => (None, None),
    };
    StatSummary {
        count: n,
        mean_ms: round2(mean),
        p50_ms: round2(p50),
        p95_ms: round2(p95),
        p99_ms: round2(p99),
        max_ms: round2(max),
        one_pct_low_fps,
        hitch_pct,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn summarize_ms_computes_percentiles_hitch_ratio_and_one_pct_low_fps() {
        let s = summarize_ms(&[8.0, 10.0, 12.0, 14.0, 50.0], Some(25.0));
        assert_eq!(s.count, 5);
        assert_eq!(s.mean_ms, 18.8);
        assert_eq!(s.p50_ms, 12.0);
        assert_eq!(s.p95_ms, 50.0);
        assert_eq!(s.p99_ms, 50.0);
        assert_eq!(s.max_ms, 50.0);
        assert_eq!(s.one_pct_low_fps, Some(20.0));
        assert_eq!(s.hitch_pct, Some(20.0));
    }
}
