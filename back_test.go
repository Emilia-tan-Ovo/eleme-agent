package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestGoBackSameDocument(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	b.mustOpen(t, site.url("/index/index"))
	b.eval(t, `(()=>{
	  history.pushState(null,'','../search/index');
	  history.pushState(null,'','../shop/index');
	  window.pops=0;
	  onpopstate=()=>{window.pops++;document.body.textContent='返回搜索'};
	})()`)
	before := site.requestCount()
	start := time.Now()
	r := c.call(t, "go_back", nil)
	elapsed := time.Since(start)
	t.Logf("back: %v, result=%v err=%v page=%s", elapsed, r["page_kind"], r.field("error.code"), b.eval(t, "location.pathname"))
	r.check(t, "page_kind", "search")
	if elapsed > 4*time.Second || b.eval(t, "window.pops") != "1" || site.requestCount() != before {
		t.Fatalf("expected one fast same-document traversal without a reload; elapsed=%v", elapsed)
	}
}

func TestGoBackRestaurant(t *testing.T) {
	for _, tc := range []struct {
		name               string
		reconnect, noCache bool
	}{
		{"restored", true, false},
		{"same client", false, false},
		{"load", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkBackRestaurant(t, tc.reconnect, tc.noCache) })
	}
}

func TestGoBackNotIntoPayment(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	b.mustOpen(t, site.url("/index/index"))
	b.eval(t, `(()=>{
	  history.pushState(null,'','../payment/index');
	  history.pushState(null,'','../search/index');
	})()`)
	c.call(t, "go_back", nil).check(t, "error.code", "human_confirmation_required")
	if b.eval(t, "location.pathname") != fakeRoot+"/search/index" {
		t.Fatal("navigated into payment history")
	}
}

func checkBackRestaurant(t *testing.T, reconnect, noCache bool) {
	flags := []string{"--disable-crashpad-for-testing"}
	if noCache {
		flags = append(flags, "--disable-features=BackForwardCache")
	}
	site, b := startFake(t, flags...)
	site.set("/search/index", `<p>搜索</p><a href="../shop/index">店铺</a>
	  <script>onpageshow=e=>{window.restored=e.persisted}</script>`)
	site.set("/shop/index", `<p>店铺</p>`)
	b.mustOpen(t, site.url("/search/index"))
	b.mustOpen(t, site.url("/shop/index"))
	other := b
	if reconnect {
		other = fakeManager(site, filepath.Dir(b.portFile))
		defer other.Close()
	}
	c := connectShopping(t, other)
	c.call(t, "session_info", nil).check(t, "page_kind", "restaurant")
	start := time.Now()
	r := c.call(t, "go_back", nil)
	elapsed := time.Since(start)
	t.Logf("back: %v, result=%v err=%v page=%s restored=%s", elapsed, r["page_kind"], r.field("error.code"), b.eval(t, "location.pathname"), b.eval(t, "window.restored"))
	r.check(t, "page_kind", "search")
	if elapsed > 4*time.Second {
		t.Fatalf("search already loaded but back took %v", elapsed)
	}
}
