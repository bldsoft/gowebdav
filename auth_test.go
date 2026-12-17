package gowebdav

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFirstPut(t *testing.T) {
	for _, tc := range []struct {
		status, wantStatus int
		wantPuts           int32
	}{
		{http.StatusCreated, http.StatusCreated, 1},
		{http.StatusNoContent, http.StatusNoContent, 1},
		{http.StatusServiceUnavailable, http.StatusServiceUnavailable, 1},
		{http.StatusUnauthorized, http.StatusCreated, 2},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			const payload = "segment"
			var puts int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&puts, 1)
				body, err := io.ReadAll(r.Body)
				if err != nil || r.Method != http.MethodPut || string(body) != payload {
					t.Errorf("unexpected request: %s %q, err=%v", r.Method, body, err)
				}
				switch tc.status {
				case http.StatusCreated:
					w.Header().Set("Location", r.URL.Path)
				case http.StatusUnauthorized, http.StatusNoContent:
					if user, pass, ok := r.BasicAuth(); ok && user == "user" && pass == "password" {
						w.WriteHeader(http.StatusCreated)
						return
					}
					w.Header().Set("WWW-Authenticate", `Basic realm="dav"`)
				}
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()

			client := NewClient(srv.URL, "user", "password")
			status, err := client.put("/segment.ts", strings.NewReader(payload))
			if err != nil || status != tc.wantStatus {
				t.Fatalf("got status %d, %v, want %d", status, err, tc.wantStatus)
			}
			if got := atomic.LoadInt32(&puts); got != tc.wantPuts {
				t.Errorf("got %d PUTs, want %d", got, tc.wantPuts)
			}
		})
	}
}

func TestFirstRequestFollowsRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/original" {
			http.Redirect(w, r, "/target", http.StatusTemporaryRedirect)
			return
		}
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	defer srv.Close()
	data, err := NewClient(srv.URL, "", "").Read("/original")
	if err != nil || string(data) != "/target" {
		t.Fatalf("got %q, %v, want /target", data, err)
	}
}

func TestEmptyAuth(t *testing.T) {
	auth := NewEmptyAuth()
	srv, _, _ := newAuthSrv(t, basicAuth)
	defer srv.Close()
	cli := NewAuthClient(srv.URL, auth)
	if err := cli.Connect(); err == nil {
		t.Fatalf("got nil want error")
	}
}

func TestRedirectAuthWIP(t *testing.T) {
	hasPassedAuthServer := false
	authHandler := func(h http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if user, passwd, ok := r.BasicAuth(); ok {
				if user == "user" && passwd == "password" {
					hasPassedAuthServer = true
					w.WriteHeader(200)
					return
				}
			}
			w.Header().Set("Www-Authenticate", `Basic realm="x"`)
			w.WriteHeader(401)
		}
	}

	psrv, _, _ := newAuthSrv(t, authHandler)
	defer psrv.Close()

	dataHandler := func(h http.Handler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			hasAuth := strings.Contains(r.Header.Get("Authorization"), "Basic dXNlcjpwYXNzd29yZA==")

			if hasPassedAuthServer && hasAuth {
				h.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Www-Authenticate", `Basic realm="x"`)
			http.Redirect(w, r, psrv.URL+"/", 302)
		}
	}

	srv, _, _ := newAuthSrv(t, dataHandler)
	defer srv.Close()
	cli := NewClient(srv.URL, "user", "password")
	data, err := cli.Read("/hello.txt")
	if err != nil {
		t.Logf("WIP got error=%v; want nil", err)
	}
	if bytes.Compare(data, []byte("hello gowebdav\n")) != 0 {
		t.Logf("WIP got data=%v; want=hello gowebdav", data)
	}
}
