package workbench

type samplePoint struct{ x, y int }

var orthogonal = [4]samplePoint{{-1, 0}, {0, -1}, {1, 0}, {0, 1}}
var diagonal = [4]samplePoint{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}}
