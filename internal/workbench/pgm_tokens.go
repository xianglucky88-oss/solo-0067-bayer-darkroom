package workbench

import "fmt"

type scanner struct {
	data []byte
	at   int
}

func space(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f'
}
func (s *scanner) token() (string, error) {
	for s.at < len(s.data) {
		if space(s.data[s.at]) {
			s.at++
			continue
		}
		if s.data[s.at] != '#' {
			break
		}
		for s.at < len(s.data) && s.data[s.at] != '\n' && s.data[s.at] != '\r' {
			s.at++
		}
	}
	start := s.at
	for s.at < len(s.data) && !space(s.data[s.at]) && s.data[s.at] != '#' {
		s.at++
		if s.at-start > 12 {
			return "", fmt.Errorf("PGM 标头字段过长")
		}
	}
	if s.at == start {
		return "", fmt.Errorf("PGM 标头截断")
	}
	return string(s.data[start:s.at]), nil
}
