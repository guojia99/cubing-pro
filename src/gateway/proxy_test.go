package gateway

import (
	"bytes"
	"compress/gzip"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRatingRosterThroughAPIProxy(t *testing.T) {
	const path = "/v3/cube-api/diy_static/diy_rankings/test/rating_inputs"
	const tag = `W/"roster"`
	const plain = `{"data":[]}`
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write([]byte(plain)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", tag)
		w.Header().Set("Vary", "Accept-Encoding")
		if r.Header.Get("If-None-Match") == tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Accept-Encoding") == "gzip" {
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(compressed.Bytes())
			return
		}
		w.Write([]byte(plain))
	}))
	defer api.Close()
	addr := api.Listener.Addr().(*net.TCPAddr)
	g := &Gateway{api: gin.New()}
	g.cfg.APIConfig.Host, g.cfg.APIConfig.Port = addr.IP.String(), addr.Port
	g.api.NoRoute(g.baseRoute())
	get := func(encoding, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", encoding)
		req.Header.Set("If-None-Match", etag)
		res := httptest.NewRecorder()
		g.api.ServeHTTP(res, req)
		return res
	}
	res := get("gzip", "")
	if res.Code != 200 || res.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(res.Body.Bytes(), compressed.Bytes()) || res.Header().Get("ETag") != tag {
		t.Fatalf("proxy changed gzip payload or validator: status=%d headers=%v", res.Code, res.Header())
	}
	if res := get("gzip", tag); res.Code != 304 || res.Body.Len() != 0 || res.Header().Get("ETag") != tag {
		t.Fatal("proxy changed conditional response")
	}
	if res := get("identity", ""); res.Body.String() != plain || res.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatal("unexpected uncompressed API response")
	}
}

func TestNormalizeProxiedResponse_charset(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set("Content-Type", "text/html")
	resp.Header.Set("Content-Encoding", "gzip")
	resp.Header.Set("Content-Length", "123")

	if err := normalizeProxiedResponse(resp); err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("Content-Encoding should be stripped")
	}
	if resp.Header.Get("Content-Length") != "" {
		t.Fatalf("Content-Length should be stripped")
	}
}

func TestNormalizeProxiedResponse_skipExistingCharset(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set("Content-Type", "text/html; charset=gbk")

	if err := normalizeProxiedResponse(resp); err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/html; charset=gbk" {
		t.Fatalf("Content-Type = %q, should not change existing charset", got)
	}
}

func TestContentTypeWithUTF8(t *testing.T) {
	if got := contentTypeWithUTF8("/app/index.html"); got != "text/html; charset=utf-8" {
		t.Fatalf("html: got %q", got)
	}
	if got := contentTypeWithUTF8("/app/bundle.js"); got != "application/javascript; charset=utf-8" {
		t.Fatalf("js: got %q", got)
	}
	if got := contentTypeWithUTF8("/app/logo.png"); got != "" {
		t.Fatalf("png: got %q, want empty", got)
	}
}
