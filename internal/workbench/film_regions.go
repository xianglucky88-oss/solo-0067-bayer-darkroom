package workbench

// connectedRegions 用 4 邻域 BFS 统计不可还原颜色的连通区域，
// 便于在结果中说明每处缺色的位置与大小，而不是只给一个总数。
func connectedRegions(valid []bool, w, h int) []regionStat {
	visited := make([]bool, len(valid))
	var regions []regionStat
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			start := y*w + x
			if valid[start] || visited[start] {
				continue
			}
			minX, maxX, minY, maxY := x, x, y, y
			pixels := 0
			queue := []int{start}
			visited[start] = true
			for len(queue) > 0 {
				i := queue[0]
				queue = queue[1:]
				cx, cy := i%w, i/w
				pixels++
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
					if visited[j] || valid[j] {
						continue
					}
					visited[j] = true
					queue = append(queue, j)
				}
			}
			regions = append(regions, regionStat{
				X:      minX,
				Y:      minY,
				W:      maxX - minX + 1,
				H:      maxY - minY + 1,
				Pixels: pixels,
			})
		}
	}
	return regions
}
