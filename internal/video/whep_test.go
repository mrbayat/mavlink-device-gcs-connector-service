package video

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func testWHEP() *WHEPClient {
	return &WHEPClient{HTTP: &http.Client{}}
}

func TestWHEPPostOK(t *testing.T) {
	var gotCT, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		if string(body) != "offer" {
			t.Fatalf("body=%q", body)
		}
		w.Header().Set("Location", "/dm/pi01/cam0/whep/abc")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("answer"))
	}))
	defer srv.Close()

	c := testWHEP()
	c.HTTP = srv.Client()
	res, err := c.PostOffer(context.Background(), srv.URL+"/dm/pi01/cam0/whep", "offer")
	if err != nil {
		t.Fatal(err)
	}
	if gotCT != "application/sdp" || res.AnswerSDP != "answer" {
		t.Fatalf("%+v ct=%q", res, gotCT)
	}
	if gotAuth != "" {
		t.Fatalf("mode none must send no Authorization, got %q", gotAuth)
	}
	if !strings.HasSuffix(res.Location, "/dm/pi01/cam0/whep/abc") {
		t.Fatalf("loc=%q", res.Location)
	}
}

func TestWHEPPostWithBearer(t *testing.T) {
	var gotAuth string
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		posts.Add(1)
		w.Header().Set("Location", "/dm/pi01/cam0/whep/1")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("answer"))
	}))
	defer srv.Close()

	ca := newTestCA(t)
	var n atomic.Int32
	_, authCfg := startTokenTLSServer(t, ca, func(w http.ResponseWriter, r *http.Request) {
		tok := fmt.Sprintf("readtok-%d", n.Add(1))
		_, _ = w.Write([]byte(`{"token":"` + tok + `","expires_at":"2026-01-01T00:00:00Z"}`))
	})
	c := &WHEPClient{
		HTTP:   srv.Client(),
		path:   "dm/pi01/cam0",
		tokens: newTokenClient(authCfg, newLogger(io.Discard)),
	}
	res, err := c.PostOffer(context.Background(), srv.URL+"/dm/pi01/cam0/whep", "offer")
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer "+res.Token || res.Token == "" {
		t.Fatalf("auth=%q token=%q", gotAuth, res.Token)
	}
	res2, err := c.PostOffer(context.Background(), srv.URL+"/dm/pi01/cam0/whep", "offer")
	if err != nil {
		t.Fatal(err)
	}
	if res2.Token == res.Token {
		t.Fatal("expected a new token per session")
	}
	if posts.Load() != 2 {
		t.Fatalf("posts=%d", posts.Load())
	}
}

func TestWHEPPost401Unauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := testWHEP()
	c.HTTP = srv.Client()
	_, err := c.PostOffer(context.Background(), srv.URL+"/x/whep", "offer")
	if err != ErrUnauthorized {
		t.Fatalf("err=%v", err)
	}
}

func TestWHEPPost404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := testWHEP()
	c.HTTP = srv.Client()
	_, err := c.PostOffer(context.Background(), srv.URL+"/x/whep", "offer")
	if err != ErrStreamOffline {
		t.Fatalf("err=%v", err)
	}
}

func TestWHEPPost5xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", 503)
	}))
	defer srv.Close()
	c := testWHEP()
	c.HTTP = srv.Client()
	_, err := c.PostOffer(context.Background(), srv.URL+"/x/whep", "offer")
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("err=%v", err)
	}
}

func TestWHEPMissingLocation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("answer"))
	}))
	defer srv.Close()
	c := testWHEP()
	c.HTTP = srv.Client()
	_, err := c.PostOffer(context.Background(), srv.URL+"/x/whep", "offer")
	if err == nil || !strings.Contains(err.Error(), "Location") {
		t.Fatalf("err=%v", err)
	}
}

func TestWHEPDelete(t *testing.T) {
	var deleted bool
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = true
			gotAuth = r.Header.Get("Authorization")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Header().Set("Location", "/sess")
	}))
	defer srv.Close()
	c := testWHEP()
	c.HTTP = srv.Client()
	if err := c.DeleteSession(context.Background(), srv.URL+"/sess", "keepme"); err != nil {
		t.Fatal(err)
	}
	if !deleted || gotAuth != "Bearer keepme" {
		t.Fatalf("deleted=%v auth=%q", deleted, gotAuth)
	}
}
