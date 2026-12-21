package chart

import "fmt"

func validatePie(pie *PieSpec, isDonut bool) error {
	if len(pie.Slices) == 0 {
		return errEmptyData("slices", "pie/donut chart requires at least one slice")
	}
	if len(pie.Slices) > MaxSlices {
		return errLimitExceeded("slices", MaxSlices, len(pie.Slices))
	}
	if pie.InnerRadiusRatio != nil {
		ratio := *pie.InnerRadiusRatio
		if err := checkFinite("innerRadiusRatio", ratio); err != nil {
			return err
		}
		minRatio := 0.0
		if isDonut {
			minRatio = 0.05
		}
		if ratio < minRatio || ratio >= 0.92 {
			return errOutOfRange("innerRadiusRatio", fmt.Sprintf("must be in [%v, 0.92) (got %v)", minRatio, ratio))
		}
	}

	total := 0.0
	for idx, slice := range pie.Slices {
		field := fmt.Sprintf("slices[%d].value", idx)
		if err := checkFinite(field, slice.Value); err != nil {
			return err
		}
		if slice.Value < 0.0 {
			return errOutOfRange(field, fmt.Sprintf("slice value must be non-negative (got %v)", slice.Value))
		}
		if slice.Color != nil {
			if err := ValidateColor(fmt.Sprintf("slices[%d].color", idx), *slice.Color); err != nil {
				return err
			}
		}
		total += slice.Value
	}

	if total <= 0.0 || !isFinite(total) {
		return errEmptyData("slices", "sum of pie/donut slice values must be strictly positive")
	}
	return nil
}
