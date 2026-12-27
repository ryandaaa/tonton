package subtitle

import (
	"errors"
	"golang.org/x/text/encoding/charmap"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

type Cue struct {
	Start, End time.Duration
	Text       string
}

var cueTime = regexp.MustCompile(`^(?:(\d{1,3}):)?([0-5]?\d):([0-5]\d)[,.](\d{3})$`)
var markup = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)

func parseCueTime(s string) (time.Duration, bool) {
	m := cueTime.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	return time.Duration(n(1))*time.Hour + time.Duration(n(2))*time.Minute + time.Duration(n(3))*time.Second + time.Duration(n(4))*time.Millisecond, true
}

// Read SRT and timestamped WebVTT cues, ignoring styling and cue identifiers.
func Parse(data string) ([]Cue, error) {
	data = strings.TrimPrefix(data, "\ufeff")
	data = strings.ReplaceAll(strings.ReplaceAll(data, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(data, "\n")
	var cues []Cue
	for i := 0; i < len(lines); i++ {
		left, right, ok := strings.Cut(lines[i], "-->")
		if !ok {
			continue
		}
		fields := strings.Fields(right)
		if len(fields) == 0 {
			continue
		}
		start, ok1 := parseCueTime(left)
		end, ok2 := parseCueTime(fields[0])
		if !ok1 || !ok2 || end <= start {
			continue
		}
		var body []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			body = append(body, strings.TrimSpace(lines[i]))
		}
		txt := markup.ReplaceAllString(strings.Join(body, "\n"), "")
		if strings.TrimSpace(txt) != "" {
			cues = append(cues, Cue{start, end, txt})
		}
	}
	if len(cues) == 0 {
		return nil, errors.New("No valid SRT or VTT cues found")
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Start < cues[j].Start })
	return cues, nil
}

func Decode(data []byte) string {
	if len(data) >= 2 && (data[0] == 0xff && data[1] == 0xfe || data[0] == 0xfe && data[1] == 0xff) {
		little := data[0] == 0xff
		words := make([]uint16, 0, (len(data)-2)/2)
		for i := 2; i+1 < len(data); i += 2 {
			a, b := uint16(data[i]), uint16(data[i+1])
			if little {
				words = append(words, a|b<<8)
			} else {
				words = append(words, a<<8|b)
			}
		}
		return string(utf16.Decode(words))
	}
	if utf8.Valid(data) {
		return string(data)
	}
	v, err := charmap.Windows1252.NewDecoder().Bytes(data)
	if err == nil {
		return string(v)
	}
	return strings.ToValidUTF8(string(data), "�")
}
func At(cues []Cue, pos time.Duration) string {
	// Search by start time and retain overlapping cues.
	end := sort.Search(len(cues), func(i int) bool { return cues[i].Start > pos })
	var active []string
	for _, cue := range cues[:end] {
		if pos < cue.End {
			active = append(active, cue.Text)
		}
	}
	return strings.Join(active, "\n")
}
