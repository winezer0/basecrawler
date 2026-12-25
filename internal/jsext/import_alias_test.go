package jsext_test

import (
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext/goja"
)

// TestImportAliasMethod preserves imported HTTP aliases through the legacy entry point.
func TestImportAliasMethod(t *testing.T) {
	cases := []struct {
		name string
		src  string
		url  string
		want string
	}{
		{
			name: "具名别名 get",
			src:  `import { get as fetchIt } from "axios"; fetchIt("/api/alias-get");`,
			url:  "/api/alias-get",
			want: "GET",
		},
		{
			name: "具名别名 post",
			src:  `import { post as sendIt } from "axios"; sendIt("/api/alias-post");`,
			url:  "/api/alias-post",
			want: "POST",
		},
		{
			name: "具名别名 put",
			src:  `import { put as send } from "@/api/client"; send("/api/items/1");`,
			url:  "/api/items/1",
			want: "PUT",
		},
		{
			// 反例：名字不是动词时，即使来自 HTTP 模块也不该凭空造方法。
			name: "非动词名不猜",
			src:  `import { pick as p } from "lodash"; p("/api/not-http");`,
			url:  "/api/not-http",
			want: "",
		},
	}

	for _, c := range cases {
		reqs, err := goja.Extract([]byte(c.src))
		if err != nil {
			t.Errorf("%s: 解析失败: %v", c.name, err)
			continue
		}
		var got string
		found := false
		for _, r := range reqs {
			if r.URL == c.url {
				found = true
				got = r.Method
			}
		}
		if !found {
			var urls []string
			for _, r := range reqs {
				urls = append(urls, r.URL)
			}
			t.Errorf("%s: 未提取到 %s，实际 %v", c.name, c.url, urls)
			continue
		}
		if got != c.want {
			t.Errorf("%s: %s 的方法期望 %q，实际 %q", c.name, c.url, c.want, got)
		}
	}
}
