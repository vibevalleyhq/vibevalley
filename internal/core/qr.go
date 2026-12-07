package core

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// qrECL stores (ecCodewordsPerBlock, numBlocks) for error-correction level L,
// versions 1..=40 (ISO/IEC 18004 Table 9).
var qrECL = [40][2]int{
	{7, 1},
	{10, 1},
	{15, 1},
	{20, 1},
	{26, 1},
	{18, 2},
	{20, 2},
	{24, 2},
	{30, 2},
	{18, 4},
	{20, 4},
	{24, 4},
	{26, 4},
	{30, 4},
	{22, 6},
	{24, 6},
	{28, 6},
	{30, 6},
	{28, 7},
	{28, 8},
	{28, 8},
	{28, 9},
	{30, 9},
	{30, 10},
	{26, 12},
	{28, 12},
	{30, 12},
	{30, 13},
	{30, 14},
	{30, 15},
	{30, 16},
	{30, 17},
	{30, 18},
	{30, 19},
	{30, 19},
	{30, 20},
	{30, 21},
	{30, 22},
	{30, 24},
	{30, 25},
}

// QrCapacityError is returned when input text exceeds QR version 40 byte capacity.
type QrCapacityError struct {
	ByteLen int
}

func (e QrCapacityError) Error() string {
	return fmt.Sprintf("QR input (%d bytes) exceeds version 40 capacity", e.ByteLen)
}

// EncodeQR encodes text as UTF-8 bytes into an ISO/IEC 18004 QR matrix (byte mode,
// error-correction level L, versions 1–40) with border light modules around it.
func EncodeQR(text string, border int) (protocol.QrMatrix, error) {
	bytes := []byte(text)
	if border < 0 {
		border = 0
	}
	if border > 16 {
		border = 16
	}
	version, err := qrSelectVersion(len(bytes))
	if err != nil {
		return protocol.QrMatrix{}, err
	}
	dim := version*4 + 17
	totalCW := qrTotalCodewords(version)
	ecLen := qrECL[version-1][0]
	numBlocks := qrECL[version-1][1]
	dataCW := totalCW - ecLen*numBlocks

	data := qrEncodeByteStream(bytes, version, dataCW)
	codewords := qrInterleaveWithEC(data, totalCW, ecLen, numBlocks)

	isFunc := make([]bool, dim*dim)
	base := make([]bool, dim*dim)
	qrDrawFunctionPatterns(version, dim, base, isFunc)
	qrDrawCodewords(dim, codewords, base, isFunc)

	bestPenalty := ^uint32(0)
	var bestModules []bool
	for mask := uint8(0); mask < 8; mask++ {
		trial := make([]bool, len(base))
		copy(trial, base)
		qrApplyMask(dim, mask, trial, isFunc)
		qrDrawFormatBits(dim, mask, trial)
		penalty := qrPenaltyScore(dim, trial)
		if penalty < bestPenalty {
			bestPenalty = penalty
			bestModules = trial
		}
	}

	size := dim + border*2
	rows := make([]string, 0, size)
	blank := strings.Repeat("0", size)
	for i := 0; i < border; i++ {
		rows = append(rows, blank)
	}
	var row strings.Builder
	for y := 0; y < dim; y++ {
		row.Reset()
		row.Grow(size)
		for i := 0; i < border; i++ {
			row.WriteByte('0')
		}
		for x := 0; x < dim; x++ {
			if bestModules[y*dim+x] {
				row.WriteByte('1')
			} else {
				row.WriteByte('0')
			}
		}
		for i := 0; i < border; i++ {
			row.WriteByte('0')
		}
		rows = append(rows, row.String())
	}
	for i := 0; i < border; i++ {
		rows = append(rows, blank)
	}
	return protocol.QrMatrix{Size: size, Rows: rows}, nil
}

func qrSelectVersion(byteLen int) (int, error) {
	for v := 1; v <= 40; v++ {
		ecLen := qrECL[v-1][0]
		numBlocks := qrECL[v-1][1]
		dataCW := qrTotalCodewords(v) - ecLen*numBlocks
		countBits := 16
		if v <= 9 {
			countBits = 8
		}
		neededBits := 4 + countBits + byteLen*8
		if neededBits <= dataCW*8 {
			return v, nil
		}
	}
	return 0, QrCapacityError{ByteLen: byteLen}
}

