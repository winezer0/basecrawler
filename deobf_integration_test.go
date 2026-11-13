package basecrawler

import (
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/parse"
)

func TestParseOptionsDeobfExecIntegration(t *testing.T) {
	src := "var _0x4f2a=[String.fromCharCode(0x47,0x45,0x54)," +
		"String.fromCharCode(0x2f,0x61,0x70,0x69,0x2f,0x76,0x33,0x2f,0x69,0x6e,0x74,0x65,0x72,0x6e,0x61,0x6c,0x2f,0x72,0x65,0x70,0x6f,0x72,0x74)];\n" +
		"function _0x1a2b(_0x1){return _0x4f2a[_0x1-0x0];}\n" +
		"fetch(_0x1a2b(0x1),{method:_0x1a2b(0x0)});"

	opts := DefaultOptions()
	got := parse.ParseJS([]byte(src), opts.parseOptions(&base.LimitReport{}))
	for _, req := range got {
		if strings.Contains(req.Raw, "/internal/report") {
			return
		}
	}
	t.Fatalf("configured parse pipeline did not recover the endpoint: %+v", got)
}
