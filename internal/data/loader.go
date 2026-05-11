package data

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

type Bar struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

func LoadAndTransform(filePath string, timeframeMinutes int) ([]Bar, error) {
	raw, err := loadBars(filePath)
	if err != nil {
		return nil, err
	}

	if timeframeMinutes > 1 {
		raw = aggregateBars(raw, timeframeMinutes)
	}

	return CalculateHeikenAshi(raw), nil
}

func LoadOHLC(filePath string, timeframeMinutes int) ([]Bar, error) {
	raw, err := loadBars(filePath)
	if err != nil {
		return nil, err
	}

	if timeframeMinutes > 1 {
		raw = aggregateBars(raw, timeframeMinutes)
	}

	return raw, nil
}

func loadBars(filePath string) ([]Bar, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	bars := make([]Bar, 0, 4096)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		bar, ok, err := parseLine(line)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		bars = append(bars, bar)
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return bars, nil
}

func parseLine(line string) (Bar, bool, error) {
	delimiter := ";"
	if strings.Contains(line, ",") && !strings.Contains(line, ";") {
		delimiter = ","
	}
	fields := strings.Split(line, delimiter)
	if len(fields) < 5 {
		return Bar{}, false, nil
	}

	if _, err := strconv.ParseFloat(strings.TrimSpace(fields[1]), 64); err != nil {
		return Bar{}, false, nil
	}

	t, err := parseTime(strings.TrimSpace(fields[0]))
	if err != nil {
		return Bar{}, false, fmt.Errorf("parse time %q: %w", fields[0], err)
	}
	o, err := strconv.ParseFloat(strings.TrimSpace(fields[1]), 64)
	if err != nil {
		return Bar{}, false, err
	}
	h, err := strconv.ParseFloat(strings.TrimSpace(fields[2]), 64)
	if err != nil {
		return Bar{}, false, err
	}
	l, err := strconv.ParseFloat(strings.TrimSpace(fields[3]), 64)
	if err != nil {
		return Bar{}, false, err
	}
	c, err := strconv.ParseFloat(strings.TrimSpace(fields[4]), 64)
	if err != nil {
		return Bar{}, false, err
	}

	vol := 0.0
	if len(fields) > 5 {
		vol, _ = strconv.ParseFloat(strings.TrimSpace(fields[5]), 64)
	}

	return Bar{
		Time:   t,
		Open:   o,
		High:   h,
		Low:    l,
		Close:  c,
		Volume: vol,
	}, true, nil
}

func parseTime(v string) (time.Time, error) {
	layouts := []string{
		"20060102 150405",
		"2006-01-02 15:04:05",
		"2006/01/02 15:04:05",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported layout")
}

func aggregateBars(raw []Bar, timeframeMinutes int) []Bar {
	if len(raw) == 0 || timeframeMinutes <= 1 {
		return raw
	}

	out := make([]Bar, 0, len(raw)/timeframeMinutes+1)
	var current Bar
	var bucketStart time.Time
	haveCurrent := false

	for _, bar := range raw {
		start := floorToMinutes(bar.Time, timeframeMinutes)
		if !haveCurrent || !start.Equal(bucketStart) {
			if haveCurrent {
				out = append(out, current)
			}
			bucketStart = start
			current = Bar{
				Time:   start,
				Open:   bar.Open,
				High:   bar.High,
				Low:    bar.Low,
				Close:  bar.Close,
				Volume: bar.Volume,
			}
			haveCurrent = true
			continue
		}

		current.High = math.Max(current.High, bar.High)
		current.Low = math.Min(current.Low, bar.Low)
		current.Close = bar.Close
		current.Volume += bar.Volume
	}

	if haveCurrent {
		out = append(out, current)
	}

	return out
}

func floorToMinutes(t time.Time, timeframeMinutes int) time.Time {
	minute := (t.Minute() / timeframeMinutes) * timeframeMinutes
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), minute, 0, 0, t.Location())
}

func CalculateHeikenAshi(raw []Bar) []Bar {
	ha := make([]Bar, len(raw))
	for i, rb := range raw {
		haClose := round((rb.Open+rb.High+rb.Low+rb.Close)/4, 4)
		var haOpen float64
		if i == 0 {
			haOpen = (rb.Open + rb.Close) / 2
		} else {
			haOpen = (ha[i-1].Open + ha[i-1].Close) / 2
		}
		haOpen = round(haOpen, 4)
		haHigh := math.Max(rb.High, math.Max(haOpen, haClose))
		haLow := math.Min(rb.Low, math.Min(haOpen, haClose))

		ha[i] = Bar{
			Time:   rb.Time,
			Open:   haOpen,
			High:   round(haHigh, 4),
			Low:    round(haLow, 4),
			Close:  haClose,
			Volume: rb.Volume,
		}
	}
	return ha
}

func round(v float64, places int) float64 {
	factor := math.Pow(10, float64(places))
	return math.Round(v*factor) / factor
}
