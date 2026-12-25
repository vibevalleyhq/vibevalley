package computer

import (
	"fmt"
	"math"
)

// ResolveToLogical maps a [0..1000, 0..1000] normalized coordinate onto OS logical
// display points, accounting for multi-monitor origin offsets and Retina scaling.
func (c NormalizedCoord) ResolveToLogical(displays []DisplayInfo) (DisplayInfo, float64, float64, error) {
	if math.IsNaN(c.X) || math.IsNaN(c.Y) || c.X < 0 || c.X > 1000 || c.Y < 0 || c.Y > 1000 {
		return DisplayInfo{}, 0, 0, fmt.Errorf("%w: (%.2f, %.2f)", ErrCoordOutOfRange, c.X, c.Y)
	}
	if len(displays) == 0 {
		return DisplayInfo{}, 0, 0, ErrDisplayNotFound
	}
	var target *DisplayInfo
	for i := range displays {
		if c.DisplayID != 0 {
			if displays[i].ID == c.DisplayID {
				target = &displays[i]
				break
			}
		} else if displays[i].Primary {
			target = &displays[i]
			break
		}
	}
	if target == nil && c.DisplayID == 0 {
		target = &displays[0]
	}
	if target == nil {
		return DisplayInfo{}, 0, 0, fmt.Errorf("%w: displayId=%d", ErrDisplayNotFound, c.DisplayID)
	}
	if target.Width <= 0 || target.Height <= 0 {
		return DisplayInfo{}, 0, 0, fmt.Errorf("%w: invalid display dimensions", ErrDisplayNotFound)
	}

	lx := target.OriginX + (c.X/1000.0)*target.Width
	ly := target.OriginY + (c.Y/1000.0)*target.Height
	// Clamp strictly inside [Origin, Origin+Size-1] so 1000 hits the bottom-right pixel cleanly.
	if lx >= target.OriginX+target.Width {
		lx = target.OriginX + target.Width - 1
	}
	if ly >= target.OriginY+target.Height {
		ly = target.OriginY + target.Height - 1
	}
	return *target, lx, ly, nil
}
