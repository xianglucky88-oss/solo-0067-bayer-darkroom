package workbench

func channel(pattern string, x, y int) int {
	switch pattern[2*(y%2)+x%2] {
	case 'R':
		return 0
	case 'G':
		return 1
	default:
		return 2
	}
}
