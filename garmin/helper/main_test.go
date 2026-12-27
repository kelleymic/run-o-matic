package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func fakeGarmin(t *testing.T, signIns *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			if r.Method != "POST" || r.Header.Get("Authorization") != "ApiKey good" {
				w.WriteHeader(401)
				return
			}
			*signIns++
			exp := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(time.Hour).Unix())))
			fmt.Fprintf(w, "a.%s.%d", exp, *signIns)
			return
		}
		if !strings.HasSuffix(r.Header.Get("Authorization"), fmt.Sprint(".", *signIns)) || *signIns < 2 {
			w.WriteHeader(401) // the first token is refused, so the helper has to sign in again
			return
		}
		fmt.Fprint(w, r.URL.String())
	}))
}

func ask(h http.Handler, method, target, code string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, home+target, strings.NewReader(form.Encode()))
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if code != "" {
		r.Header.Set("X-ROM-Code", code)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHelper(t *testing.T) {
	n := 0
	g := fakeGarmin(t, &n)
	defer g.Close()
	dir := t.TempDir()
	h, err := newHelper(dir, g.URL)
	if err != nil {
		t.Fatal(err)
	}
	want := func(name string, w *httptest.ResponseRecorder, status int, has string) {
		t.Helper()
		if w.Code != status || !strings.Contains(w.Body.String(), has) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	want("no code", ask(h, "GET", "/rom/status", "", nil), 401, "code")
	want("not ready", ask(h, "GET", "/rom/status", h.code, nil), 200, `"ready":false`)
	want("no key", ask(h, "GET", "/rom/fit/1", h.code, nil), 401, "no Garmin key")
	want("bad key", ask(h, "POST", "/key", "", url.Values{"code": {h.code}, "key": {"bad"}}), 200, "Not saved")
	want("form without code", ask(h, "POST", "/key", "", url.Values{"key": {"good"}}), 403, "")
	want("good key", ask(h, "POST", "/key", "", url.Values{"code": {h.code}, "key": {"good"}}), 200, "accepted")
	want("ready", ask(h, "GET", "/rom/status", h.code, nil), 200, `"ready":true`)
	want("fit, signs in again", ask(h, "GET", "/rom/fit/123", h.code, nil), 200, "/download-service/files/activity/123")
	want("list", ask(h, "GET", "/rom/activities?start=0&limit=50&startDate=2026-01-01&endDate=2026-02-01", h.code, nil), 200, "activityType=running&endDate=2026-02-01&limit=50&start=0&startDate=2026-01-01")
	want("vo2", ask(h, "GET", "/rom/vo2?from=2026-01-01&to=2026-02-01", h.code, nil), 200, "/maxmet/daily/2026-01-01/2026-02-01")
	want("odd id", ask(h, "GET", "/rom/fit/1%2F..%2Fx", h.code, nil), 404, "")
	want("other path", ask(h, "GET", "/rom/profile", h.code, nil), 404, "")
	want("writes", ask(h, "POST", "/rom/fit/1", h.code, nil), 405, "")
	r := httptest.NewRequest("GET", "http://evil.example/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	want("other host name", w, 403, "")
	if n != 2 {
		t.Errorf("signed in %d times", n)
	}
	again, _ := newHelper(dir, g.URL)
	if again.code != h.code || again.key != "good" {
		t.Error("key or code not kept")
	}
	want("forget", ask(h, "POST", "/forget", "", url.Values{"code": {h.code}}), 200, "deleted")
	if _, err := os.Stat(h.file("key")); err == nil {
		t.Error("key file still there")
	}
}
