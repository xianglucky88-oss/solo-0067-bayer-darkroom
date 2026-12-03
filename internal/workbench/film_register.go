package workbench

import "sort"

// register 利用胶片侧缘的定位记号求 B 档相对 A 档的整数位移 (sx,sy)：
// B 档像素 (x+sx, y+sy) 与 A 档像素 (x,y) 对应同一胶片位置。
// 做法：分别在两档画面的左右侧缘，用局部对比度检测高透射记号的连通块形心，
// 再对同侧记号的位移取中位数；记号随胶片整体移动，不受画面内容与灯增益影响。
func register(a, b passData) (int, int) {
	ca := fiducialCenters(a)
	cb := fiducialCenters(b)
	if len(ca) == 0 || len(cb) == 0 {
		return 0, 0
	}
	var sx, sy []int
	side := func(x int) int {
		if x < a.m.w/2 {
			return 0
		}
		return 1
	}
	// 同侧记号按 y 排序后一一配对。
	groups := [2][]point{{}, {}}
	for _, p := range ca {
		groups[side(p.x)] = append(groups[side(p.x)], p)
	}
	for s := 0; s < 2; s++ {
		var bGroup []point
		for _, p := range cb {
			if side(p.x) == s {
				bGroup = append(bGroup, p)
			}
		}
		sort.Slice(groups[s], func(i, j int) bool { return groups[s][i].y < groups[s][j].y })
		sort.Slice(bGroup, func(i, j int) bool { return bGroup[i].y < bGroup[j].y })
		for i := 0; i < len(groups[s]) && i < len(bGroup); i++ {
			sx = append(sx, bGroup[i].x-groups[s][i].x)
			sy = append(sy, bGroup[i].y-groups[s][i].y)
		}
	}
	if len(sx) == 0 {
		return 0, 0
	}
	sort.Ints(sx)
	sort.Ints(sy)
	return sx[len(sx)/2], sy[len(sy)/2]
}

type point struct{ x, y int }

// fiducialCenters 在侧缘条带内检测比同列局部背景明显更亮的紧凑连通块，返回形心。
// 用相对对比度而非绝对阈值，这样两档灯增益不同也能找到同一组记号。
func fiducialCenters(p passData) []point {
	w, h := p.m.w, p.m.h
	den := float64(p.m.max)
	value := func(x, y int) (float64, bool) {
		i := y*w + x
		if !p.reliable[i] {
			return 0, false
		}
		c := channel(p.filmPattern, x, y)
		return float64(p.m.pixels[i])/den - p.black[c], true
	}
	const band = 14
	bright := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x > band && x < w-band {
				continue
			}
			v, ok := value(x, y)
			if !ok {
				continue
			}
			// 局部背景：取侧缘上、下足够远处（避开 8px 记号自身）的中位数。
			var ref []float64
			for k := -24; k <= 24; k += 4 {
				if absI(k) < 12 {
					continue // 跳过记号所在的近邻窗口
				}
				ry := y + k
				if ry < 0 || ry >= h {
					continue
				}
				if rv, ok := value(x, ry); ok {
					ref = append(ref, rv)
				}
			}
			if len(ref) < 4 {
				continue
			}
			background := median(ref)
			// 记号透射率显著高于远景背景（相对 +30% 且绝对差 0.04 以上）。
			if v > background*1.3 && v-background > .04 {
				bright[y*w+x] = true
			}
		}
	}
	visited := make([]bool, w*h)
	var centers []point
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			start := y*w + x
			if !bright[start] || visited[start] {
				continue
			}
			sumX, sumY, n := 0, 0, 0
			minX, maxX, minY, maxY := w, 0, h, 0
			queue := []int{start}
			visited[start] = true
			for len(queue) > 0 {
				i := queue[0]
				queue = queue[1:]
				cx, cy := i%w, i/w
				sumX += cx
				sumY += cy
				n++
				minX = min(minX, cx)
				maxX = max(maxX, cx)
				minY = min(minY, cy)
				maxY = max(maxY, cy)
				for _, d := range orthogonal {
					u, v := cx+d.x, cy+d.y
					if u < 0 || v < 0 || u >= w || v >= h {
						continue
					}
					j := v*w + u
					if visited[j] || !bright[j] {
						continue
					}
					visited[j] = true
					queue = append(queue, j)
				}
			}
			// 记号为紧凑方块：按面积与外接框过滤噪声和长条伪块。
			bw, bh := maxX-minX+1, maxY-minY+1
			if n >= 16 && bw <= 14 && bh <= 14 {
				centers = append(centers, point{sumX / n, sumY / n})
			}
		}
	}
	return centers
}
