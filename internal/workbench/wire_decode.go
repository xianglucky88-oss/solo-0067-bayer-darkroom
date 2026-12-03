package workbench

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// unmarshalBytes reads a base64 payload from a JSON string. A data URI prefix
// and embedded whitespace are tolerated, since calibration material is often
// exported by other tools.
func unmarshalBytes(data json.RawMessage) ([]byte, error) {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return nil, fmt.Errorf("应为 base64 字符串")
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(strings.ToLower(text), "data:") {
		if comma := strings.Index(text, ","); comma >= 0 {
			text = text[comma+1:]
		}
	}
	text = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		}
		return r
	}, text)
	if text == "" {
		return nil, fmt.Errorf("载荷为空")
	}
	if payload, err := base64.StdEncoding.DecodeString(text); err == nil {
		return payload, nil
	}
	if payload, err := base64.RawStdEncoding.DecodeString(text); err == nil {
		return payload, nil
	}
	return nil, fmt.Errorf("载荷不是有效的 base64")
}

func (f *darkFrame) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		f.Data = nil
		return nil
	}
	if text != "" && text[0] == '{' {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return err
		}
		for _, key := range []string{"data", "raw", "pgm", "base64", "content"} {
			if raw, ok := fields[key]; ok {
				payload, err := unmarshalBytes(raw)
				if err != nil {
					return err
				}
				f.Data = payload
				return nil
			}
		}
		// An object that is itself the payload string, e.g. {"Data": "..."}.
		var inner string
		if err := json.Unmarshal(data, &inner); err == nil {
			payload, err := unmarshalBytes(msgJSON(inner))
			if err != nil {
				return err
			}
			f.Data = payload
			return nil
		}
		return fmt.Errorf("暗场对象缺少 data/raw/pgm 载荷")
	}
	payload, err := unmarshalBytes(data)
	if err != nil {
		return err
	}
	f.Data = payload
	return nil
}

// MarshalJSON writes a frame in the documented {"data": "..."} shape so a
// request round-trips through JSON (the browser saves requests this way).
func (f darkFrame) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Data []byte `json:"data"`
	}{Data: f.Data})
}

// msgJSON wraps a plain string as a JSON string payload for unmarshalBytes.
func msgJSON(text string) json.RawMessage {
	b, _ := json.Marshal(text)
	return b
}

// darkFrameList accepts a JSON array of frames or an object wrapping one.
type darkFrameList []darkFrame

func (l *darkFrameList) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		*l = nil
		return nil
	}
	var frames []darkFrame
	if strings.HasPrefix(text, "[") {
		if err := json.Unmarshal(data, &frames); err != nil {
			return err
		}
		*l = frames
		return nil
	}
	if strings.HasPrefix(text, "{") {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return err
		}
		for _, key := range []string{"frames", "images", "pgms", "darkFrames"} {
			if raw, ok := fields[key]; ok {
				if err := json.Unmarshal(raw, &frames); err != nil {
					return err
				}
				*l = frames
				return nil
			}
		}
		// A single frame descriptor.
		var single darkFrame
		if err := json.Unmarshal(data, &single); err != nil {
			return err
		}
		*l = darkFrameList{single}
		return nil
	}
	var single darkFrame
	if err := json.Unmarshal(data, &single); err != nil {
		return err
	}
	*l = darkFrameList{single}
	return nil
}

func (p *point) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "" || text[0] != '[' {
		var object struct {
			X *int `json:"x"`
			Y *int `json:"y"`
		}
		if err := json.Unmarshal(data, &object); err != nil {
			return fmt.Errorf("坏点应为 [x, y] 或 {x, y}")
		}
		if object.X == nil || object.Y == nil {
			return fmt.Errorf("坏点缺少 x 或 y")
		}
		p.X, p.Y = *object.X, *object.Y
		return nil
	}
	var pair []int
	if err := json.Unmarshal(data, &pair); err != nil || len(pair) != 2 {
		return fmt.Errorf("坏点应为 [x, y]")
	}
	p.X, p.Y = pair[0], pair[1]
	return nil
}

