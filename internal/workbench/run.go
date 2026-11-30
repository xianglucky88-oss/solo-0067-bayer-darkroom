package workbench

func run(r request) (result, error) {
	if err := validate(r); err != nil {
		return result{}, err
	}
	m, err := parse(r.Raw)
	if err != nil {
		return result{}, err
	}
	data := rebuild(calibrate(m, r.Black, r.White), m, r)
	balance(data, r.Red, r.Blue)
	clipped := expose(data, r.EV)
	display := preview(m, data)
	view, err := pngBytes(display)
	if err != nil {
		return result{}, err
	}
	lin, err := pngBytes(linear(m, data))
	if err != nil {
		return result{}, err
	}
	sensor, err := pngBytes(rawView(m))
	if err != nil {
		return result{}, err
	}
	return result{m.w, m.h, sensor, view, lin, clipped, histogram(display)}, nil
}
