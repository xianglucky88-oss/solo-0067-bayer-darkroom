package workbench

import "math"

func chips(x, y float64) rgb {
	bands := [5]rgb{{.78, .25, .13}, {.17, .62, .29}, {.12, .31, .82}, {.76, .69, .25}, {.78, .81, .81}}
	p := bands[min(4, int(x*5))]
	light := (.21 + .79*(1-y)) * (.9 + .1*math.Cos(x*63)) * max(.35, 1-.65*math.Hypot(x-.5, y-.45))
	if math.Hypot(x-.48, y-.55) < .19 {
		p = rgb{.77, .52, .28}
		light *= 1.28
	}
	for i := range p {
		p[i] = min(1, p[i]*light)
	}
	return p
}
