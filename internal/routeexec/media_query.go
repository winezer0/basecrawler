package routeexec

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var mediaFeatureRE = regexp.MustCompile(`^([a-z][a-z-]*)\s*:\s*([a-z0-9.+-]+)$`)
var mediaRangeRE = regexp.MustCompile(`^([a-z][a-z-]*|[-+]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:px|dppx|dpi)?)\s*(<=|>=|<|>|=)\s*([a-z][a-z-]*|[-+]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:px|dppx|dpi)?)(?:\s*(<=|>=|<|>|=)\s*([-+]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:px|dppx|dpi)?))?$`)
var mediaNumberRE = regexp.MustCompile(`^([-+]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+))(px|dppx|dpi)?$`)

// This bounded subset intentionally rejects unimplemented features. It does
// not claim the full CSS parser, layout engine, or CSSOM serialization contract.
func evaluateMediaQuery(query string, environment MediaEnvironment) (bool, error) {
	if len(query) > 2048 {
		return false, fmt.Errorf("%w: query length limit", ErrMediaUnsupported)
	}
	query = strings.ToLower(strings.Join(strings.Fields(query), " "))
	if query == "" {
		return true, nil
	}
	return evaluateMediaCondition(query, environment, 0)
}

func splitMediaCondition(s, separator string) ([]string, error) {
	depth, start := 0, 0
	parts := []string{}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("%w: unbalanced parentheses", ErrMediaUnsupported)
			}
		}
		if depth == 0 && strings.HasPrefix(s[i:], separator) {
			parts = append(parts, strings.TrimSpace(s[start:i]))
			i += len(separator) - 1
			start = i + 1
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("%w: unbalanced parentheses", ErrMediaUnsupported)
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	if len(parts) > 64 {
		return nil, fmt.Errorf("%w: condition count limit", ErrMediaUnsupported)
	}
	for _, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("%w: empty condition", ErrMediaUnsupported)
		}
	}
	return parts, nil
}

func evaluateMediaCondition(s string, e MediaEnvironment, depth int) (bool, error) {
	if depth > 16 {
		return false, fmt.Errorf("%w: nesting limit", ErrMediaUnsupported)
	}
	for _, separator := range []string{",", " or ", " and "} {
		parts, err := splitMediaCondition(s, separator)
		if err != nil {
			return false, err
		}
		if len(parts) > 1 {
			if separator == " or " {
				andParts, err := splitMediaCondition(s, " and ")
				if err != nil {
					return false, err
				}
				if len(andParts) > 1 {
					return false, fmt.Errorf("%w: mixed condition operators require parentheses", ErrMediaUnsupported)
				}
			}
			// A leading legacy 'not screen and ...' negates the whole query.
			if separator == " and " && strings.HasPrefix(s, "not ") && !strings.HasPrefix(strings.TrimPrefix(s, "not "), "(") {
				value, err := evaluateMediaCondition(strings.TrimPrefix(s, "not "), e, depth+1)
				return !value, err
			}
			value := separator == " and "
			for _, part := range parts {
				next, err := evaluateMediaCondition(part, e, depth+1)
				if err != nil {
					return false, err
				}
				if separator == " and " {
					value = value && next
				} else {
					value = value || next
				}
			}
			return value, nil
		}
	}
	if strings.HasPrefix(s, "not ") {
		value, err := evaluateMediaCondition(strings.TrimSpace(s[4:]), e, depth+1)
		return !value, err
	}
	if strings.HasPrefix(s, "only ") {
		return evaluateMediaCondition(strings.TrimSpace(s[5:]), e, depth+1)
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if strings.Contains(inner, "(") {
			return evaluateMediaCondition(inner, e, depth+1)
		}
		return evaluateMediaFeature(inner, e)
	}
	switch s {
	case "all":
		return true, nil
	case "screen", "print":
		if e.Type == "" {
			return false, fmt.Errorf("%w: media type", ErrMediaContext)
		}
		return s == e.Type, nil
	}
	return false, fmt.Errorf("%w: media condition %q", ErrMediaUnsupported, s)
}

func mediaNumericFeature(name string, e MediaEnvironment) (float64, error) {
	var value float64
	switch name {
	case "width":
		value = e.Width
	case "height":
		value = e.Height
	case "resolution":
		value = e.DPR
	default:
		return 0, fmt.Errorf("%w: numeric feature %s", ErrMediaUnsupported, name)
	}
	if value == 0 {
		return 0, fmt.Errorf("%w: %s", ErrMediaContext, name)
	}
	return value, nil
}