func qrTotalCodewords(version int) int {
	dim := version*4 + 17
	bits := dim*dim - 3*64 - 2*(dim-16) - 31
	if version >= 7 {
		bits -= 36
	}
	if version >= 2 {
		k := version/7 + 2
		bits -= 25*(k*k-3) - 10*(k-2)
	}
	return bits / 8
}

func qrAlignmentPositions(version int) []int {
	if version == 1 {
		return nil
	}
	count := version/7 + 2
	last := version*4 + 10
	step := ((version*4 + count*2 + 1) / (count*2 - 2)) * 2
	if version == 32 {
		step = 26
	}
	pos := make([]int, 0, count)
	pos = append(pos, 6)
	for i := count - 2; i >= 0; i-- {
		pos = append(pos, last-i*step)
	}
	return pos
}

func qrEncodeByteStream(bytes []byte, version, dataCW int) []byte {
	bits := make([]byte, 0, dataCW*8)
	pushBits := func(value uint32, length int) {
		for i := length - 1; i >= 0; i-- {
			bits = append(bits, byte((value>>uint(i))&1))
		}
	}
	pushBits(0b0100, 4)
	countLen := 16
	if version <= 9 {
		countLen = 8
	}
	pushBits(uint32(len(bytes)), countLen)
	for _, b := range bytes {
		pushBits(uint32(b), 8)
	}
	capacityBits := dataCW * 8
	terminator := min(capacityBits-len(bits), 4)
	pushBits(0, terminator)
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	out := make([]byte, 0, dataCW)
	for i := 0; i+8 <= len(bits); i += 8 {
		var b byte
		for j := 0; j < 8; j++ {
			b = (b << 1) | bits[i+j]
		}
		out = append(out, b)
	}
	pad := [2]byte{0xEC, 0x11}
	for p := 0; len(out) < dataCW; p++ {
		out = append(out, pad[p&1])
	}
	return out
}

func qrGFMul(a, b byte) byte {
	var res byte
	for i := 0; i < 8; i++ {
		if (b & 1) != 0 {
			res ^= a
		}
		hi := (a & 0x80) != 0
		a <<= 1
		if hi {
			a ^= 0x1D
		}
		b >>= 1
	}
	return res
}

func qrRSDivisor(degree int) []byte {
	poly := make([]byte, degree)
	poly[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			poly[j] = qrGFMul(poly[j], root)
			if j+1 < degree {
				poly[j] ^= poly[j+1]
			}
		}
		root = qrGFMul(root, 0x02)
	}
	return poly
}

func qrRSRemainder(data, divisor []byte) []byte {
	rem := make([]byte, len(divisor))
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i, d := range divisor {
			rem[i] ^= qrGFMul(d, factor)
		}
	}
	return rem
}

func qrInterleaveWithEC(data []byte, totalCW, ecLen, numBlocks int) []byte {
	numShort := numBlocks - (totalCW % numBlocks)
	shortDataLen := totalCW/numBlocks - ecLen
	divisor := qrRSDivisor(ecLen)

	dataBlocks := make([][]byte, 0, numBlocks)
	ecBlocks := make([][]byte, 0, numBlocks)
	offset := 0
	for i := 0; i < numBlocks; i++ {
		length := shortDataLen
		if i >= numShort {
			length++
		}
		slice := data[offset : offset+length]
		offset += length
		dataBlocks = append(dataBlocks, slice)
		ecBlocks = append(ecBlocks, qrRSRemainder(slice, divisor))
	}

	out := make([]byte, 0, totalCW)
	for col := 0; col <= shortDataLen; col++ {
		for _, block := range dataBlocks {
			if col < len(block) {
				out = append(out, block[col])
			}
		}
	}
	for col := 0; col < ecLen; col++ {
		for _, ec := range ecBlocks {
			out = append(out, ec[col])
		}
	}
	return out
}

func qrSetFunc(dim, x, y int, dark bool, modules, isFunc []bool) {
	idx := y*dim + x
	modules[idx] = dark
	isFunc[idx] = true
}

func qrAbsInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func qrDrawFinder(dim, cx, cy int, modules, isFunc []bool) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			x := cx + dx
			y := cy + dy
			if x >= 0 && y >= 0 && x < dim && y < dim {
				dist := max(qrAbsInt(dx), qrAbsInt(dy))
				dark := dist != 2 && dist != 4
				qrSetFunc(dim, x, y, dark, modules, isFunc)
			}
		}
	}
}

