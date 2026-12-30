package board

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const day = 24 * time.Hour

var (
	nowModifyCall = regexp.MustCompile(`\{\{\s*nowModify\s+"([^"]*)"\s*\}\}`)
	spanPart      = regexp.MustCompile(`^(\d+(?:\.\d+)?)(mo|[hdwyDWMY])`)
)

// The units and their lengths are those of gh-dash.
var spanUnits = map[string]time.Duration{
	"h": time.Hour,
	"d": day, "D": day,
	"w": 7 * day, "W": 7 * day,
	"mo": 30 * day, "M": 30 * day,
	"y": 365 * day, "Y": 365 * day,
}

func expand(filters string, now time.Time) (string, error) {
	var failed error
	expanded := nowModifyCall.ReplaceAllStringFunc(filters, func(call string) string {
		span, err := parseSpan(nowModifyCall.FindStringSubmatch(call)[1])
		if err != nil {
			failed = err
			return call
		}
		return now.Add(span).Format(time.DateOnly)
	})
	switch {
	case failed != nil:
		return "", failed
	case strings.Contains(expanded, "{{"):
		return "", errors.New(`the filters use a template that sitrep does not know: only {{ nowModify "-2w" }} works`)
	}
	return expanded, nil
}

func parseSpan(text string) (time.Duration, error) {
	invalid := fmt.Errorf("nowModify %q is not a time span: write it like -2w, with the units h, d, w, mo and y", text)
	rest, negative := strings.CutPrefix(text, "-")
	if rest == "" {
		return 0, invalid
	}
	var span time.Duration
	for rest != "" {
		part := spanPart.FindStringSubmatch(rest)
		if part == nil {
			return 0, invalid
		}
		count, err := strconv.ParseFloat(part[1], 64)
		if err != nil {
			return 0, invalid
		}
		span += time.Duration(count * float64(spanUnits[part[2]]))
		rest = rest[len(part[0]):]
	}
	if negative {
		span = -span
	}
	return span, nil
}
