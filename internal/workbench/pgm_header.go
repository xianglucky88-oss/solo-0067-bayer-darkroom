package workbench

import (
	"fmt"
	"strconv"
)

func header(s *scanner) (int, int, int, error) {
	magic, err := s.token()
	if err != nil || magic != "P5" {
		return 0, 0, 0, fmt.Errorf("只支持 P5 二进制 PGM")
	}
	var numbers [3]int
	for i := range numbers {
		token, err := s.token()
		if err != nil {
			return 0, 0, 0, err
		}
		n, err := strconv.Atoi(token)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("PGM 数值无效")
		}
		numbers[i] = n
	}
	w, h, levels := numbers[0], numbers[1], numbers[2]
	if w < 4 || h < 4 || w > 768 || h > 768 || w*h > 400000 || levels < 1 || levels > 65535 {
		return 0, 0, 0, fmt.Errorf("PGM 尺寸或最大等级超出范围")
	}
	if s.at == len(s.data) || !space(s.data[s.at]) {
		return 0, 0, 0, fmt.Errorf("PGM 缺少像素分隔符")
	}
	s.at++
	stride := 1
	if levels > 255 {
		stride = 2
	}
	if len(s.data)-s.at == w*h*stride+1 && s.data[s.at-1] == '\r' && s.data[s.at] == '\n' {
		s.at++
	}
	return w, h, levels, nil
}