func mediaNumericValue(value, feature string) (float64, error) {
	match := mediaNumberRE.FindStringSubmatch(value)
	if match == nil {
		return 0, fmt.Errorf("%w: numeric value %q", ErrMediaUnsupported, value)
	}
	number, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, err
	}
	unit := match[2]
	if feature == "resolution" {
		if unit == "dpi" {
			return number / 96, nil
		}
		if unit == "dppx" {
			return number, nil
		}
	} else if unit == "px" || unit == "" && number == 0 {
		return number, nil
	}
	return 0, fmt.Errorf("%w: unit %q for %s", ErrMediaUnsupported, unit, feature)
}

func compareMedia(a float64, op string, b float64) bool {
	switch op {
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	default:
		return a == b
	}
}

func evaluateMediaFeature(s string, e MediaEnvironment) (bool, error) {
	if match := mediaFeatureRE.FindStringSubmatch(s); match != nil {
		name, value, op := match[1], match[2], "="
		if strings.HasPrefix(name, "min-") {
			name = strings.TrimPrefix(name, "min-")
			op = ">="
		} else if strings.HasPrefix(name, "max-") {
			name = strings.TrimPrefix(name, "max-")
			op = "<="
		}
		if name == "width" || name == "height" || name == "resolution" {
			actual, err := mediaNumericFeature(name, e)
			if err != nil {
				return false, err
			}
			expected, err := mediaNumericValue(value, name)
			return compareMedia(actual, op, expected), err
		}
		if op != "=" {
			return false, fmt.Errorf("%w: discrete range %s", ErrMediaUnsupported, s)
		}
		var actual string
		allowed := []string{}
		switch name {
		case "prefers-color-scheme":
			actual = e.ColorScheme
			allowed = []string{"light", "dark"}
		case "prefers-reduced-motion":
			actual = e.ReducedMotion
			allowed = []string{"reduce", "no-preference"}
		case "pointer":
			actual = e.Pointer
			allowed = []string{"none", "fine", "coarse"}
		case "hover":
			actual = e.Hover
			allowed = []string{"none", "hover"}
		case "orientation":
			allowed = []string{"landscape", "portrait"}
			if e.Width == 0 || e.Height == 0 {
				return false, fmt.Errorf("%w: orientation dimensions", ErrMediaContext)
			}
			actual = "landscape"
			if e.Height >= e.Width {
				actual = "portrait"
			}
		default:
			return false, fmt.Errorf("%w: feature %s", ErrMediaUnsupported, name)
		}
		valid := false
		for _, candidate := range allowed {
			if value == candidate {
				valid = true
				break
			}
		}
		if !valid {
			return false, fmt.Errorf("%w: value %q for %s", ErrMediaUnsupported, value, name)
		}
		if actual == "" {
			return false, fmt.Errorf("%w: %s", ErrMediaContext, name)
		}
		return actual == value, nil
	}
	if match := mediaRangeRE.FindStringSubmatch(s); match != nil {
		name := match[1]
		reverse := false
		if mediaNumberRE.MatchString(name) {
			name = match[3]
			reverse = true
		}
		actual, err := mediaNumericFeature(name, e)
		if err != nil {
			return false, err
		}
		literal := match[3]
		if reverse {
			literal = match[1]
		}
		expected, err := mediaNumericValue(literal, name)
		if err != nil {
			return false, err
		}
		value := compareMedia(actual, match[2], expected)
		if reverse {
			value = compareMedia(expected, match[2], actual)
		}
		if match[4] != "" {
			if !reverse {
				return false, fmt.Errorf("%w: invalid range chain", ErrMediaUnsupported)
			}
			if match[2] == "=" || match[4] == "=" || match[2][0] != match[4][0] {
				return false, fmt.Errorf("%w: inconsistent range direction", ErrMediaUnsupported)
			}
			last, err := mediaNumericValue(match[5], name)
			if err != nil {
				return false, err
			}
			value = value && compareMedia(actual, match[4], last)
		}
		return value, nil
	}
	if s == "width" || s == "height" || s == "resolution" {
		actual, err := mediaNumericFeature(s, e)
		return actual > 0, err
	}
	return false, fmt.Errorf("%w: feature syntax %q", ErrMediaUnsupported, s)
}
