package chart

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// NumericScale is a computed numeric scale with Heckbert Nice-Number tick positions and formatted labels.
type NumericScale struct {
	DomainMin  float64
	DomainMax  float64
	Scale      AxisScale
	Ticks      []float64
	TickLabels []string
}

// BuildNumericScale builds a linear or logarithmic scale from observed data range and axis options.
func BuildNumericScale(dataMin, dataMax float64, axis *AxisSpec, includeZero bool, defaultFormat NumberFormat) NumericScale {
	if axis == nil {
		axis = &AxisSpec{}
	}
	format := axis.Format.effective()
	if format == FormatNumber {
		format = defaultFormat.effective()
	}
	targetTicks := 5
	if axis.TickCount != nil {
		targetTicks = *axis.TickCount
	}
	if targetTicks < 2 {
		targetTicks = 2
	}
	if targetTicks > 50 {
		targetTicks = 50
	}

	switch axis.Scale.effective() {
	case AxisScaleLog:
		return buildLogScale(dataMin, dataMax, axis, format)
	default:
		return buildLinearScale(dataMin, dataMax, axis, includeZero, format, targetTicks)
	}
}

// Normalize maps a domain value to `[0.0, 1.0]` along the scale (not clamped).
func (s *NumericScale) Normalize(value float64) float64 {
	const eps = 2.220446049250313e-16
	switch s.Scale.effective() {
	case AxisScaleLog:
		lo := math.Log10(math.Max(s.DomainMin, 1e-12))
		hi := math.Log10(math.Max(s.DomainMax, 1e-12))
		span := hi - lo
		if math.Abs(span) < eps {
			return 0.5
		}
		return (math.Log10(math.Max(value, 1e-12)) - lo) / span
	default:
		span := s.DomainMax - s.DomainMin
		if math.Abs(span) < eps {
			return 0.5
		}
		return (value - s.DomainMin) / span
	}
}

// Map maps a domain value onto `[rangeStart, rangeEnd]` in SVG coordinates.
func (s *NumericScale) Map(value, rangeStart, rangeEnd float64) float64 {
	t := s.Normalize(value)
	return rangeStart + (rangeEnd-rangeStart)*t
}

// NiceNumber implements Paul Heckbert's "Nice Numbers for Graph Labels" helper.
func NiceNumber(rng float64, round bool) float64 {
	if !isFinite(rng) || rng <= 0.0 {
		return 1.0
	}
	exponent := math.Floor(math.Log10(rng))
	pow10 := math.Pow(10.0, exponent)
	fraction := rng / pow10
	var niceFraction float64
	if round {
		switch {
		case fraction < 1.5:
			niceFraction = 1.0
		case fraction < 3.0:
			niceFraction = 2.0
		case fraction < 7.0:
			niceFraction = 5.0
		default:
			niceFraction = 10.0
		}
	} else {
		switch {
		case fraction <= 1.0:
			niceFraction = 1.0
		case fraction <= 2.0:
			niceFraction = 2.0
		case fraction <= 5.0:
			niceFraction = 5.0
		default:
			niceFraction = 10.0
		}
	}
	return niceFraction * pow10
}

func buildLinearScale(dataMin, dataMax float64, axis *AxisSpec, includeZero bool, format NumberFormat, targetTicks int) NumericScale {
	rawMin := dataMin
	if axis.Min != nil {
		rawMin = *axis.Min
	}
	rawMax := dataMax
	if axis.Max != nil {
		rawMax = *axis.Max
	}

	if includeZero {
		if axis.Min == nil && rawMin > 0.0 {
			rawMin = 0.0
		}
		if axis.Max == nil && rawMax < 0.0 {
			rawMax = 0.0
		}
	}

	if math.Abs(rawMax-rawMin) < 1e-12 {
		if math.Abs(rawMin) < 1e-12 {
			rawMin = 0.0
			rawMax = 1.0
		} else {
			pad := math.Max(math.Abs(rawMin)*0.2, 1.0)
			if axis.Min == nil {
				rawMin -= pad
			}
			if axis.Max == nil {
				rawMax += pad
			}
		}
	}

	rng := NiceNumber(rawMax-rawMin, false)
	denom := targetTicks - 1
	if denom < 1 {
		denom = 1
	}
	step := NiceNumber(rng/float64(denom), true)

	var domainMin, domainMax float64
	if axis.Min != nil {
		domainMin = *axis.Min
	} else {
		domainMin = cleanFloat(math.Floor(rawMin/step)*step, step)
	}
	if axis.Max != nil {
		domainMax = *axis.Max
	} else {
		domainMax = cleanFloat(math.Ceil(rawMax/step)*step, step)
	}

	firstTick := domainMin
	if axis.Min != nil {
		firstTick = math.Ceil(domainMin/step) * step
	}

	var ticks []float64
	eps := step * 1e-6
	cur := firstTick
	for guard := 0; cur <= domainMax+eps && guard < 128; guard++ {
		cleaned := cleanFloat(cur, step)
		if cleaned >= domainMin-eps && cleaned <= domainMax+eps {
			ticks = append(ticks, cleaned)
		}
		cur += step
	}

	if len(ticks) == 0 {
		ticks = append(ticks, cleanFloat(domainMin, step), cleanFloat(domainMax, step))
	}

	labels := make([]string, len(ticks))
	for i, t := range ticks {
		labels[i] = FormatValue(t, format, axis.CurrencySymbol, axis.Decimals)
	}

	return NumericScale{
		DomainMin:  domainMin,
		DomainMax:  domainMax,
		Scale:      AxisScaleLinear,
		Ticks:      ticks,
		TickLabels: labels,
	}
}

