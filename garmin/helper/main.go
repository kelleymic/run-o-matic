// Run-O-Matic Garmin helper.
//
// Garmin does not let a web page read your data with your personal key, so this small program does it.
// It listens only on this computer, keeps the key in your user folder, and passes on four read-only
// requests to anyone who knows the code it shows on its setup page.
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	version   = "1.0"
	addr      = "127.0.0.1:8642"
	home      = "http://" + addr
	tokenPath = "/personalapitoken-service/personal-api/personal-api-key/token"
	maxBody   = 64 << 20
)

// Garmin's address; tests replace it.
var garminURL = "https://personal.connectapi.garmin.com"

var (
	number = regexp.MustCompile(`^\d{1,20}$`)
	day    = regexp.MustCompile(`^\d{4}-\d\d-\d\d$`)
)

type helper struct {
	base, dir, code string
	client          *http.Client

	mu      sync.Mutex
	key     string
	token   string
	expires time.Time
}

type apiError struct {
	status  int
	message string
}

func (e apiError) Error() string { return e.message }

func newHelper(dir, base string) (*helper, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	h := &helper{base: base, dir: dir, client: &http.Client{Timeout: 50 * time.Second}}
	if b, err := os.ReadFile(h.file("key")); err == nil {
		h.key = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile(h.file("code")); err == nil {
		h.code = strings.TrimSpace(string(b))
	}
	if len(h.code) < 16 {
		b := make([]byte, 15)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		h.code = strings.ToLower(base32.StdEncoding.EncodeToString(b))
		if err := os.WriteFile(h.file("code"), []byte(h.code), 0o600); err != nil {
			return nil, err
		}
	}
	return h, nil
}

func (h *helper) file(name string) string { return filepath.Join(h.dir, name) }

// signIn trades the personal key for the short-lived token Garmin wants on each request.
func (h *helper) signIn(key string) (string, time.Time, error) {
	req, err := http.NewRequest("POST", h.base+tokenPath, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Authorization", "ApiKey "+key)
	res, err := h.client.Do(req)
	if err != nil {
		return "", time.Time{}, apiError{502, "couldn't reach Garmin. Check the internet connection."}
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", time.Time{}, apiError{502, "Garmin's answer was cut off."}
	}
	switch {
	case res.StatusCode == 429:
		return "", time.Time{}, apiError{429, "Garmin asks to slow down. Try again in a while."}
	case res.StatusCode >= 500:
		return "", time.Time{}, apiError{502, fmt.Sprintf("Garmin has a problem right now (%d). Try again later.", res.StatusCode)}
	case res.StatusCode != 200:
		return "", time.Time{}, apiError{401, "Garmin didn't accept the key. It may be mistyped or expired. Add a new key in the helper."}
	}
	token := strings.TrimSpace(string(body))
	parts := strings.Split(token, ".")
	var claims struct {
		Exp float64 `json:"exp"`
	}
	if len(parts) == 3 {
		if raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "=")); err == nil {
			_ = json.Unmarshal(raw, &claims)
		}
	}
	if claims.Exp == 0 {
		return "", time.Time{}, apiError{502, "Garmin's sign-in answer wasn't understood."}
	}
	return token, time.Unix(int64(claims.Exp), 0), nil
}

func (h *helper) bearer(fresh bool) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.key == "" {
		return "", apiError{401, "the helper has no Garmin key yet. Add it on the helper's page."}
	}
	if !fresh && h.token != "" && time.Until(h.expires) > time.Minute {
		return h.token, nil
	}
	token, expires, err := h.signIn(h.key)
	if err != nil {
		return "", err
	}
	h.token, h.expires = token, expires
	return token, nil
}

