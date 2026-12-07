package chart

import "fmt"

func checkDimension(field string, val, minV, maxV float64) error {
	if !isFinite(val) {
		return errNonFiniteValue(field)
	}
	if val < minV || val > maxV {
		return errInvalidDimension(field, fmt.Sprintf("must be between %v and %v pixels (got %v)", minV, maxV, val))
	}
	return nil
}

func checkFinite(field string, val float64) error {
	if !isFinite(val) {
		return errNonFiniteValue(field)
	}
	return nil
}

func validateAxis(name string, axis *AxisSpec) error {
	scale := axis.Scale.effective()
	if axis.Min != nil {
		if err := checkFinite(name+".min", *axis.Min); err != nil {
			return err
		}
		if scale == AxisScaleLog && *axis.Min <= 0.0 {
			return errInvalidAxis(name, fmt.Sprintf("log scale requires min > 0 (got %v)", *axis.Min))
		}
	}
	if axis.Max != nil {
		if err := checkFinite(name+".max", *axis.Max); err != nil {
			return err
		}
		if scale == AxisScaleLog && *axis.Max <= 0.0 {
			return errInvalidAxis(name, fmt.Sprintf("log scale requires max > 0 (got %v)", *axis.Max))
		}
	}
	if axis.Min != nil && axis.Max != nil && *axis.Min >= *axis.Max {
		return errInvalidAxis(name, fmt.Sprintf("min (%v) must be strictly less than max (%v)", *axis.Min, *axis.Max))
	}
	if axis.TickCount != nil && (*axis.TickCount < 2 || *axis.TickCount > 50) {
		return errInvalidAxis(name, fmt.Sprintf("tickCount must be between 2 and 50 (got %d)", *axis.TickCount))
	}
	if axis.Decimals != nil && *axis.Decimals > 8 {
		return errInvalidAxis(name, fmt.Sprintf("decimals must be between 0 and 8 (got %d)", *axis.Decimals))
	}
	return nil
}

func validateAnnotation(idx int, ann *Annotation) error {
	switch ann.Type {
	case AnnotationHorizontalLine:
		if err := checkFinite(fmt.Sprintf("annotations[%d].value", idx), ann.Value); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
	case AnnotationVerticalLine:
		if err := validateXRef(fmt.Sprintf("annotations[%d].value", idx), ann.XValue); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
	case AnnotationHorizontalBand:
		if err := checkFinite(fmt.Sprintf("annotations[%d].from", idx), ann.From); err != nil {
			return err
		}
		if err := checkFinite(fmt.Sprintf("annotations[%d].to", idx), ann.To); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
		if ann.Opacity != nil {
			if err := checkOpacity(fmt.Sprintf("annotations[%d].opacity", idx), *ann.Opacity); err != nil {
				return err
			}
		}
	case AnnotationVerticalBand:
		if err := validateXRef(fmt.Sprintf("annotations[%d].from", idx), ann.XFrom); err != nil {
			return err
		}
		if err := validateXRef(fmt.Sprintf("annotations[%d].to", idx), ann.XTo); err != nil {
			return err
		}
		if ann.Color != nil {
			if err := ValidateColor(fmt.Sprintf("annotations[%d].color", idx), *ann.Color); err != nil {
				return err
			}
		}
		if ann.Opacity != nil {
			if err := checkOpacity(fmt.Sprintf("annotations[%d].opacity", idx), *ann.Opacity); err != nil {
				return err
			}
		}
	default:
		return errOutOfRange(fmt.Sprintf("annotations[%d].type", idx), fmt.Sprintf("unknown annotation type %q", ann.Type))
	}
	return nil
}

func validateXRef(field string, xref XRef) error {
	if xref.IsNumber {
		return checkFinite(field, xref.Number)
	}
	return nil
}

func checkOpacity(field string, op float64) error {
	if err := checkFinite(field, op); err != nil {
		return err
	}
	if op < 0.0 || op > 1.0 {
		return errOutOfRange(field, fmt.Sprintf("opacity must be between 0.0 and 1.0 (got %v)", op))
	}
	return nil
}
