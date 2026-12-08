package video

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWHEPPostOK(t *testing.T) {
	var gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		if string(body) != "offer" {
			t.Fatalf("body=%q", body)
		}
		w.Header().Set("Location", "/dm/pi01/cam0/whep/abc")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("answer"))
	}))
	defer srv.Close()

	c := newWHEPClient()
	c.HTTP = srv.Client()
	res, err := c.PostOffer(context.Background(), srv.URL+"/dm/pi01/cam0/whep", "offer")
	if err != nil {
		t.Fatal(err)
	}
	if gotCT != "application/sdp" || res.AnswerSDP != "answer" {
		t.Fatalf("%+v ct=%q", res, gotCT)
	}
	if !strings.HasSuffix(res.Location, "/dm/pi01/cam0/whep/abc") {
		t.Fatalf("loc=%q", res.Location)
	}
}

func TestWHEPPost404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := newWHEPClient()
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
	c := newWHEPClient()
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
	c := newWHEPClient()
	c.HTTP = srv.Client()
	_, err := c.PostOffer(context.Background(), srv.URL+"/x/whep", "offer")
	if err == nil || !strings.Contains(err.Error(), "Location") {
		t.Fatalf("err=%v", err)
	}
}

func TestWHEPDelete(t *testing.T) {
	var deleted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = true
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Header().Set("Location", "/sess")
	}))
	defer srv.Close()
	c := newWHEPClient()
	c.HTTP = srv.Client()
	if err := c.DeleteSession(context.Background(), srv.URL+"/sess"); err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("delete not called")
	}
}