func (h *helper) get(path string) (string, []byte, error) {
	for try := 0; ; try++ {
		token, err := h.bearer(try > 0)
		if err != nil {
			return "", nil, err
		}
		req, err := http.NewRequest("GET", h.base+path, nil)
		if err != nil {
			return "", nil, err
		}
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := h.client.Do(req)
		if err != nil {
			return "", nil, apiError{502, "couldn't reach Garmin. Check the internet connection."}
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
		res.Body.Close()
		if err != nil {
			return "", nil, apiError{502, "Garmin's answer was cut off."}
		}
		switch {
		case res.StatusCode == 401 && try == 0:
			continue
		case res.StatusCode == 429:
			return "", nil, apiError{429, "Garmin asks to slow down. Try again in a while."}
		case res.StatusCode == 401 || res.StatusCode == 403:
			return "", nil, apiError{403, "Garmin refused this request for your key."}
		case res.StatusCode >= 400:
			return "", nil, apiError{502, fmt.Sprintf("Garmin answered %d.", res.StatusCode)}
		}
		if len(body) == 0 {
			body = []byte("null")
		}
		return res.Header.Get("Content-Type"), body, nil
	}
}

// garminPath turns one of the app's requests into Garmin's, or returns "" if it isn't allowed.
func garminPath(u *url.URL) string {
	q := u.Query()
	switch {
	case u.Path == "/rom/activities":
		if !number.MatchString(q.Get("start")) || !number.MatchString(q.Get("limit")) || !day.MatchString(q.Get("startDate")) || !day.MatchString(q.Get("endDate")) {
			return ""
		}
		out := url.Values{"activityType": {"running"}}
		for _, k := range []string{"start", "limit", "startDate", "endDate"} {
			out.Set(k, q.Get(k))
		}
		return "/activitylist-service/activities/search/activities?" + out.Encode()
	case u.Path == "/rom/vo2":
		if !day.MatchString(q.Get("from")) || !day.MatchString(q.Get("to")) {
			return ""
		}
		return "/metrics-service/metrics/maxmet/daily/" + q.Get("from") + "/" + q.Get("to")
	case strings.HasPrefix(u.Path, "/rom/fit/"):
		if id := strings.TrimPrefix(u.Path, "/rom/fit/"); number.MatchString(id) {
			return "/download-service/files/activity/" + id
		}
	}
	return ""
}

func (h *helper) knows(code string) bool {
	return subtle.ConstantTimeCompare([]byte(code), []byte(h.code)) == 1
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *helper) api(w http.ResponseWriter, r *http.Request) {
	// The app may be opened from a file, so any page may ask; only the code opens the door.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "X-ROM-Code")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "GET" {
		reply(w, 405, map[string]string{"message": "this helper only reads."})
		return
	}
	if !h.knows(r.Header.Get("X-ROM-Code")) {
		reply(w, 401, map[string]string{"message": "the code doesn't match the one on the helper's page."})
		return
	}
	if r.URL.Path == "/rom/status" {
		h.mu.Lock()
		ready := h.key != ""
		h.mu.Unlock()
		reply(w, 200, map[string]any{"ready": ready, "version": version})
		return
	}
	path := garminPath(r.URL)
	if path == "" {
		reply(w, 404, map[string]string{"message": "the helper doesn't know that request."})
		return
	}
	kind, body, err := h.get(path)
	if err != nil {
		var e apiError
		if !errors.As(err, &e) {
			e = apiError{500, err.Error()}
		}
		reply(w, e.status, map[string]string{"message": e.message})
		return
	}
	if kind == "" {
		kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", kind)
	_, _ = io.Copy(w, bytes.NewReader(body))
}

var page = template.Must(template.New("page").Parse(`<!DOCTYPE html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Run-O-Matic Garmin helper</title>
<style>:root{color-scheme:light dark}body{font:16px/1.5 system-ui,sans-serif;max-width:620px;margin:40px auto;padding:0 20px}h1{font-size:24px}h2{font-size:18px;margin-top:32px}
input,button{font:inherit;padding:8px 12px}input{width:100%;box-sizing:border-box;margin:8px 0}code{font-size:18px;user-select:all;overflow-wrap:anywhere}.msg{padding:10px 14px;border:1px solid;border-radius:8px}form{margin:12px 0}</style>
<h1>Run-O-Matic Garmin helper</h1>
{{if .Msg}}<p class="msg" role="status">{{.Msg}}</p>{{end}}
<h2>1. Your Garmin key</h2>
{{if .HasKey}}<p>A key is saved on this computer.</p>
<form method="post" action="/forget"><input type="hidden" name="code" value="{{.Code}}"><button>Delete the key from this computer</button></form><p>To replace it, paste a new one:</p>
{{else}}<p>Create a personal key in your <a href="https://connect.garmin.com/app/settings/personalApiToken" target="_blank" rel="noopener">Garmin Connect settings</a>, then paste it here. Garmin shows it only once.</p>{{end}}
<form method="post" action="/key"><input type="hidden" name="code" value="{{.Code}}"><label>Garmin personal key<input type="password" name="key" autocomplete="off" required></label><button>Check and save</button></form>
<p>The key is stored only on this computer, in a file in your user folder, and sent only to Garmin.</p>
<h2>2. Connect Run-O-Matic</h2>
<p>In Run-O-Matic, open Settings, then Garmin import, and enter this code:</p><p><code>{{.Code}}</code></p>
<h2>3. Keep it running</h2>
<p>The helper has to be running when Run-O-Matic looks for new runs. You can stop it at any time.</p>
<form method="post" action="/quit"><input type="hidden" name="code" value="{{.Code}}"><button>Stop the helper</button></form></html>`))

func (h *helper) show(w http.ResponseWriter, msg string) {
	h.mu.Lock()
	has := h.key != ""
	h.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	_ = page.Execute(w, map[string]any{"Msg": msg, "HasKey": has, "Code": h.code})
}

func (h *helper) setup(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		h.show(w, "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if r.Method != "POST" || !h.knows(r.PostFormValue("code")) {
		http.Error(w, "Not allowed.", 403)
		return
	}
	switch r.URL.Path {
	case "/key":
		key := strings.TrimSpace(r.PostFormValue("key"))
		if key == "" || strings.ContainsAny(key, " \r\n\t") {
			h.show(w, "That doesn't look like a key. Paste only the key itself.")
			return
		}
		token, expires, err := h.signIn(key)
		if err != nil {
			h.show(w, "Not saved: "+err.Error())
			return
		}
		if err := os.WriteFile(h.file("key"), []byte(key), 0o600); err != nil {
			h.show(w, "Garmin accepted the key, but it couldn't be saved: "+err.Error())
			return
		}
		h.mu.Lock()
		h.key, h.token, h.expires = key, token, expires
		h.mu.Unlock()
		h.show(w, "Garmin accepted the key and it is saved. Now connect Run-O-Matic with the code below.")
	case "/forget":
		if err := os.Remove(h.file("key")); err != nil && !errors.Is(err, os.ErrNotExist) {
			h.show(w, "The key couldn't be deleted: "+err.Error())
			return
		}
		h.mu.Lock()
		h.key, h.token = "", ""
		h.mu.Unlock()
		h.show(w, "The key is deleted from this computer.")
	case "/quit":
		fmt.Fprintln(w, "The helper has stopped. You can close this page.")
		go func() { time.Sleep(300 * time.Millisecond); os.Exit(0) }()
	default:
		http.NotFound(w, r)
	}
}

func (h *helper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Refuse other names for this address, so that a website can't point its own name here.
	if r.Host != addr {
		http.Error(w, "Open "+home+" instead.", 403)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/rom/") {
		h.api(w, r)
		return
	}
	h.setup(w, r)
}

func open(link string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", link).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Start()
	default:
		_ = exec.Command("xdg-open", link).Start()
	}
}

func main() {
	log.SetFlags(0)
	dir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	h, err := newHelper(filepath.Join(dir, "run-o-matic"), garminURL)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	fail := make(chan error, 1)
	go func() { fail <- srv.ListenAndServe() }()
	select {
	case err := <-fail:
		open(home) // most likely it is already running
		log.Fatalf("Couldn't start: %v\nIf the helper is already running, use the page that just opened.", err)
	case <-time.After(300 * time.Millisecond):
	}
	fmt.Println("Run-O-Matic Garmin helper is running at " + home)
	fmt.Println("Keep this window open. Close it to stop the helper.")
	open(home)
	log.Fatal(<-fail)
}
