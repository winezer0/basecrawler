package base

import (
	"fmt"
	"math"
)

// This is declared execution input, never measured screen or browser evidence.
// Zero/empty fields are unknown, not an instruction to return matches=false.
type MediaEnvironment struct {
	Width         float64 `json:"width,omitempty"`
	Height        float64 `json:"height,omitempty"`
	DPR           float64 `json:"dpr,omitempty"`
	Type          string  `json:"type,omitempty"`
	ColorScheme   string  `json:"color_scheme,omitempty"`
	ReducedMotion string  `json:"reduced_motion,omitempty"`
	Pointer       string  `json:"pointer,omitempty"`
	Hover         string  `json:"hover,omitempty"`
}

// Validate rejects invalid explicit media inputs.
func (e MediaEnvironment) Validate() error {
	for _, v := range []float64{e.Width, e.Height, e.DPR} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("invalid media dimension")
		}
	}
	for _, entry := range []struct {
		value   string
		allowed []string
	}{
		{e.Type, []string{"", "screen", "print"}}, {e.ColorScheme, []string{"", "light", "dark"}},
		{e.ReducedMotion, []string{"", "reduce", "no-preference"}}, {e.Pointer, []string{"", "none", "fine", "coarse"}}, {e.Hover, []string{"", "none", "hover"}},
	} {
		valid := false
		for _, allowed := range entry.allowed {
			if entry.value == allowed {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("invalid media environment value %q", entry.value)
		}
	}
	return nil
}

// DefaultMediaEnvironment returns a fresh deterministic desktop execution context.
func DefaultMediaEnvironment() MediaEnvironment {
	return MediaEnvironment{Width: 1280, Height: 720, DPR: 1, Type: "screen", ColorScheme: "light", ReducedMotion: "no-preference", Pointer: "fine", Hover: "hover"}
}
