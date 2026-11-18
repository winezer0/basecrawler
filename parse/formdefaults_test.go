package parse

import (
	"net/url"
	"strings"
	"testing"
)

func TestFormDefaultQueryUsesSuccessfulControlsInsteadOfAlternatives(t *testing.T) {
	form := parseFormHTML(t, `<form id="f"><input name="q"><input name="same" value="a"><input name="same" value="b">
 <input name="token" type="hidden" value=" a+b "><input name="disabled" disabled value="x">
 <input name="off" type="checkbox" value="no"><input name="on" type="checkbox" checked>
 <input type="radio" name="r" value="wrong"><input type="radio" name="r" checked value="right">
 <select name="s"><option value="first">A</option><option value="second">B</option></select>
 <select name="m" multiple><option selected value="1">one</option><optgroup disabled><option selected value="2">two</option></optgroup><option selected>three words</option></select>
 <textarea name="text">hello
world</textarea><input name="go" type="submit" value="Go">
 <fieldset disabled><legend><input name="legend" value="yes"></legend><input name="blocked" value="no"></fieldset>
 <input name="elsewhere" form="other" value="no"></form><input name="external" form="f" value="ok">`)
	query, ok := FormDefaultQuery(form)
	if !ok {
		t.Fatal("unrepresentable form")
	}
	got, _ := url.ParseQuery(query)
	want := url.Values{"q": {""}, "same": {"a", "b"}, "token": {" a+b "}, "on": {"on"}, "r": {"right"}, "s": {"first"}, "m": {"1", "three words"}, "text": {"hello\r\nworld"}, "legend": {"yes"}, "external": {"ok"}}
	if got.Encode() != want.Encode() {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestFormDefaultsRejectIncompleteAndBrowserSanitizedControls(t *testing.T) {
	for _, body := range []string{`<form><input name="x" type="range"></form>`, `<form>` + strings.Repeat(`<input name="x" value="y">`, 129) + `</form>`} {
		if q, ok := FormDefaultQuery(parseFormHTML(t, body)); ok {
			t.Fatalf("accepted incomplete defaults %q", q)
		}
	}
}
