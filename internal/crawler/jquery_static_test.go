package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestJQueryStaticContractDoesNotGuessEventOrUnknownData(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	source := `var cursor=4;function load(value){$.get('/service/list',{page:value});}load(cursor);$(window).on('scroll',function(){cursor+=1;load(cursor);});function unused(input){$.get('/service/unknown?page=99',{page:input});}function localClient($){$.get('/service/shadow?page=99',{page:99});}function wrongMethod(input){$.ajax({url:'/service/uncertain?page=99',method:input,type:'GET',data:{page:3}});}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Method+" "+r.URL.RequestURI()]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, source)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		}
	}))
	defer server.Close()
	opts := DefaultOptions()
	opts.JSEngine = JSEngineGoja
	opts.FuzzPaths, opts.ProbeOpenAPI, opts.RouteExpand = false, false, false
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxURLs = 1, 20
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), server.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits["GET /service/list?page=4"] != 1 || len(hits) != 3 {
		t.Fatalf("requests=%v rows=%+v", hits, rows)
	}
}
