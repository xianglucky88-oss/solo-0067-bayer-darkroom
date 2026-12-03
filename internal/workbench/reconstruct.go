package workbench

// reconstruct rebuilds full RGB from calibrated Bayer samples while keeping
// measurement provenance.
//
// For a photosite's own colour:
//   - a trusted measurement is used directly and stays a measurement;
//   - a value already substituted by defect concealment (estimated) is used
//     as the estimate it is, without re-interpolating it into something worse;
//   - a source ceiling hit or unresolved value borrows from trustworthy
//     same-colour neighbours and is flagged estimated.
//
// The other two colours are ordinary demosaic interpolation: they do not make
// the photosite an estimate, because every photosite interpolates them. If a
// needed colour has no trustworthy local support, the photosite is flagged for
// review instead of inventing a colour that could create a false edge.
func reconstruct(data []float64, trusted, estimated, review []bool, m mosaic, r request) []rgb {
	out := make([]rgb, len(data))
	nearest := r.Method == "nearest"
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			i := y*m.w + x
			own := channel(r.Pattern, x, y)

			// Own colour.
			switch {
			case trusted[i]:
				out[i][own] = data[i]
			case estimated[i]:
				out[i][own] = data[i]
			default:
				value, ok := channelSupport(data, trusted, m, r.Pattern, x, y, own, nearest)
				if ok {
					out[i][own] = value
					estimated[i] = true
				} else {
					out[i][own] = 0
					review[i] = true
				}
			}

			// Interpolated colours.
			for c := 0; c < 3; c++ {
				if c == own {
					continue
				}
				value, ok := channelSupport(data, trusted, m, r.Pattern, x, y, c, nearest)
				if !ok {
					out[i][c] = 0
					review[i] = true
					continue
				}
				out[i][c] = value
			}
		}
	}
	return out
}

// channelSupport averages trustworthy same-colour neighbours. It tries the
// orthogonal ring first, then the diagonal ring, and finally a same-colour
// ring out to radius 2. That last tier is what recovers a red or blue
// photosite's own colour when the site itself is untrusted: in a Bayer
// lattice the nearest red or blue sample is exactly two pixels away
// diagonally, beyond the ±1 demosaic rings. Averaging a handful of real
// measurements keeps a thin measured detail intact around a concealed site.
func channelSupport(data []float64, trusted []bool, m mosaic, pattern string, x, y, c int, nearest bool) (float64, bool) {
	if sum, n := trustedNeighbors(data, trusted, m, pattern, x, y, c, orthogonal, nearest); n > 0 {
		return sum / float64(n), true
	}
	if sum, n := trustedNeighbors(data, trusted, m, pattern, x, y, c, diagonal, nearest); n > 0 {
		return sum / float64(n), true
	}
	if values := sameColorRing(data, nil, trusted, m, pattern, x, y, c, 2); len(values) > 0 {
		return median64(values), true
	}
	return 0, false
}

// trustedNeighbors sums same-colour neighbours that are flagged trusted.
func trustedNeighbors(data []float64, trusted []bool, m mosaic, pattern string, x, y, c int, directions [4]samplePoint, nearest bool) (float64, int) {
	sum := 0.0
	n := 0
	for _, d := range directions {
		u, v := x+d.x, y+d.y
		if u < 0 || v < 0 || u >= m.w || v >= m.h || channel(pattern, u, v) != c {
			continue
		}
		j := v*m.w + u
		if !trusted[j] {
			continue
		}
		sum += data[j]
		n++
		if nearest {
			break
		}
	}
	return sum, n
}