func qrDrawAlignment(dim, cx, cy int, modules, isFunc []bool) {
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			dist := max(qrAbsInt(dx), qrAbsInt(dy))
			qrSetFunc(dim, cx+dx, cy+dy, dist != 1, modules, isFunc)
		}
	}
}

func qrDrawFunctionPatterns(version, dim int, modules, isFunc []bool) {
	for i := 0; i < dim; i++ {
		qrSetFunc(dim, 6, i, i%2 == 0, modules, isFunc)
		qrSetFunc(dim, i, 6, i%2 == 0, modules, isFunc)
	}
	qrDrawFinder(dim, 3, 3, modules, isFunc)
	qrDrawFinder(dim, dim-4, 3, modules, isFunc)
	qrDrawFinder(dim, 3, dim-4, modules, isFunc)

	align := qrAlignmentPositions(version)
	for i, ax := range align {
		for j, ay := range align {
			corner := (i == 0 && j == 0) || (i == 0 && j+1 == len(align)) || (i+1 == len(align) && j == 0)
			if !corner {
				qrDrawAlignment(dim, ax, ay, modules, isFunc)
			}
		}
	}

	qrDrawFormatBitsReserved(dim, modules, isFunc)
	if version >= 7 {
		qrDrawVersionBits(version, dim, modules, isFunc)
	}
}

func qrDrawFormatBitsReserved(dim int, modules, isFunc []bool) {
	for i := 0; i <= 5; i++ {
		qrSetFunc(dim, 8, i, false, modules, isFunc)
	}
	qrSetFunc(dim, 8, 7, false, modules, isFunc)
	qrSetFunc(dim, 8, 8, false, modules, isFunc)
	qrSetFunc(dim, 7, 8, false, modules, isFunc)
	for i := 9; i < 15; i++ {
		qrSetFunc(dim, 14-i, 8, false, modules, isFunc)
	}
	for i := 0; i < 8; i++ {
		qrSetFunc(dim, dim-1-i, 8, false, modules, isFunc)
	}
	for i := 8; i < 15; i++ {
		qrSetFunc(dim, 8, dim-15+i, false, modules, isFunc)
	}
	qrSetFunc(dim, 8, dim-8, true, modules, isFunc)
}

func qrDrawFormatBits(dim int, mask uint8, modules []bool) {
	// Error correction level L = 0b01.
	data := (uint32(0b01) << 3) | uint32(mask)
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := ((data << 10) | rem) ^ 0x5412
	bit := func(i uint) bool { return ((bits >> i) & 1) != 0 }

	for i := 0; i <= 5; i++ {
		modules[i*dim+8] = bit(uint(i))
	}
	modules[7*dim+8] = bit(6)
	modules[8*dim+8] = bit(7)
	modules[8*dim+7] = bit(8)
	for i := 9; i < 15; i++ {
		modules[8*dim+(14-i)] = bit(uint(i))
	}
	for i := 0; i < 8; i++ {
		modules[8*dim+(dim-1-i)] = bit(uint(i))
	}
	for i := 8; i < 15; i++ {
		modules[(dim-15+i)*dim+8] = bit(uint(i))
	}
	modules[(dim-8)*dim+8] = true
}

