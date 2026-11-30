package workbench

import (
	"encoding/binary"
	"fmt"
)

type mosaic struct {
	w, h, max int
	pixels    []uint16
}

func parse(data []byte) (mosaic, error) {
	s := scanner{data: data}
	w, h, maximum, err := header(&s)
	if err != nil {
		return mosaic{}, err
	}
	stride := 1
	if maximum > 255 {
		stride = 2
	}
	data = data[s.at:]
	if len(data) != w*h*stride {
		return mosaic{}, fmt.Errorf("PGM 像素字节数与尺寸不符")
	}
	pixels := make([]uint16, w*h)
	for i := range pixels {
		if stride == 1 {
			pixels[i] = uint16(data[i])
		} else {
			pixels[i] = binary.BigEndian.Uint16(data[2*i:])
		}
		if int(pixels[i]) > maximum {
			return mosaic{}, fmt.Errorf("像素超过 PGM 最大等级")
		}
	}
	return mosaic{w, h, maximum, pixels}, nil
}
