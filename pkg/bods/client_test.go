package bods

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const testKey = "s3cret+key/="

// recordSpans must be called before newClient, which captures the provider.
func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	return rec
}

func assertNoKey(t *testing.T, rec *tracetest.SpanRecorder, err error) {
	t.Helper()
	spans := rec.Ended()
	if len(spans) < 2 { // ours and otelhttp's
		t.Fatalf("recorded %d spans, want at least 2", len(spans))
	}
	text := fmt.Sprint(err)
	for _, s := range spans {
		text += fmt.Sprint(s.Name(), s.Attributes(), s.Events(), s.Status())
	}
	for _, k := range []string{testKey, "s3cret"} {
		if strings.Contains(text, k) {
			t.Errorf("API key leaked: %s", text)
		}
	}
}

func TestFetchSendsKeyWithoutRecordingIt(t *testing.T) {
	rec := recordSpans(t)
	var key, line string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, line = r.URL.Query().Get("api_key"), r.URL.Query().Get("lineRef")
		fmt.Fprint(w, "<Siri/>")
	}))
	defer srv.Close()

	data, err := newClient(testKey, srv.URL+"/").FetchBusData(context.Background(), "A&B 1")
	if err != nil {
		t.Fatal(err)
	}
	if key != testKey || line != "A&B 1" || data.XMLData != "<Siri/>" {
		t.Errorf("server got key=%q line=%q, client got %q", key, line, data.XMLData)
	}
	assertNoKey(t, rec, nil)
}

func TestErrorsDoNotContainKey(t *testing.T) {
	t.Run("connection failure", func(t *testing.T) {
		rec := recordSpans(t)
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		_, err := newClient(testKey, srv.URL+"/").FetchBusData(context.Background(), "49x")
		if err == nil {
			t.Fatal("expected an error")
		}
		assertNoKey(t, rec, err)
	})
	t.Run("error response echoing the request", func(t *testing.T) {
		rec := recordSpans(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, "denied: %s %s", r.URL.RawQuery, r.URL.Query().Get("api_key"))
		}))
		defer srv.Close()
		_, err := newClient(testKey, srv.URL+"/").FetchBusData(context.Background(), "49x")
		if err == nil || !strings.Contains(err.Error(), "403") {
			t.Fatalf("err = %v, want a 403", err)
		}
		assertNoKey(t, rec, err)
	})
}

func TestKeyNotSentToOtherHosts(t *testing.T) {
	var got string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RawQuery + r.Header.Get("Referer")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL+"/?moved=1", http.StatusFound))
	defer srv.Close()
	if _, err := newClient(testKey, srv.URL+"/").FetchBusData(context.Background(), "49x"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "moved=1") || strings.Contains(got, "s3cret") {
		t.Errorf("redirect target received %q", got)
	}
}
