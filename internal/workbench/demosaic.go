package workbench

type rgb [3]float64

// rebuild is the plain reconstruction entry point kept for callers that have
// no provenance information: every source sample is treated as a trusted
// measurement. The main pipeline uses reconstruct with explicit flags instead.
func rebuild(data []float64, m mosaic, r request) []rgb {
	trusted := make([]bool, len(data))
	for i := range trusted {
		trusted[i] = true
	}
	estimated := make([]bool, len(data))
	review := make([]bool, len(data))
	return reconstruct(data, trusted, estimated, review, m, r)
}