// defectTable accepts the bad pixel list as pairs, objects, an object wrapping
// a list, or a text block of "x,y" / "x y" lines.
type defectTable []point

func (t *defectTable) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		*t = nil
		return nil
	}
	if strings.HasPrefix(text, "\"") {
		var block string
		if err := json.Unmarshal(data, &block); err != nil {
			return err
		}
		points, err := parseDefectText(block)
		if err != nil {
			return err
		}
		*t = points
		return nil
	}
	if strings.HasPrefix(text, "{") {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return err
		}
		for _, key := range []string{"points", "pixels", "defects", "pairs", "bad", "entries"} {
			if raw, ok := fields[key]; ok {
				var points defectTable
				if err := json.Unmarshal(raw, &points); err != nil {
					return err
				}
				*t = points
				return nil
			}
		}
		return fmt.Errorf("坏点表缺少 points/pixels 列表")
	}
	var points []point
	if err := json.Unmarshal(data, &points); err != nil {
		return err
	}
	*t = points
	return nil
}

func parseDefectText(block string) ([]point, error) {
	var points []point
	for index, raw := range strings.Split(block, "\n") {
		line := strings.TrimSpace(raw)
		if cut := strings.IndexByte(line, '#'); cut >= 0 {
			line = strings.TrimSpace(line[:cut])
		}
		if line == "" {
			continue
		}
		fields := strings.FieldsFunc(line, func(r rune) bool {
			return r == ',' || r == ';' || r == '\t' || r == ' '
		})
		if len(fields) != 2 {
			return nil, fmt.Errorf("坏点表第 %d 行应为 x,y", index+1)
		}
		x, errX := strconv.Atoi(fields[0])
		y, errY := strconv.Atoi(fields[1])
		if errX != nil || errY != nil {
			return nil, fmt.Errorf("坏点表第 %d 行坐标无效", index+1)
		}
		points = append(points, point{X: x, Y: y})
	}
	return points, nil
}

var frameAliases = []string{"darkFrames", "dark", "darks", "darkPGMs", "darkImages", "cappedFrames", "darkFramesPGM"}
var defectAliases = []string{"defects", "badPixels", "deadPixels", "hotPixels", "defectTable", "badPixelTable", "defectPixels", "badPixelList"}

// UnmarshalJSON decodes the documented request object. A few synonym keys for
// calibration material are accepted, and unknown fields still fail so typos
// are not silently ignored.
func (r *request) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("请求必须是 JSON 对象")
	}
	var unknown []string
	for key, raw := range fields {
		switch {
		case key == "raw" || key == "pgm" || key == "image":
			payload, err := unmarshalBytes(raw)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			r.Raw = payload
		case key == "pattern" || key == "cfa" || key == "bayer":
			if err := json.Unmarshal(raw, &r.Pattern); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		case key == "method":
			if err := json.Unmarshal(raw, &r.Method); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		case key == "black":
			if err := json.Unmarshal(raw, &r.Black); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		case key == "white":
			if err := json.Unmarshal(raw, &r.White); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		case key == "red":
			if err := json.Unmarshal(raw, &r.Red); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		case key == "blue":
			if err := json.Unmarshal(raw, &r.Blue); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		case key == "ev":
			if err := json.Unmarshal(raw, &r.EV); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		default:
			if matchKey(key, frameAliases) {
				var frames darkFrameList
				if err := json.Unmarshal(raw, &frames); err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
				r.DarkFrames = frames
				continue
			}
			if matchKey(key, defectAliases) {
				var table defectTable
				if err := json.Unmarshal(raw, &table); err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
				r.Defects = table
				continue
			}
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("未知字段 %s", strings.Join(unknown, ", "))
	}
	return nil
}

func matchKey(key string, aliases []string) bool {
	for _, alias := range aliases {
		if key == alias {
			return true
		}
	}
	return false
}