func qrDrawVersionBits(version, dim int, modules, isFunc []bool) {
	rem := uint32(version)
	for i := 0; i < 12; i++ {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	bits := (uint32(version) << 12) | rem
	for i := 0; i < 18; i++ {
		dark := ((bits >> uint(i)) & 1) != 0
		a := dim - 11 + (i % 3)
		b := i / 3
		qrSetFunc(dim, a, b, dark, modules, isFunc)
		qrSetFunc(dim, b, a, dark, modules, isFunc)
	}
}

func qrDrawCodewords(dim int, codewords []byte, modules, isFunc []bool) {
	bitIdx := 0
	totalBits := len(codewords) * 8
	right := dim - 1
	upward := true
	for right >= 1 {
		if right == 6 {
			right--
		}
		for step := 0; step < dim; step++ {
			y := step
			if upward {
				y = dim - 1 - step
			}
			for dx := 0; dx < 2; dx++ {
				x := right - dx
				idx := y*dim + x
				if !isFunc[idx] && bitIdx < totalBits {
					dark := ((codewords[bitIdx>>3] >> uint(7-(bitIdx&7))) & 1) != 0
					modules[idx] = dark
					bitIdx++
				}
			}
		}
		upward = !upward
		right -= 2
	}
}

func qrApplyMask(dim int, mask uint8, modules, isFunc []bool) {
	for y := 0; y < dim; y++ {
		for x := 0; x < dim; x++ {
			idx := y*dim + x
			if isFunc[idx] {
				continue
			}
			invert := false
			switch mask {
			case 0:
				invert = (x+y)%2 == 0
			case 1:
				invert = y%2 == 0
			case 2:
				invert = x%3 == 0
			case 3:
				invert = (x+y)%3 == 0
			case 4:
				invert = (x/3+y/2)%2 == 0
			case 5:
				invert = (x*y)%2+(x*y)%3 == 0
			case 6:
				invert = ((x*y)%2+(x*y)%3)%2 == 0
			case 7:
				invert = ((x+y)%2+(x*y)%3)%2 == 0
			}
			if invert {
				modules[idx] = !modules[idx]
			}
		}
	}
}

func qrPenaltyScore(dim int, modules []bool) uint32 {
	var score uint32
	dimU := uint32(dim)
	// Rule 1 & Rule 3 along rows and columns.
	for dir := 0; dir < 2; dir++ {
		for a := 0; a < dim; a++ {
			runColor := false
			var runLen uint32
			var hist [7]uint32
			for b := 0; b < dim; b++ {
				var c bool
				if dir == 0 {
					c = modules[a*dim+b]
				} else {
					c = modules[b*dim+a]
				}
				if b == 0 {
					if c {
						qrPushHist(0, &hist, dimU)
					}
					runColor = c
					runLen = 1
				} else if c == runColor {
					runLen++
					if runLen == 5 {
						score += 3
					} else if runLen > 5 {
						score++
					}
				} else {
					score += qrFinderPenaltyOnChange(runColor, runLen, &hist, dimU)
					runColor = c
					runLen = 1
				}
			}
			score += qrFinderPenaltyEnd(runColor, runLen, &hist, dimU)
		}
	}
	// Rule 2: 2x2 blocks of same color.
	for y := 0; y < dim-1; y++ {
		for x := 0; x < dim-1; x++ {
			c := modules[y*dim+x]
			if c == modules[y*dim+x+1] && c == modules[(y+1)*dim+x] && c == modules[(y+1)*dim+x+1] {
				score += 3
			}
		}
	}
	// Rule 4: dark module balance (ceil(|20*dark - 10*total| / total) - 1).
	var dark uint32
	for _, m := range modules {
		if m {
			dark++
		}
	}
	total := uint32(dim * dim)
	d20 := dark * 20
	t10 := total * 10
	var diff uint32
	if d20 >= t10 {
		diff = d20 - t10
	} else {
		diff = t10 - d20
	}
	if diff > 0 {
		diff--
	}
	k := diff / total
	return score + k*10
}

func qrPushHist(run uint32, hist *[7]uint32, dim uint32) {
	if hist[0] == 0 {
		run += dim
	}
	copy(hist[1:], hist[0:6])
	hist[0] = run
}

func qrFinderPatterns(hist *[7]uint32) uint32 {
	n := hist[1]
	if n == 0 || hist[2] != n || hist[3] != n*3 || hist[4] != n || hist[5] != n {
		return 0
	}
	var hits uint32
	if hist[0] >= n*4 && hist[6] >= n {
		hits++
	}
	if hist[6] >= n*4 && hist[0] >= n {
		hits++
	}
	return hits * 40
}

func qrFinderPenaltyOnChange(color bool, run uint32, hist *[7]uint32, dim uint32) uint32 {
	qrPushHist(run, hist, dim)
	if !color {
		return qrFinderPatterns(hist)
	}
	return 0
}

func qrFinderPenaltyEnd(color bool, run uint32, hist *[7]uint32, dim uint32) uint32 {
	if color {
		qrPushHist(run, hist, dim)
		qrPushHist(dim, hist, dim)
		return qrFinderPatterns(hist)
	}
	qrPushHist(run+dim, hist, dim)
	return qrFinderPatterns(hist)
}
