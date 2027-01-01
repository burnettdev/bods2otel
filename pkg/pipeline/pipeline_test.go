package pipeline

import (
	"context"
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"

	"github.com/burnettdev/bods2otel/pkg/types"
)

type recorder struct{ records []sdklog.Record }

func (r *recorder) Export(_ context.Context, recs []sdklog.Record) error {
	for _, rec := range recs {
		r.records = append(r.records, rec.Clone())
	}
	return nil
}
func (r *recorder) Shutdown(context.Context) error   { return nil }
func (r *recorder) ForceFlush(context.Context) error { return nil }

func TestSendToOTel(t *testing.T) {
	p, err := New(Config{APIKey: "k", LineRefs: []string{"49x"}, Interval: time.Second, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	p.logger = sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewSimpleProcessor(rec))).Logger("test")

	lat, lon := 51.47, 0.0
	err = p.sendToOTel(context.Background(), &types.ParsedBusData{
		LineRef:   "49x",
		Timestamp: "2026-07-01T12:00:00.000Z",
		VehicleData: []types.VehicleActivity{
			{VehicleRef: "BUS1", Latitude: &lat, Longitude: &lon},
			{VehicleRef: "BUS2"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.records) != 2 {
		t.Fatalf("emitted %d records, want 2", len(rec.records))
	}
	for i, wantLocation := range []bool{true, false} {
		r := rec.records[i]
		attrs := map[string]string{}
		r.WalkAttributes(func(kv attribute.KeyValue) bool {
			attrs[string(kv.Key)] = kv.Value.String()
			return true
		})
		_, hasLon := attrs["longitude"]
		if attrs["line_ref"] != "49x" || attrs["service"] != "bus-tracking" || hasLon != wantLocation {
			t.Errorf("record %d attributes = %v", i, attrs)
		}
		if !r.Timestamp().Equal(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)) {
			t.Errorf("record %d timestamp = %v", i, r.Timestamp())
		}
	}
}

func TestParseLineRefs(t *testing.T) {
	for in, want := range map[string][]string{
		"49x":           {"49x"},
		" 49x, 7 ":      {"49x", "7"},
		"49x,":          {"49x"},
		"49x,,7,49x, ,": {"49x", "7"},
		"":              nil,
		" , ":           nil,
	} {
		if got := ParseLineRefs(in); !slices.Equal(got, want) {
			t.Errorf("ParseLineRefs(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewValidatesConfig(t *testing.T) {
	valid := Config{APIKey: "k", DatasetID: "699", LineRefs: []string{"49x"}, Interval: time.Second, DryRun: true}
	if _, err := New(valid); err != nil {
		t.Errorf("valid config: %v", err)
	}
	for name, change := range map[string]func(*Config){
		"no key":            func(c *Config) { c.APIKey = "" },
		"no lines":          func(c *Config) { c.LineRefs = nil },
		"zero interval":     func(c *Config) { c.Interval = 0 },
		"negative interval": func(c *Config) { c.Interval = -time.Second },
	} {
		c := valid
		change(&c)
		if _, err := New(c); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
