package routeexec

import (
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/dop251/goja"
	"golang.org/x/net/publicsuffix"
)

// DocumentCookieContext is a complete, observed snapshot for one document.
// Nil or Known=false means unknown, not an empty cookie string.
type DocumentCookieContext struct {
	Known      bool
	Cookies    []*http.Cookie
	ObservedAt time.Time
}

// ErrCookieContext means cookie state or its bounded simulation is unverified.
var ErrCookieContext = errors.New("document cookie context unavailable or limited")

type documentCookieEvent struct {
	origin *url.URL
	cookie http.Cookie
}

func validCookiePrefix(c *http.Cookie, u *url.URL) bool {
	if strings.HasPrefix(c.Name, "__Secure-") && (!c.Secure || u.Scheme != "https") {
		return false
	}
	return !strings.HasPrefix(c.Name, "__Host-") || (c.Secure && u.Scheme == "https" && c.Domain == "" && c.Path == "/")
}

func installDocumentCookie(vm *goja.Runtime, opts ExecOptions) error {
	u, err := url.Parse(opts.DocumentURL)
	known := err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") && opts.DocumentCookies != nil && opts.DocumentCookies.Known
	var events []documentCookieEvent
	protected := map[string]bool{}
	count, size := 0, 0
	if known {
		for _, c := range opts.DocumentCookies.Cookies {
			if c == nil {
				continue
			}
			count++
			size += len(c.String())
			if count > 128 || size > 64<<10 || len(c.String()) > 4096 {
				known = false
				break
			}
			copyCookie := *c
			if c.Partitioned {
				known = false
				break
			}
			if !validCookiePrefix(c, u) {
				continue
			}
			if copyCookie.MaxAge > 0 {
				if opts.DocumentCookies.ObservedAt.IsZero() || copyCookie.MaxAge > int((1<<63-1)/int64(time.Second)) {
					known = false
					break
				}
				copyCookie.Expires = opts.DocumentCookies.ObservedAt.Truncate(time.Millisecond).Add(time.Duration(copyCookie.MaxAge) * time.Second)
				copyCookie.MaxAge = 0
			}
			if c.Valid() != nil {
				known = false
				break
			}
			if c.HttpOnly {
				protected[c.Name] = true
				copyCookie.MaxAge = -1
				copyCookie.Value = ""
			}
			events = append(events, documentCookieEvent{u, copyCookie})
		}
	}
	pending := false
	_ = vm.Set("__cookieContextPending", func() bool { return pending })
	fail := func() { pending = true; panic(vm.NewTypeError(ErrCookieContext.Error())) }
	now := func() time.Time {
		fn, ok := goja.AssertFunction(vm.Get("__executionNowMS"))
		if !ok {
			fail()
		}
		v, e := fn(goja.Undefined())
		if e != nil {
			fail()
		}
		return time.UnixMilli(v.ToInteger())
	}
	currentURL := func() *url.URL {
		value := vm.Get("location")
		if value == nil {
			fail()
		}
		ref, e := url.Parse(value.ToObject(vm).Get("href").String())
		if e != nil || !strings.EqualFold(ref.Scheme, u.Scheme) || !strings.EqualFold(ref.Host, u.Host) {
			fail()
		}
		return ref
	}
	_ = vm.Set("__readDocumentCookie", func() string {
		if !known {
			fail()
		}
		var values []string
		jar, e := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
		if e != nil {
			fail()
		}
		clock := now()
		if opts.DocumentCookies.ObservedAt.UnixMilli() > clock.UnixMilli() {
			fail()
		}
		for _, event := range events {
			cookie := event.cookie
			if !cookie.Expires.IsZero() && !cookie.Expires.After(clock) {
				cookie.MaxAge = -1
			}
			cookie.Expires = time.Time{}
			jar.SetCookies(event.origin, []*http.Cookie{&cookie})
		}
		for _, c := range jar.Cookies(currentURL()) {
			values = append(values, c.String())
		}
		return strings.Join(values, "; ")
	})
	writes := 0
	_ = vm.Set("__writeDocumentCookie", func(value string) {
		if !known {
			fail()
		}
		writes++
		if writes > 128 || len(value) > 4096 || size+len(value) > 64<<10 {
			known = false
			fail()
		}
		size += len(value)
		c, e := http.ParseSetCookie(value)
		if e != nil {
			return
		}
		if c.Partitioned {
			fail()
		}
		if protected[c.Name] {
			fail()
		}
		if c.HttpOnly || c.Secure && u.Scheme != "https" {
			return
		}
		if !validCookiePrefix(c, u) {
			return
		}
		if c.MaxAge > 0 {
			if c.MaxAge > int((1<<63-1)/int64(time.Second)) {
				fail()
			}
			c.Expires = now().Add(time.Duration(c.MaxAge) * time.Second)
			c.MaxAge = 0
		}
		events = append(events, documentCookieEvent{currentURL(), *c})
	})
	_, err = vm.RunScript("basecrawler:document-cookie", `Object.defineProperty(document,"cookie",{enumerable:true,configurable:false,get:function(){return __readDocumentCookie();},set:function(value){__writeDocumentCookie(String(value));}});`)
	if err == nil && opts.DocumentHTML == nil {
		_, err = vm.RunScript("basecrawler:document-cookie-fallback", `globalThis.document=new Proxy(document,{get:function(target,key,receiver){if(key==="cookie")return __readDocumentCookie();return Reflect.get(target,key,receiver);},set:function(target,key,value,receiver){if(key==="cookie"){__writeDocumentCookie(String(value));return true;}return Reflect.set(target,key,value,receiver);}});window.document=document;`)
	}
	return err
}