func buildLogScale(dataMin, dataMax float64, axis *AxisSpec, format NumberFormat) NumericScale {
	rawMin := dataMin
	if axis.Min != nil {
		rawMin = *axis.Min
	}
	rawMin = math.Max(rawMin, 1e-9)

	rawMax := dataMax
	if axis.Max != nil {
		rawMax = *axis.Max
	}
	rawMax = math.Max(rawMax, rawMin*1.1)

	minExp := int(math.Floor(math.Log10(rawMin)))
	maxExp := int(math.Ceil(math.Log10(rawMax)))

	var domainMin, domainMax float64
	if axis.Min != nil {
		domainMin = *axis.Min
	} else {
		domainMin = math.Pow10(minExp)
	}
	if axis.Max != nil {
		domainMax = *axis.Max
	} else {
		exp := maxExp
		if exp <= minExp {
			exp = minExp + 1
		}
		domainMax = math.Pow10(exp)
	}

	decadeSpan := maxExp - minExp
	if decadeSpan < 1 {
		decadeSpan = 1
	}

	var ticks []float64
	if decadeSpan <= 2 {
		mults := [3]float64{1.0, 2.0, 5.0}
		for exp := minExp; exp <= maxExp; exp++ {
			base := math.Pow10(exp)
			for _, mult := range mults {
				v := cleanFloat(base*mult, base*0.1)
				if v >= domainMin*(1.0-1e-9) && v <= domainMax*(1.0+1e-9) {
					ticks = append(ticks, v)
				}
			}
		}
	} else {
		expStep := 1
		if decadeSpan > 10 {
			expStep = int(math.Ceil(float64(decadeSpan) / 6.0))
		}
		for exp := minExp; exp <= maxExp; exp += expStep {
			v := math.Pow10(exp)
			if v >= domainMin*(1.0-1e-9) && v <= domainMax*(1.0+1e-9) {
				ticks = append(ticks, v)
			}
		}
	}

	if len(ticks) == 0 {
		ticks = append(ticks, domainMin, domainMax)
	}

	labels := make([]string, len(ticks))
	for i, t := range ticks {
		labels[i] = FormatValue(t, format, axis.CurrencySymbol, axis.Decimals)
	}

	return NumericScale{
		DomainMin:  domainMin,
		DomainMax:  domainMax,
		Scale:      AxisScaleLog,
		Ticks:      ticks,
		TickLabels: labels,
	}
}

// cleanFloat cleans IEEE-754 rounding artifacts (e.g. `0.30000000000000004`, `-0.0`).
func cleanFloat(value, step float64) float64 {
	decimals := 6
	if step > 0.0 && isFinite(step) {
		d := clampFloat(-math.Floor(math.Log10(step)), 0.0, 8.0)
		decimals = int(d) + 2
	}
	factor := math.Pow10(decimals)
	rounded := math.Round(value*factor) / factor
	if math.Abs(rounded) < 1e-12 {
		return 0.0
	}
	return rounded
}

// FormatValue formats a numeric value according to NumberFormat.
func FormatValue(value float64, format NumberFormat, currencySymbol *string, decimals *uint8) string {
	v := value
	if math.Abs(v) < 1e-12 {
		v = 0.0
	}
	switch format.effective() {
	case FormatCompact:
		return formatCompact(v, decimals)
	case FormatPercent:
		return formatPercent(v, decimals)
	case FormatCurrency:
		sym := "$"
		if currencySymbol != nil {
			sym = *currencySymbol
		}
		sign := ""
		if v < 0.0 {
			sign = "-"
		}
		abs := math.Abs(v)
		var body string
		if abs >= 1_000.0 && decimals == nil {
			body = formatCompact(abs, nil)
		} else {
			body = formatPlainNumber(abs, decimals)
		}
		return sign + sym + body
	case FormatDuration:
		return formatDuration(v)
	default:
		return formatPlainNumber(v, decimals)
	}
}

func formatPlainNumber(value float64, decimals *uint8) string {
	if decimals != nil {
		return withThousandsSep(strconv.FormatFloat(value, 'f', int(*decimals), 64))
	}
	abs := math.Abs(value)
	if abs >= 1e9 || (abs > 0.0 && abs < 1e-4) {
		return formatRustSci2(value)
	}
	if math.Abs(value-math.Round(value)) < 1e-9 {
		return withThousandsSep(strconv.FormatInt(int64(math.Round(value)), 10))
	}
	var raw string
	switch {
	case abs >= 100.0:
		raw = strconv.FormatFloat(value, 'f', 1, 64)
	case abs >= 1.0:
		raw = strconv.FormatFloat(value, 'f', 2, 64)
	default:
		raw = strconv.FormatFloat(value, 'f', 4, 64)
	}
	return withThousandsSep(trimTrailingZeros(raw))
}

