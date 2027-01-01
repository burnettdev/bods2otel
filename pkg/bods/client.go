package bods

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/burnettdev/bods2otel/pkg/otel/otlpconfig"
)

const (
	BaseURLTemplate = "https://data.bus-data.dft.gov.uk/api/v1/datafeed/%s/"

	// maxErrorBody limits how much of an API error response is logged.
	maxErrorBody = 1024
)

type Client struct {
	httpClient *http.Client
	apiKey     string
	baseURL    string
	tracer     trace.Tracer
}

type BusData struct {
	XMLData   string
	Timestamp time.Time
	LineRef   string
}

func NewClient(apiKey, datasetID string) *Client {
	return newClient(apiKey, fmt.Sprintf(BaseURLTemplate, url.PathEscape(datasetID)))
}

func newClient(apiKey, baseURL string) *Client {
	return &Client{
		httpClient: &http.Client{
			// The key is added beneath otelhttp and http.Client, so the URLs
			// they record in spans and errors never contain it.
			Transport: otelhttp.NewTransport(&apiKeyTransport{
				base:    http.DefaultTransport,
				apiKey:  apiKey,
				baseURL: baseURL,
			}),
			Timeout: 30 * time.Second,
		},
		apiKey:  apiKey,
		baseURL: baseURL,
		tracer:  otel.Tracer("bods-client"),
	}
}

// apiKeyTransport adds the api_key query parameter to requests for the BODS
// API. BODS only accepts the key in the URL, so it must be kept out of anything
// that records URLs.
type apiKeyTransport struct {
	base    http.RoundTripper
	apiKey  string
	baseURL string
}

func (t *apiKeyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Never send the key to another host or over a downgraded scheme if the
	// API redirects.
	api, err := url.Parse(t.baseURL)
	if err != nil || req.URL.Scheme != api.Scheme || req.URL.Host != api.Host {
		return t.base.RoundTrip(req)
	}

	authed := req.Clone(req.Context())
	q := authed.URL.Query()
	q.Set("api_key", t.apiKey)
	authed.URL.RawQuery = q.Encode()
	return t.base.RoundTrip(authed)
}

func (c *Client) FetchBusData(ctx context.Context, lineRef string) (*BusData, error) {
	ctx, span := c.tracer.Start(ctx, "bods.fetch_bus_data",
		trace.WithAttributes(
			attribute.String("line_ref", lineRef),
			attribute.String("api.endpoint", c.baseURL),
		),
	)
	defer span.End()

	// The API key is added by apiKeyTransport, so this URL is safe to record.
	reqURL := c.baseURL + "?" + url.Values{"lineRef": {lineRef}}.Encode()

	span.SetAttributes(
		attribute.String("http.url", reqURL),
		attribute.String("http.method", "GET"),
	)

	// Create request
	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("User-Agent", "bods2otel/"+otlpconfig.ServiceVersion)
	req.Header.Set("Accept", "*/*")

	// Make request
	resp, err := c.httpClient.Do(req)
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("failed to make request: %w", err)
	}
	defer resp.Body.Close()

	span.SetAttributes(
		attribute.Int("http.status_code", resp.StatusCode),
		attribute.String("http.response.content_type", resp.Header.Get("Content-Type")),
	)

	if resp.StatusCode != http.StatusOK {
		// Include the start of the error response for debugging, without the
		// key in case the response echoes the request.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		err := fmt.Errorf("API returned status %d: %s", resp.StatusCode, c.redact(string(body)))
		span.RecordError(err)
		return nil, err
	}

	// Read response body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	span.SetAttributes(
		attribute.Int("response.size_bytes", len(body)),
	)

	return &BusData{
		XMLData:   string(body),
		Timestamp: time.Now(),
		LineRef:   lineRef,
	}, nil
}

func (c *Client) redact(s string) string {
	if c.apiKey == "" {
		return s
	}
	s = strings.ReplaceAll(s, c.apiKey, "[REDACTED]")
	return strings.ReplaceAll(s, url.QueryEscape(c.apiKey), "[REDACTED]")
}
