package workbench

import (
	"image"
	"math"
)

// Point 是原片像素坐标系中的整数位置（左上角为原点）。
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// CardRegion 描述操作者在同一张原片上圈出的一块中性卡面。
//
// 三种几何写法按优先级使用：自由圈选多边形 Points（至少 3 点）、
// 圆形 CX/CY/R、矩形 X/Y/W/H。坐标与 PGM 像素下标处于同一坐标系。
type CardRegion struct {
	ID    string `json:"id"`    // 操作者/前端给出的稳定标识；为空时由服务端分配
	Label string `json:"label"` // 可选备注，例如“暗灰卡”

	X      float64      `json:"x,omitempty"`
	Y      float64      `json:"y,omitempty"`
	W      float64      `json:"w,omitempty"`
	H      float64      `json:"h,omitempty"`
	CX     float64      `json:"cx,omitempty"`
	CY     float64      `json:"cy,omitempty"`
	R      float64      `json:"r,omitempty"`
	Points [][2]float64 `json:"points,omitempty"`
}

// geometryKind 标识圈选形状。
type geometryKind int

const (
	geoNone geometryKind = iota
	geoRect
	geoCircle
	geoPolygon
)

func (c CardRegion) kind() geometryKind {
	if len(c.Points) >= 3 {
		return geoPolygon
	}
	if c.R > 0 {
		return geoCircle
	}
	if c.W > 0 && c.H > 0 {
		return geoRect
	}
	return geoNone
}

// bounds 返回形状包围盒（浮点），无效形状返回 ok=false。
func (c CardRegion) bounds() (minX, minY, maxX, maxY float64, ok bool) {
	switch c.kind() {
	case geoRect:
		return c.X, c.Y, c.X + c.W, c.Y + c.H, true
	case geoCircle:
		return c.CX - c.R, c.CY - c.R, c.CX + c.R, c.CY + c.R, true
	case geoPolygon:
		minX, minY = math.Inf(1), math.Inf(1)
		maxX, maxY = math.Inf(-1), math.Inf(-1)
		for _, p := range c.Points {
			minX = math.Min(minX, p[0])
			minY = math.Min(minY, p[1])
			maxX = math.Max(maxX, p[0])
			maxY = math.Max(maxY, p[1])
		}
		return minX, minY, maxX, maxY, true
	}
	return 0, 0, 0, 0, false
}

// contains 判断像素采样点 (px,py) 是否落在圈选范围内。
// 像素下标按其整数坐标参与判定，矩形为左闭右开。
func (c CardRegion) contains(px, py int) bool {
	x, y := float64(px), float64(py)
	switch c.kind() {
	case geoRect:
		return x >= c.X && x < c.X+c.W && y >= c.Y && y < c.Y+c.H
	case geoCircle:
		dx, dy := x-c.CX, y-c.CY
		return dx*dx+dy*dy <= c.R*c.R
	case geoPolygon:
		return pointInPolygon(x, y, c.Points)
	}
	return false
}

func pointInPolygon(x, y float64, poly [][2]float64) bool {
	inside := false
	n := len(poly)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if (yi > y) != (yj > y) {
			// 边与水平射线 y 相交的 x 坐标。
			crossX := xj + (y-yi)*(xi-xj)/(yi-yj)
			if x < crossX {
				inside = !inside
			}
		}
	}
	return inside
}

// clippedBounds 把包围盒裁到图像像素范围 [0,w)×[0,h)，返回整数迭代区间。
func (c CardRegion) clippedBounds(w, h int) (image.Rectangle, bool) {
	minX, minY, maxX, maxY, ok := c.bounds()
	if !ok {
		return image.Rectangle{}, false
	}
	x0 := max(0, int(math.Floor(minX)))
	y0 := max(0, int(math.Floor(minY)))
	x1 := min(w, int(math.Ceil(maxX)))
	y1 := min(h, int(math.Ceil(maxY)))
	if x1 <= x0 || y1 <= y0 {
		return image.Rectangle{}, false
	}
	return image.Rect(x0, y0, x1, y1), true
}

// areaPixels 估计圈选覆盖的像素数（用于报告）。
func (c CardRegion) areaPixels(w, h int) int {
	b, ok := c.clippedBounds(w, h)
	if !ok {
		return 0
	}
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if c.contains(x, y) {
				n++
			}
		}
	}
	return n
}

// normalizeID 保证每张卡有稳定 ID。
func (c CardRegion) normalizeID(index int) CardRegion {
	if c.ID == "" {
		c.ID = "card-" + itoa(index+1)
	}
	return c
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