// formatRustSci2 formats like Rust `{value:.2e}` (e.g. `1.23e9`, `1.00e-5`).
func formatRustSci2(value float64) string {
	s := strconv.FormatFloat(value, 'e', 2, 64)
	// Go outputs `e+09` or `e-05`; Rust outputs `e9` or `e-5`.
	idx := strings.IndexByte(s, 'e')
	if idx < 0 {
		return s
	}
	mantissa := s[:idx]
	expPart := s[idx+1:]
	expVal, err := strconv.Atoi(expPart)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%se%d", mantissa, expVal)
}

func formatCompact(value float64, decimals *uint8) string {
	sign := ""
	if value < 0.0 {
		sign = "-"
	}
	abs := math.Abs(value)
	var scaled float64
	var suffix string
	switch {
	case abs >= 1e12:
		scaled, suffix = abs/1e12, "T"
	case abs >= 1e9:
		scaled, suffix = abs/1e9, "B"
	case abs >= 1e6:
		scaled, suffix = abs/1e6, "M"
	case abs >= 1e3:
		scaled, suffix = abs/1e3, "K"
	default:
		return formatPlainNumber(value, decimals)
	}

	var body string
	if decimals != nil {
		body = strconv.FormatFloat(scaled, 'f', int(*decimals), 64)
	} else if scaled >= 100.0 || math.Abs(scaled-math.Round(scaled)) < 1e-9 {
		body = strconv.FormatFloat(scaled, 'f', 0, 64)
	} else {
		body = trimTrailingZeros(strconv.FormatFloat(scaled, 'f', 1, 64))
	}
	return sign + body + suffix
}

func formatPercent(value float64, decimals *uint8) string {
	pct := value * 100.0
	var body string
	if decimals != nil {
		body = strconv.FormatFloat(pct, 'f', int(*decimals), 64)
	} else if math.Abs(pct-math.Round(pct)) < 1e-6 {
		body = strconv.FormatFloat(math.Round(pct), 'f', 0, 64)
	} else {
		body = trimTrailingZeros(strconv.FormatFloat(pct, 'f', 1, 64))
	}
	return body + "%"
}

func formatDuration(seconds float64) string {
	sign := ""
	if seconds < 0.0 {
		sign = "-"
	}
	abs := math.Abs(seconds)
	if abs < 1e-9 {
		return "0s"
	}
	if abs < 0.001 {
		us := abs * 1_000_000.0
		return sign + trimTrailingZeros(strconv.FormatFloat(us, 'f', 1, 64)) + "us"
	}
	if abs < 1.0 {
		ms := abs * 1_000.0
		return sign + trimTrailingZeros(strconv.FormatFloat(ms, 'f', 1, 64)) + "ms"
	}
	if abs < 60.0 {
		return sign + trimTrailingZeros(strconv.FormatFloat(abs, 'f', 1, 64)) + "s"
	}
	if abs < 3600.0 {
		mins := uint64(math.Floor(abs / 60.0))
		rem := uint64(math.Round(abs - float64(mins)*60.0))
		if rem == 0 {
			return fmt.Sprintf("%s%dm", sign, mins)
		}
		return fmt.Sprintf("%s%dm %ds", sign, mins, rem)
	}
	if abs < 86_400.0 {
		hours := abs / 3600.0
		if math.Abs(hours-math.Round(hours)) < 1e-6 {
			return fmt.Sprintf("%s%dh", sign, uint64(math.Round(hours)))
		}
		wholeH := uint64(math.Floor(hours))
		remM := uint64(math.Round((abs - float64(wholeH)*3600.0) / 60.0))
		if remM == 0 {
			return fmt.Sprintf("%s%dh", sign, wholeH)
		}
		return fmt.Sprintf("%s%dh %dm", sign, wholeH, remM)
	}
	days := abs / 86_400.0
	return sign + trimTrailingZeros(strconv.FormatFloat(days, 'f', 1, 64)) + "d"
}

func trimTrailingZeros(s string) string {
	if !strings.ContainsRune(s, '.') {
		return s
	}
	trimmed := strings.TrimRight(s, "0")
	trimmed = strings.TrimRight(trimmed, ".")
	if trimmed == "-0" || trimmed == "" {
		return "0"
	}
	return trimmed
}

func withThousandsSep(num string) string {
	sign := ""
	rest := num
	if after, ok := strings.CutPrefix(num, "-"); ok {
		sign = "-"
		rest = after
	}
	intPart, fracPart, hasFrac := strings.Cut(rest, ".")
	if len(intPart) <= 3 {
		return num
	}
	var out strings.Builder
	out.Grow(len(num) + len(intPart)/3)
	out.WriteString(sign)
	for i := 0; i < len(intPart); i++ {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteByte(intPart[i])
	}
	if hasFrac {
		out.WriteByte('.')
		out.WriteString(fracPart)
	}
	return out.String()
}
