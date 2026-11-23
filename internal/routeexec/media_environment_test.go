package routeexec

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestDeclaredMediaQueriesEvaluateActualConditions(t *testing.T) {
	e := MediaEnvironment{Width: 1000, Height: 600, DPR: 2, Type: "screen", ColorScheme: "dark", ReducedMotion: "reduce", Pointer: "fine", Hover: "hover"}
	for _, test := range []struct {
		query string
		want  bool
	}{
		{"", true}, {"all", true}, {"screen", true}, {"print", false},
		{"(max-width: 767px)", false}, {"(width < 1001px)", true}, {"(min-width: 1000px)", true},
		{"(767px < width <= 1000px)", true}, {"(width)", true}, {"(height: 600px)", true},
		{"(width: 0)", false}, {"(resolution: 192dpi)", true}, {"(min-resolution: 1.5dppx)", true},
		{"(prefers-color-scheme: dark)", true}, {"(prefers-color-scheme: light)", false},
		{"(prefers-reduced-motion: reduce)", true}, {"(prefers-reduced-motion: no-preference)", false},
		{"(orientation: landscape)", true}, {"(orientation: portrait)", false},
		{"(hover: hover)", true}, {"(pointer: coarse)", false},
		{"only screen and (width >= 1000px)", true}, {"not screen and (min-width: 1000px)", false},
		{"not screen and (width > 1000px)", true}, {"(width > 1001px), (prefers-color-scheme: dark)", true},
		{"((width > 999px) and (not (prefers-color-scheme: light)))", true},
		{"SCREEN\tAND\n(MIN-WIDTH: 1000PX)", true},
	} {
		t.Run(test.query, func(t *testing.T) {
			got, err := evaluateMediaQuery(test.query, e)
			if err != nil || got != test.want {
				t.Fatalf("got %v err=%v want=%v", got, err, test.want)
			}
		})
	}
}

func TestMissingAndUnsupportedMediaDoNotBecomeFalse(t *testing.T) {
	for _, test := range []struct {
		query string
		kind  error
	}{
		{"(max-width: 767px)", ErrMediaContext}, {"(prefers-color-scheme: dark)", ErrMediaContext}, {"screen", ErrMediaContext},
		{"(dynamic-range: high)", ErrMediaUnsupported}, {"(any-pointer: coarse)", ErrMediaUnsupported},
		{"(width: 1em)", ErrMediaUnsupported}, {"(orientation: invalid)", ErrMediaUnsupported},
		{"(400px <= width >= 800px)", ErrMediaUnsupported}, {"(width: 1px) and (height: 2px) or (width: 3px)", ErrMediaUnsupported},
		{"(width > 10px", ErrMediaUnsupported}, {strings.Repeat("a", 2049), ErrMediaUnsupported},
	} {
		t.Run(test.query[:min(len(test.query), 40)], func(t *testing.T) {
			e := MediaEnvironment{}
			if test.kind == ErrMediaUnsupported {
				e.Width, e.Height = 100, 200
			}
			_, err := evaluateMediaQuery(test.query, e)
			if !errors.Is(err, test.kind) {
				t.Fatalf("wanted %v got %v", test.kind, err)
			}
		})
	}
}

func TestMatchMediaKeepsProfilesIsolatedWithoutNetworkOrDisplay(t *testing.T) {
	for _, test := range []struct {
		name   string
		width  float64
		scheme string
		want   string
	}{
		{"wide-light", 1200, "light", "/wide-light"}, {"narrow-dark", 400, "dark", "/narrow-dark"},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := []byte(`export const routes=[];const mode=matchMedia("(max-width: 767px)").matches?"narrow":"wide";const scheme=window.matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light";if(window.innerWidth!==innerWidth||window.devicePixelRatio!==1)throw Error("inconsistent declared environment");fetch("/"+mode+"-"+scheme);`)
			got, err := ExtractByExec(src, ExecOptions{MediaEnvironment: &MediaEnvironment{Width: test.width, ColorScheme: test.scheme, DPR: 1}})
			if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != test.want {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
	_, err := ExtractByExec([]byte(`export const routes=[];matchMedia("(max-width: 767px)");`), ExecOptions{MediaEnvironment: &MediaEnvironment{}})
	if !errors.Is(err, ErrMediaContext) {
		t.Fatalf("missing profile must remain explicit: %v", err)
	}
}

func TestMediaQueryListStoresAndRemovesListeners(t *testing.T) {
	src := []byte(`export const routes=[];const media=matchMedia("(prefers-color-scheme: light)");if(!(media instanceof MediaQueryList)||!media.matches)throw Error("media list");let count=0;function handler(event){if(event.target!==media)throw Error("target");count++;}media.addListener(handler);media.addEventListener("change",handler);media.dispatchEvent(new Event("change"));media.removeListener(handler);media.dispatchEvent(new Event("change"));media.onchange=()=>count++;media.dispatchEvent(new Event("change"));if(count!==2)throw Error("listener semantics "+count);fetch("/listeners-verified");`)
	got, err := ExtractByExec(src, ExecOptions{MediaEnvironment: &MediaEnvironment{ColorScheme: "light"}})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestInvalidMediaEnvironmentIsRejected(t *testing.T) {
	for _, environment := range []MediaEnvironment{{Width: -1}, {Width: math.Inf(1)}, {DPR: math.NaN()}, {ColorScheme: "guess"}, {Pointer: "mouse"}} {
		_, err := ExtractByExec([]byte(`export const routes=[];`), ExecOptions{MediaEnvironment: &environment})
		if err == nil {
			t.Fatalf("invalid environment accepted: %+v", environment)
		}
	}
}

func TestDefaultMediaEnvironmentRunsWithoutConfiguration(t *testing.T) {
	src := []byte(`export const routes=[];if(innerWidth!==1280||innerHeight!==720||devicePixelRatio!==1)throw Error("dimensions");if(matchMedia("(max-width: 767px)").matches||!matchMedia("screen and (prefers-color-scheme: light)").matches||!matchMedia("(prefers-reduced-motion: no-preference)").matches||!matchMedia("(pointer: fine) and (hover: hover)").matches)throw Error("default profile");fetch("/default-context");`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/default-context" {
		t.Fatalf("%+v %v", got, err)
	}
}
